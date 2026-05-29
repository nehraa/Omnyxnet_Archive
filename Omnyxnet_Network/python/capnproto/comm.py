"""
Go-to-Python and Python-to-Go communication using Cap'n Proto binary encoding.

Protocol
--------
Metrics stream (Go → Python, ``MetricsEvent`` frames)
  Go uses ``capnp.NewEncoder(conn).Encode(msg)`` which writes the standard
  Cap'n Proto stream framing:

      [4 bytes LE uint32: segment_count - 1]
      [(segment_count) × 4 bytes LE uint32: segment sizes in 64-bit words]
      [0 or 4 bytes padding so the header is 8-byte aligned]
      [sum(sizes) × 8 bytes: segment data]

  Python reads this framing asynchronously with ``_read_capnp_frame()``, then
  decodes with ``pycapnp``'s ``MetricsEvent.from_bytes()``.

Control stream (Python → Go, ``ControlMessage`` frames)
  Python builds a ``ControlMessage`` with ``pycapnp``, serialises it with
  ``msg.to_bytes()`` (which produces the same standard stream framing), and
  sends it over the Unix control socket.  Go decodes it with
  ``capnp.NewDecoder(bufio.NewReader(conn)).Decode()``.

Authentication
  When ``CONTROL_AUTH_TOKEN`` is set, every ``ControlMessage`` carries the
  token in its ``authToken`` field.  The Go receiver rejects any message with
  a missing or incorrect token.
"""

import asyncio
import os
import socket
import stat
import struct
import logging
from typing import Callable, Optional

import capnp

# ---------------------------------------------------------------------------
# Schema loading — done once at module import so every class shares the same
# loaded schema objects.
# ---------------------------------------------------------------------------

_SCHEMA_PATH = os.path.join(
    os.path.dirname(__file__), "..", "..", "schema", "network_ml.capnp"
)

# The schema uses `import "/go.capnp"` for Go code-generation annotations.
# pycapnp must be told where to find that file via the `imports` parameter.
# Resolution order:
#   1. CAPNPC_IMPORT_PATH environment variable (allows override in CI / prod)
#   2. GOPATH-based heuristic: scan ~/go/pkg/mod for the installed go-capnp std dir
import glob as _glob

def _find_go_capnp_imports() -> list:
    """Return a list of import directories for pycapnp to locate go.capnp."""
    # Allow explicit override via environment variable (colon-separated paths).
    env_paths = os.getenv("CAPNPC_IMPORT_PATH", "")
    if env_paths:
        return [p for p in env_paths.split(os.pathsep) if p]
    # Heuristic: look for go.capnp under the Go module cache.
    gopath = os.environ.get("GOPATH", os.path.join(os.path.expanduser("~"), "go"))
    pattern = os.path.join(gopath, "pkg", "mod", "capnproto.org", "go", "capnp", "v3@*", "std")
    dirs = sorted(_glob.glob(pattern))
    return [dirs[-1]] if dirs else []

_capnp_imports = _find_go_capnp_imports()
_network_ml = capnp.load(os.path.abspath(_SCHEMA_PATH), imports=_capnp_imports)

# Public alias so tests and other modules can import the schema without
# triggering a double-load (loading the same .capnp file twice in one process
# causes pycapnp to abort via the underlying C++ KJ library).
network_ml_schema = _network_ml

class MetricsReceiver:
    """Receives Cap'n Proto ``MetricsEvent`` frames from the Go layer via a
    Unix socket and dispatches them to a callback.

    Each connection from the Go layer triggers a dedicated asyncio task that
    reads length-prefixed Cap'n Proto frames, decodes them as ``MetricsEvent``
    union structs, and calls the registered callback with a
    ``ml.feature_extractor.Metrics`` dataclass (for the ``metrics`` variant)
    or logs the peer-ID on ``peerDeath``.
    """

    def __init__(self, socket_path: str):
        self.socket_path = socket_path
        self.server_socket: Optional[socket.socket] = None
        self.callback: Optional[Callable] = None
        self.running = False
        self.logger = logging.getLogger(__name__)

    async def start(self, callback: Callable):
        """Bind the Unix socket and begin accepting connections.

        Args:
            callback: Async callable ``async (metrics: Metrics) -> None``
                called for every decoded ``MetricsEvent.metrics`` frame.
        """
        self.callback = callback
        self.running = True

        # --- Remove a stale socket file if present ---
        if os.path.exists(self.socket_path):
            mode = os.stat(self.socket_path).st_mode
            if not stat.S_ISSOCK(mode):
                raise RuntimeError(
                    f"Refusing to remove non-socket path: {self.socket_path}"
                )
            os.remove(self.socket_path)

        # --- Create and bind ---
        self.server_socket = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.server_socket.bind(self.socket_path)
        os.chmod(self.socket_path, 0o600)
        self.server_socket.listen(5)
        self.server_socket.setblocking(False)

        self.logger.info(
            "Cap'n Proto metrics receiver listening on %s", self.socket_path
        )
        asyncio.create_task(self._accept_connections())

    async def _accept_connections(self):
        """Accept connections from the Go layer in a loop."""
        loop = asyncio.get_event_loop()
        while self.running:
            try:
                conn, _ = await loop.sock_accept(self.server_socket)
                self.logger.info("Go layer connected (Cap'n Proto metrics)")
                asyncio.create_task(self._handle_connection(conn))
            except Exception as exc:
                if self.running:
                    self.logger.error("Error accepting connection: %s", exc)
                    await asyncio.sleep(1)

    async def _handle_connection(self, conn: socket.socket):
        """Read Cap'n Proto frames from *conn* until it closes."""
        loop = asyncio.get_event_loop()
        try:
            while self.running:
                try:
                    # Read a complete standard-framing Cap'n Proto message.
                    msg_bytes = await self._read_capnp_frame(loop, conn)
                except ConnectionError:
                    break
                except Exception as exc:
                    self.logger.error("Frame read error: %s", exc)
                    break
                try:
                    await self._process_capnp_message(msg_bytes)
                except Exception as exc:
                    self.logger.error("Message processing error: %s", exc)
        finally:
            conn.close()
            self.logger.info("Go layer disconnected (Cap'n Proto metrics)")

    async def _read_capnp_frame(
        self, loop: asyncio.AbstractEventLoop, conn: socket.socket
    ) -> bytes:
        """Read exactly one Cap'n Proto standard-framing message.

        Cap'n Proto standard stream framing (all values little-endian):

        ::

            [4 bytes] segment_count - 1   (uint32)
            [(segment_count) × 4 bytes]   segment sizes in 64-bit words
            [0 or 4 bytes padding]         aligns header to 8 bytes
            [sum(sizes) × 8 bytes]         raw segment data

        Returns:
            The complete framed message bytes ready for ``MetricsEvent.from_bytes()``.
        """
        # 1. Segment-count header (4 bytes)
        seg_count_bytes = await self._recv_exactly(loop, conn, 4)
        (n_segs_minus_1,) = struct.unpack_from("<I", seg_count_bytes)
        n_segs = n_segs_minus_1 + 1

        # 2. Segment-size table (4 bytes × n_segs)
        seg_sizes_bytes = await self._recv_exactly(loop, conn, n_segs * 4)
        seg_sizes = struct.unpack_from(f"<{n_segs}I", seg_sizes_bytes)

        # 3. Alignment padding: header must be a multiple of 8 bytes.
        #    Header so far = 4 + n_segs * 4 bytes.
        header_len = 4 + n_segs * 4
        if header_len % 8 != 0:
            pad_bytes = await self._recv_exactly(loop, conn, 4)
        else:
            pad_bytes = b""

        # 4. Segment data (64-bit words → multiply sizes by 8)
        payload = await self._recv_exactly(loop, conn, sum(seg_sizes) * 8)

        return seg_count_bytes + seg_sizes_bytes + pad_bytes + payload

    @staticmethod
    async def _recv_exactly(
        loop: asyncio.AbstractEventLoop, conn: socket.socket, n: int
    ) -> bytes:
        """Read exactly *n* bytes from *conn*, raising ``ConnectionError`` on EOF."""
        buf = b""
        while len(buf) < n:
            chunk = await loop.sock_recv(conn, n - len(buf))
            if not chunk:
                raise ConnectionError("Connection closed while reading Cap'n Proto frame")
            buf += chunk
        return buf

    async def _process_capnp_message(self, msg_bytes: bytes):
        """Decode *msg_bytes* as a ``MetricsEvent`` and dispatch to the callback."""
        # Lazy import to avoid a hard dependency during testing when torch is not
        # available and the feature_extractor module mocks torch.
        from ml.feature_extractor import Metrics, ConnectionState

        # pycapnp 2.x: from_bytes() returns a context manager.
        with _network_ml.MetricsEvent.from_bytes(msg_bytes) as event:
            which = event.which()

            if which == "metrics":
                m = event.metrics
                conn_state = ConnectionState.from_int(m.connState.raw)
                metrics = Metrics(
                    timestamp=float(m.timestamp),
                    peer_id=m.peerId,
                    latency_ms=m.latencyMs,
                    throughput_bps=m.throughputBps,
                    packet_loss_pct=m.packetLossPct,
                    error_count=int(m.errorCount),
                    bytes_sent=int(m.bytesSent),
                    bytes_recv=int(m.bytesRecv),
                    stream_count=int(m.streamCount),
                    conn_state=conn_state,
                )
                if self.callback:
                    await self.callback(metrics)

            elif which == "peerDeath":
                death = event.peerDeath
                self.logger.info(
                    "Peer death received: peer=%s reason=%s", death.peerId, death.reason
                )

    async def stop(self):
        """Close the server socket and clean up the path."""
        self.running = False
        if self.server_socket:
            self.server_socket.close()
        if os.path.exists(self.socket_path):
            os.remove(self.socket_path)
        self.logger.info("Cap'n Proto metrics receiver stopped")


class ControlSender:
    """Sends Cap'n Proto ``ControlMessage`` frames to the Go layer via a Unix socket.

    Each command (discover, connect, disconnect, set-target) is encoded as a
    ``ControlMessage`` struct with the matching union variant populated.  If
    ``auth_token`` is non-empty it is placed in the message's ``authToken``
    field so the Go receiver can verify it.
    """

    def __init__(self, socket_path: str, auth_token: Optional[str] = None):
        self.socket_path = socket_path
        self.auth_token: str = (
            auth_token
            if auth_token is not None
            else os.getenv("CONTROL_AUTH_TOKEN", "")
        )
        self.conn: Optional[socket.socket] = None
        self.logger = logging.getLogger(__name__)

    async def connect(self):
        """Connect to the Go layer's control socket, retrying up to 10 times."""
        self.conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        for i in range(10):
            try:
                self.conn.connect(self.socket_path)
                self.logger.info(
                    "Connected to Go control socket (Cap'n Proto): %s",
                    self.socket_path,
                )
                return
            except Exception as exc:
                if i < 9:
                    self.logger.debug(
                        "Control socket connection attempt %d failed, retrying…", i + 1
                    )
                    await asyncio.sleep(1)
                else:
                    raise RuntimeError(
                        f"Failed to connect to Go layer after 10 attempts: {exc}"
                    ) from exc

    def _send_control_message(self, variant: str, **fields):
        """Build a ``ControlMessage`` with *variant* set, attach auth token, and send.

        Args:
            variant: Cap'n Proto union field name (e.g. ``"initiateDiscovery"``).
            **fields: Keyword arguments forwarded to the sub-struct (e.g. ``count=5``).
        """
        if not self.conn:
            return
        try:
            msg = _network_ml.ControlMessage.new_message()
            # Set the auth token field (empty string is fine when no auth configured).
            if self.auth_token:
                msg.authToken = self.auth_token
            # Initialise the requested union variant and populate its fields.
            sub = msg.init(variant)
            for key, value in fields.items():
                setattr(sub, key, value)
            self.conn.send(msg.to_bytes())
        except Exception as exc:
            self.logger.error("Failed to send Cap'n Proto control message: %s", exc)

    async def initiate_discovery(self, count: int):
        """Ask the Go layer to discover *count* new peers."""
        self._send_control_message("initiateDiscovery", count=count)

    async def connect_peer(self, multiaddr: str):
        """Ask the Go layer to connect to the peer at *multiaddr*."""
        self._send_control_message("connectPeer", multiaddr=multiaddr)

    async def disconnect_peer(self, peer_id: str):
        """Ask the Go layer to disconnect from *peer_id*."""
        self._send_control_message("disconnectPeer", peerId=peer_id)

    async def set_target_peer_count(self, count: int):
        """Ask the Go layer to adjust its target peer count to *count*."""
        self._send_control_message("setTargetPeerCount", count=count)

    def close(self):
        """Close the control socket."""
        if self.conn:
            self.conn.close()


class GoInterface:
    """High-level async facade over :class:`ControlSender`.

    Provides the same API surface that the rest of the ML layer uses to issue
    commands to the Go networking layer.
    """

    def __init__(self, control_socket_path: str, auth_token: Optional[str] = None):
        self.control_sender = ControlSender(control_socket_path, auth_token=auth_token)

    async def connect(self):
        """Connect to the Go control socket."""
        await self.control_sender.connect()

    async def initiate_discovery(self, count: int):
        """Request peer discovery for *count* peers."""
        await self.control_sender.initiate_discovery(count)

    async def connect_peer(self, multiaddr: str):
        """Connect to a specific peer by multiaddress."""
        await self.control_sender.connect_peer(multiaddr)

    async def disconnect_peer(self, peer_id: str):
        """Disconnect from *peer_id*."""
        await self.control_sender.disconnect_peer(peer_id)

    def close(self):
        """Close the control socket."""
        self.control_sender.close()


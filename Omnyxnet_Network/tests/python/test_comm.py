"""Tests for comm.py - Cap'n Proto binary protocol (Req 12)"""

import asyncio
import os
import stat
import struct
import sys
from unittest.mock import patch

import pytest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', '..', 'python'))

from capnproto.comm import MetricsReceiver, ControlSender, GoInterface, network_ml_schema as _network_ml
from ml.feature_extractor import ConnectionState


# ---------------------------------------------------------------------------
# Helpers: build framed Cap'n Proto bytes
# ---------------------------------------------------------------------------

def _build_metrics_frame(peer_id="peer1", latency_ms=50.0,
                          conn_state=1, timestamp=1000) -> bytes:
    """Return framed MetricsEvent.metrics bytes the way Go would send them."""
    msg = _network_ml.MetricsEvent.new_message()
    m = msg.init('metrics')
    m.timestamp = timestamp
    m.peerId = peer_id
    m.latencyMs = latency_ms
    m.throughputBps = 1_000_000.0
    m.packetLossPct = 0.01
    m.errorCount = 0
    m.bytesSent = 1024
    m.bytesRecv = 2048
    m.streamCount = 3
    m.connState = conn_state
    return msg.to_bytes()


def _build_death_frame(peer_id="peer1", reason="timeout") -> bytes:
    """Return framed MetricsEvent.peerDeath bytes."""
    msg = _network_ml.MetricsEvent.new_message()
    d = msg.init('peerDeath')
    d.peerId = peer_id
    d.timestamp = 9999
    d.reason = reason
    return msg.to_bytes()


def _build_control_frame(variant: str, auth_token: str = "", **fields) -> bytes:
    """Return framed ControlMessage bytes the way Python sends them."""
    msg = _network_ml.ControlMessage.new_message()
    if auth_token:
        msg.authToken = auth_token
    sub = msg.init(variant)
    for k, v in fields.items():
        setattr(sub, k, v)
    return msg.to_bytes()


# ---------------------------------------------------------------------------
# MetricsReceiver – Cap'n Proto decoding
# ---------------------------------------------------------------------------

class TestMetricsReceiverCapnProto:
    """Verify that _process_capnp_message correctly decodes MetricsEvent frames."""

    @pytest.mark.asyncio
    async def test_metrics_variant_decoded(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def cb(m):
            received.append(m)

        receiver.callback = cb

        await receiver._process_capnp_message(_build_metrics_frame(
            peer_id="peer1", latency_ms=42.0, conn_state=1, timestamp=1000
        ))

        assert len(received) == 1
        m = received[0]
        assert m.peer_id == "peer1"
        assert m.latency_ms == 42.0
        assert m.timestamp == 1000.0
        assert m.conn_state == ConnectionState.CONNECTED

    @pytest.mark.asyncio
    async def test_all_connection_states(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def cb(m):
            received.append(m)

        receiver.callback = cb

        for state_val in range(5):
            await receiver._process_capnp_message(
                _build_metrics_frame(conn_state=state_val)
            )

        assert len(received) == 5
        assert received[0].conn_state == ConnectionState.CONNECTING
        assert received[1].conn_state == ConnectionState.CONNECTED
        assert received[2].conn_state == ConnectionState.DISCONNECTING
        assert received[3].conn_state == ConnectionState.DISCONNECTED
        assert received[4].conn_state == ConnectionState.ERROR

    @pytest.mark.asyncio
    async def test_peer_death_does_not_call_callback(self):
        """peerDeath variant should be logged but not invoke the metrics callback."""
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def cb(m):
            received.append(m)

        receiver.callback = cb

        await receiver._process_capnp_message(
            _build_death_frame(peer_id="QmDeadPeer", reason="timeout")
        )
        assert received == []

    @pytest.mark.asyncio
    async def test_no_callback_does_not_raise(self):
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        receiver.callback = None
        # Should not raise even without a callback
        await receiver._process_capnp_message(_build_metrics_frame())


# ---------------------------------------------------------------------------
# MetricsReceiver – Cap'n Proto framing reader
# ---------------------------------------------------------------------------

class TestCapnProtoFrameReader:
    """Verify _read_capnp_frame correctly reconstructs standard-framing messages."""

    @pytest.mark.asyncio
    async def test_round_trip_via_framing(self):
        """Build a MetricsEvent, encode it, feed bytes to _read_capnp_frame, decode."""
        receiver = MetricsReceiver("/tmp/test_socket_not_used")
        received = []

        async def cb(m):
            received.append(m)

        receiver.callback = cb

        raw = _build_metrics_frame(peer_id="QmRoundTrip", latency_ms=99.0)

        # Feed bytes to _read_capnp_frame via a mock socket that drains the buffer.
        loop = asyncio.get_event_loop()
        pos = [0]

        async def mock_sock_recv(_conn, n):
            chunk = raw[pos[0]: pos[0] + n]
            pos[0] += n
            return chunk

        import unittest.mock as mock
        with mock.patch.object(loop, 'sock_recv', side_effect=mock_sock_recv):
            frame = await receiver._read_capnp_frame(loop, None)

        await receiver._process_capnp_message(frame)
        assert len(received) == 1
        assert received[0].peer_id == "QmRoundTrip"
        assert received[0].latency_ms == 99.0


# ---------------------------------------------------------------------------
# MetricsReceiver – socket safety
# ---------------------------------------------------------------------------

class TestMetricsReceiverSocketSafety:
    @pytest.mark.asyncio
    async def test_start_rejects_existing_non_socket_path(self):
        receiver = MetricsReceiver("/tmp/test_non_socket_path")
        with patch("os.path.exists", return_value=True), \
             patch("os.stat") as mock_stat:
            mock_stat.return_value.st_mode = stat.S_IFREG
            with pytest.raises(RuntimeError, match="Refusing to remove non-socket path"):
                await receiver.start(lambda *_: None)


# ---------------------------------------------------------------------------
# ControlSender – Cap'n Proto encoding
# ---------------------------------------------------------------------------

class TestControlSenderCapnProto:
    """Verify that ControlSender builds correctly-framed Cap'n Proto messages."""

    def test_initiate_discovery_encodes_count(self):
        sender = ControlSender("/tmp/test_socket", auth_token="")
        # Capture what gets sent
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        import asyncio as _asyncio
        _asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(7))

        assert len(sent) == 1
        # Decode the frame to verify (pycapnp 2.x requires context manager)
        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.which() == "initiateDiscovery"
            assert ctrl.initiateDiscovery.count == 7

    def test_connect_peer_encodes_multiaddr(self):
        sender = ControlSender("/tmp/test_socket", auth_token="")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(
            sender.connect_peer("/ip4/127.0.0.1/udp/4001/quic-v1")
        )

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.which() == "connectPeer"
            assert ctrl.connectPeer.multiaddr == "/ip4/127.0.0.1/udp/4001/quic-v1"

    def test_disconnect_peer_encodes_peer_id(self):
        sender = ControlSender("/tmp/test_socket", auth_token="")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(sender.disconnect_peer("QmPeer123"))

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.which() == "disconnectPeer"
            assert ctrl.disconnectPeer.peerId == "QmPeer123"

    def test_auth_token_included_in_message(self):
        sender = ControlSender("/tmp/test_socket", auth_token="secret")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(1))

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.authToken == "secret"

    def test_no_auth_token_field_empty(self):
        sender = ControlSender("/tmp/test_socket", auth_token="")
        sent = []
        sender.conn = type("FakeSock", (), {"send": lambda self, d: sent.append(d)})()

        asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(1))

        with _network_ml.ControlMessage.from_bytes(sent[0]) as ctrl:
            assert ctrl.authToken == ""

    def test_no_conn_does_not_raise(self):
        """Sending without a connection should silently do nothing."""
        sender = ControlSender("/tmp/test_socket")
        # No connection set
        asyncio.get_event_loop().run_until_complete(sender.initiate_discovery(1))


# ---------------------------------------------------------------------------
# GoInterface
# ---------------------------------------------------------------------------

class TestGoInterface:
    def test_init(self):
        gi = GoInterface("/tmp/test_socket")
        assert gi.control_sender is not None

    def test_close_without_connect(self):
        gi = GoInterface("/tmp/test_socket")
        gi.close()  # Should not raise


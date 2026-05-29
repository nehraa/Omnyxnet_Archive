package capnproto

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	capnp "capnproto.org/go/capnp/v3"

	"github.com/abhinavnehra/omnyxnet_network/go/logging"
	schema "github.com/abhinavnehra/omnyxnet_network/go/schema"

	"github.com/libp2p/go-libp2p/core/peer"
)

// controlReadDeadline is the maximum time the ControlReceiver waits for the
// next Cap'n Proto frame before considering the connection idle and closing it.
const controlReadDeadline = 30 * time.Second

// Metrics abstracts the concrete Metrics struct to avoid import cycles.
type Metrics interface {
	GetTimestamp() time.Time
	GetPeerID() peer.ID
	GetLatency() time.Duration
	GetThroughput() float64
	GetPacketLoss() float64
	GetErrorCount() int
	GetBytesSent() uint64
	GetBytesRecv() uint64
	GetStreamCount() int
	GetConnState() int
}

// MetricsStreamer sends Cap'n Proto MetricsEvent messages to the Python ML layer
// over a Unix socket.  Each message is encoded using the standard Cap'n Proto
// stream framing (multi-segment) so that capnp.NewDecoder / pycapnp can decode
// it transparently on the receiver side.
type MetricsStreamer struct {
	conn    net.Conn
	enc     *capnp.Encoder
	logger  *logging.Logger
	mu      sync.Mutex
	addr    string
}

// NewMetricsStreamer creates a streamer that will connect to the given Unix
// socket path on the first StreamMetrics call.
func NewMetricsStreamer(addr string) (*MetricsStreamer, error) {
	return &MetricsStreamer{
		addr:   addr,
		logger: logging.NewLogger(logging.LevelInfo),
	}, nil
}

// Connect establishes the connection to the Python ML layer, retrying up to 5
// times with linearly increasing back-off.
func (ms *MetricsStreamer) Connect() error {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	return ms.connectUnsafe()
}

// connectUnsafe is the non-locking variant; call only while holding ms.mu.
func (ms *MetricsStreamer) connectUnsafe() error {
	var conn net.Conn
	var err error
	for i := 0; i < 5; i++ {
		conn, err = net.Dial("unix", ms.addr)
		if err == nil {
			break
		}
		ms.logger.Warn("Failed to connect to ML layer, retrying…", "attempt", i+1, "error", err)
		time.Sleep(time.Second * time.Duration(i+1))
	}
	if err != nil {
		return fmt.Errorf("failed to connect to ML layer after retries: %w", err)
	}
	ms.conn = conn
	ms.enc = capnp.NewEncoder(conn) // one encoder per connection
	ms.logger.Info("Connected to ML layer (Cap'n Proto)", "addr", ms.addr)
	return nil
}

// StreamMetrics encodes m as a Cap'n Proto MetricsEvent{metrics: ...} frame and
// writes it to the ML layer.  If the connection is lost it reconnects once.
func (ms *MetricsStreamer) StreamMetrics(ctx context.Context, m Metrics) error {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	if ms.conn == nil {
		if err := ms.connectUnsafe(); err != nil {
			return fmt.Errorf("not connected to ML layer: %w", err)
		}
	}

	// Allocate a single-segment Cap'n Proto message.
	msg, seg, err := capnp.NewMessage(capnp.SingleSegment(nil))
	if err != nil {
		return fmt.Errorf("capnp: new message: %w", err)
	}

	// Build the MetricsEvent root and populate its 'metrics' variant.
	event, err := schema.NewRootMetricsEvent(seg)
	if err != nil {
		return fmt.Errorf("capnp: new MetricsEvent: %w", err)
	}
	mm, err := event.NewMetrics()
	if err != nil {
		return fmt.Errorf("capnp: new MetricsMessage: %w", err)
	}

	mm.SetTimestamp(uint64(m.GetTimestamp().Unix()))
	if err := mm.SetPeerId(m.GetPeerID().String()); err != nil {
		return err
	}
	mm.SetLatencyMs(float64(m.GetLatency().Milliseconds()))
	mm.SetThroughputBps(m.GetThroughput())
	mm.SetPacketLossPct(m.GetPacketLoss())
	mm.SetErrorCount(uint32(m.GetErrorCount()))
	mm.SetBytesSent(m.GetBytesSent())
	mm.SetBytesRecv(m.GetBytesRecv())
	mm.SetStreamCount(uint32(m.GetStreamCount()))
	mm.SetConnState(schema.ConnectionState(m.GetConnState()))

	// Write to the socket using Cap'n Proto standard stream framing.
	if err := ms.enc.Encode(msg); err != nil {
		ms.logger.Warn("Failed to write metrics frame", "error", err)
		ms.conn.Close()
		ms.conn = nil
		ms.enc = nil
		return err
	}
	return nil
}

// NotifyPeerDeath encodes a Cap'n Proto MetricsEvent{peerDeath: ...} frame and
// sends it to the ML layer so Python can evict the peer from the pool.
func (ms *MetricsStreamer) NotifyPeerDeath(ctx context.Context, peerID peer.ID, reason string) error {
	ms.mu.Lock()
	defer ms.mu.Unlock()

	if ms.conn == nil {
		return fmt.Errorf("not connected to ML layer")
	}

	msg, seg, err := capnp.NewMessage(capnp.SingleSegment(nil))
	if err != nil {
		return fmt.Errorf("capnp: new message: %w", err)
	}

	event, err := schema.NewRootMetricsEvent(seg)
	if err != nil {
		return fmt.Errorf("capnp: new MetricsEvent: %w", err)
	}
	death, err := event.NewPeerDeath()
	if err != nil {
		return fmt.Errorf("capnp: new PeerDeathNotification: %w", err)
	}
	if err := death.SetPeerId(peerID.String()); err != nil {
		return err
	}
	if err := death.SetReason(reason); err != nil {
		return err
	}

	if err := ms.enc.Encode(msg); err != nil {
		ms.logger.Warn("Failed to write peer-death frame", "error", err)
		ms.conn.Close()
		ms.conn = nil
		ms.enc = nil
		return err
	}
	return nil
}

// Close closes the underlying connection.
func (ms *MetricsStreamer) Close() error {
	ms.mu.Lock()
	defer ms.mu.Unlock()
	if ms.conn != nil {
		return ms.conn.Close()
	}
	return nil
}

type ControlReceiver struct {
	listener  net.Listener
	handler   ControlHandler
	logger    *logging.Logger
	addr      string
	authToken string
	ctx       context.Context
	cancel    context.CancelFunc
}

// ControlHandler handles the decoded control commands.
type ControlHandler interface {
	OnConnectPeer(multiaddr string) error
	OnDisconnectPeer(peerID string) error
	OnInitiateDiscovery(count int) error
	OnSetTargetPeerCount(count int) error
}

// NewControlReceiver creates a ControlReceiver bound to addr.
func NewControlReceiver(addr string, handler ControlHandler, authToken string) (*ControlReceiver, error) {
	return &ControlReceiver{
		addr:      addr,
		handler:   handler,
		logger:    logging.NewLogger(logging.LevelInfo),
		authToken: authToken,
	}, nil
}

// Start binds the Unix socket and begins accepting Cap'n Proto control frames.
func (cr *ControlReceiver) Start(ctx context.Context) error {
	cr.ctx, cr.cancel = context.WithCancel(ctx)

	if err := removeSocketIfExists(cr.addr); err != nil {
		return err
	}

	listener, err := net.Listen("unix", cr.addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", cr.addr, err)
	}
	if err := os.Chmod(cr.addr, 0o600); err != nil {
		listener.Close()
		return fmt.Errorf("failed to secure control socket permissions: %w", err)
	}

	cr.listener = listener
	cr.logger.Info("Control receiver listening (Cap'n Proto)", "addr", cr.addr)
	go cr.acceptLoop()
	return nil
}

func (cr *ControlReceiver) acceptLoop() {
	for {
		conn, err := cr.listener.Accept()
		if err != nil {
			select {
			case <-cr.ctx.Done():
				return
			default:
				cr.logger.Warn("Failed to accept control connection", "error", err)
				continue
			}
		}
		go cr.handleConnection(conn)
	}
}

// handleConnection reads Cap'n Proto ControlMessage frames from the connection
// until it is closed or the context is cancelled.
func (cr *ControlReceiver) handleConnection(conn net.Conn) {
	defer conn.Close()
	cr.logger.Info("Control connection established (Cap'n Proto)")

	// Use a buffered reader so the decoder can do efficient reads.
	dec := capnp.NewDecoder(bufio.NewReader(conn))

	for {
		select {
		case <-cr.ctx.Done():
			return
		default:
		}

		// A 30-second idle deadline prevents a hung connection from blocking
		// the goroutine indefinitely.
		conn.SetReadDeadline(time.Now().Add(controlReadDeadline))

		msg, err := dec.Decode()
		if err != nil {
			// Normal EOF / connection close — not an error.
			return
		}

		ctrl, err := schema.ReadRootControlMessage(msg)
		if err != nil {
			cr.logger.Warn("Failed to decode ControlMessage", "error", err)
			continue
		}

		cr.processControlMessage(ctrl)
	}
}

// processControlMessage authenticates (if configured) and dispatches ctrl to
// the appropriate ControlHandler method.
func (cr *ControlReceiver) processControlMessage(ctrl schema.ControlMessage) {
	// --- Authentication ---
	if cr.authToken != "" {
		token, err := ctrl.AuthToken()
		if err != nil || token != cr.authToken {
			cr.logger.Warn("Rejected unauthorized Cap'n Proto control message")
			return
		}
	}

	// --- Dispatch ---
	switch ctrl.Which() {
	case schema.ControlMessage_Which_initiateDiscovery:
		cmd, err := ctrl.InitiateDiscovery()
		if err != nil {
			return
		}
		if err := cr.handler.OnInitiateDiscovery(int(cmd.Count())); err != nil {
			cr.logger.Warn("OnInitiateDiscovery error", "error", err)
		}

	case schema.ControlMessage_Which_connectPeer:
		cmd, err := ctrl.ConnectPeer()
		if err != nil {
			return
		}
		addr, err := cmd.Multiaddr()
		if err != nil {
			return
		}
		if err := cr.handler.OnConnectPeer(addr); err != nil {
			cr.logger.Warn("OnConnectPeer error", "error", err)
		}

	case schema.ControlMessage_Which_disconnectPeer:
		cmd, err := ctrl.DisconnectPeer()
		if err != nil {
			return
		}
		pid, err := cmd.PeerId()
		if err != nil {
			return
		}
		if err := cr.handler.OnDisconnectPeer(pid); err != nil {
			cr.logger.Warn("OnDisconnectPeer error", "error", err)
		}

	case schema.ControlMessage_Which_setTargetPeerCount:
		cmd, err := ctrl.SetTargetPeerCount()
		if err != nil {
			return
		}
		if err := cr.handler.OnSetTargetPeerCount(int(cmd.Count())); err != nil {
			cr.logger.Warn("OnSetTargetPeerCount error", "error", err)
		}

	default:
		cr.logger.Warn("Unknown ControlMessage type", "which", ctrl.Which())
	}
}

// Stop cancels the context and closes the listener.
func (cr *ControlReceiver) Stop() error {
	if cr.cancel != nil {
		cr.cancel()
	}
	if cr.listener != nil {
		return cr.listener.Close()
	}
	return nil
}

// removeSocketIfExists safely removes a stale Unix socket at path, verifying
// that it is actually a socket owned by the current process.
func removeSocketIfExists(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("failed to create socket directory: %w", err)
	}

	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to inspect socket path: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to remove non-socket at %s", path)
	}
	fileStat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("unable to verify socket ownership at %s", path)
	}
	if fileStat.Uid != uint32(os.Getuid()) {
		return fmt.Errorf("refusing to remove socket not owned by current user: %s", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to remove stale socket: %w", err)
	}
	return nil
}


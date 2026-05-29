package capnproto

import (
	"bytes"
	"testing"

	capnp "capnproto.org/go/capnp/v3"

	"github.com/abhinavnehra/omnyxnet_network/go/logging"
	schema "github.com/abhinavnehra/omnyxnet_network/go/schema"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newTestLogger() *logging.Logger {
	return logging.NewLogger(logging.LevelDebug)
}

// mockControlHandler implements ControlHandler for testing.
type mockControlHandler struct {
	connectCalled    bool
	connectAddr      string
	disconnectCalled bool
	disconnectPeerID string
	discoverCalled   bool
	discoverCount    int
	setTargetCalled  bool
	setTargetCount   int
}

func (m *mockControlHandler) OnConnectPeer(addr string) error {
	m.connectCalled = true
	m.connectAddr = addr
	return nil
}

func (m *mockControlHandler) OnDisconnectPeer(peerID string) error {
	m.disconnectCalled = true
	m.disconnectPeerID = peerID
	return nil
}

func (m *mockControlHandler) OnInitiateDiscovery(count int) error {
	m.discoverCalled = true
	m.discoverCount = count
	return nil
}

func (m *mockControlHandler) OnSetTargetPeerCount(count int) error {
	m.setTargetCalled = true
	m.setTargetCount = count
	return nil
}

// buildControlMsg builds a Cap'n Proto ControlMessage, encodes it to a byte
// buffer, then decodes it back so processControlMessage sees a real struct.
func buildAndRound(authToken string, build func(*capnp.Segment, schema.ControlMessage)) schema.ControlMessage {
	msg, seg, _ := capnp.NewMessage(capnp.SingleSegment(nil))
	ctrl, _ := schema.NewRootControlMessage(seg)
	if authToken != "" {
		ctrl.SetAuthToken(authToken)
	}
	build(seg, ctrl)

	// Round-trip through a bytes buffer so we exercise the decoder path.
	var buf bytes.Buffer
	enc := capnp.NewEncoder(&buf)
	enc.Encode(msg)

	dec := capnp.NewDecoder(&buf)
	decoded, _ := dec.Decode()
	result, _ := schema.ReadRootControlMessage(decoded)
	return result
}

// ---------------------------------------------------------------------------
// TestProcessControlMessage
// ---------------------------------------------------------------------------

func TestProcessControlMessageDiscover(t *testing.T) {
	handler := &mockControlHandler{}
	cr := &ControlReceiver{handler: handler, logger: newTestLogger()}

	ctrl := buildAndRound("", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewInitiateDiscovery()
		cmd.SetCount(5)
	})
	cr.processControlMessage(ctrl)

	if !handler.discoverCalled {
		t.Fatal("expected OnInitiateDiscovery to be called")
	}
	if handler.discoverCount != 5 {
		t.Errorf("expected count=5, got %d", handler.discoverCount)
	}
}

func TestProcessControlMessageConnect(t *testing.T) {
	handler := &mockControlHandler{}
	cr := &ControlReceiver{handler: handler, logger: newTestLogger()}

	ctrl := buildAndRound("", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewConnectPeer()
		cmd.SetMultiaddr("/ip4/127.0.0.1/tcp/4001")
	})
	cr.processControlMessage(ctrl)

	if !handler.connectCalled {
		t.Fatal("expected OnConnectPeer to be called")
	}
	if handler.connectAddr != "/ip4/127.0.0.1/tcp/4001" {
		t.Errorf("unexpected addr: %s", handler.connectAddr)
	}
}

func TestProcessControlMessageDisconnect(t *testing.T) {
	handler := &mockControlHandler{}
	cr := &ControlReceiver{handler: handler, logger: newTestLogger()}

	ctrl := buildAndRound("", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewDisconnectPeer()
		cmd.SetPeerId("QmPeer123")
	})
	cr.processControlMessage(ctrl)

	if !handler.disconnectCalled {
		t.Fatal("expected OnDisconnectPeer to be called")
	}
	if handler.disconnectPeerID != "QmPeer123" {
		t.Errorf("unexpected peer ID: %s", handler.disconnectPeerID)
	}
}

func TestProcessControlMessageSetTarget(t *testing.T) {
	handler := &mockControlHandler{}
	cr := &ControlReceiver{handler: handler, logger: newTestLogger()}

	ctrl := buildAndRound("", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewSetTargetPeerCount()
		cmd.SetCount(30)
	})
	cr.processControlMessage(ctrl)

	if !handler.setTargetCalled {
		t.Fatal("expected OnSetTargetPeerCount to be called")
	}
	if handler.setTargetCount != 30 {
		t.Errorf("expected count=30, got %d", handler.setTargetCount)
	}
}

// ---------------------------------------------------------------------------
// TestProcessControlMessageAuthRequired
// ---------------------------------------------------------------------------

func TestProcessControlMessageAuthRequired(t *testing.T) {
	handler := &mockControlHandler{}
	cr := &ControlReceiver{handler: handler, logger: newTestLogger(), authToken: "secret-token"}

	// No auth token in message → rejected
	ctrl := buildAndRound("", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewConnectPeer()
		cmd.SetMultiaddr("/ip4/127.0.0.1/tcp/4001")
	})
	cr.processControlMessage(ctrl)
	if handler.connectCalled {
		t.Fatal("expected unauthenticated message to be rejected")
	}

	// Wrong token → rejected
	ctrl2 := buildAndRound("wrong-token", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewConnectPeer()
		cmd.SetMultiaddr("/ip4/127.0.0.1/tcp/4001")
	})
	cr.processControlMessage(ctrl2)
	if handler.connectCalled {
		t.Fatal("expected message with wrong token to be rejected")
	}

	// Correct token → accepted
	ctrl3 := buildAndRound("secret-token", func(seg *capnp.Segment, m schema.ControlMessage) {
		cmd, _ := m.NewConnectPeer()
		cmd.SetMultiaddr("/ip4/127.0.0.1/tcp/4001")
	})
	cr.processControlMessage(ctrl3)
	if !handler.connectCalled {
		t.Fatal("expected message with valid token to be accepted")
	}
}

// ---------------------------------------------------------------------------
// TestMetricsEventEncoding  – round-trip the metrics streamer encoding
// ---------------------------------------------------------------------------

func TestMetricsEventEncoding(t *testing.T) {
	msg, seg, err := capnp.NewMessage(capnp.SingleSegment(nil))
	if err != nil {
		t.Fatalf("new message: %v", err)
	}

	event, err := schema.NewRootMetricsEvent(seg)
	if err != nil {
		t.Fatalf("new MetricsEvent: %v", err)
	}

	mm, err := event.NewMetrics()
	if err != nil {
		t.Fatalf("new MetricsMessage: %v", err)
	}
	mm.SetTimestamp(1234567890)
	mm.SetPeerId("QmPeer1")
	mm.SetLatencyMs(42.5)
	mm.SetThroughputBps(1e6)
	mm.SetConnState(schema.ConnectionState_connected)

	// Encode to buffer, decode back.
	var buf bytes.Buffer
	capnp.NewEncoder(&buf).Encode(msg)

	dec := capnp.NewDecoder(&buf)
	decoded, err := dec.Decode()
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	ev, err := schema.ReadRootMetricsEvent(decoded)
	if err != nil {
		t.Fatalf("read MetricsEvent: %v", err)
	}

	if ev.Which() != schema.MetricsEvent_Which_metrics {
		t.Fatalf("expected metrics variant, got %v", ev.Which())
	}
	m, _ := ev.Metrics()
	if m.Timestamp() != 1234567890 {
		t.Errorf("timestamp mismatch")
	}
	pid, _ := m.PeerId()
	if pid != "QmPeer1" {
		t.Errorf("peer ID mismatch: %s", pid)
	}
	if m.LatencyMs() != 42.5 {
		t.Errorf("latency mismatch")
	}
	if m.ConnState() != schema.ConnectionState_connected {
		t.Errorf("conn state mismatch")
	}
}

func TestPeerDeathEventEncoding(t *testing.T) {
	msg, seg, _ := capnp.NewMessage(capnp.SingleSegment(nil))
	event, _ := schema.NewRootMetricsEvent(seg)
	death, _ := event.NewPeerDeath()
	death.SetPeerId("QmDeadPeer")
	death.SetReason("timeout")

	var buf bytes.Buffer
	capnp.NewEncoder(&buf).Encode(msg)

	dec := capnp.NewDecoder(&buf)
	decoded, _ := dec.Decode()
	ev, _ := schema.ReadRootMetricsEvent(decoded)

	if ev.Which() != schema.MetricsEvent_Which_peerDeath {
		t.Fatalf("expected peerDeath variant, got %v", ev.Which())
	}
	d, _ := ev.PeerDeath()
	pid, _ := d.PeerId()
	reason, _ := d.Reason()
	if pid != "QmDeadPeer" || reason != "timeout" {
		t.Errorf("unexpected values: pid=%s reason=%s", pid, reason)
	}
}


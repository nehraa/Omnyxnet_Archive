// client_test.go — Unit tests for the Go → Rust IPC client
//
// These tests use a local mock Unix socket server to exercise the framing
// protocol without requiring the actual Rust backend to be running.

package rustipc

import (
	"encoding/binary"
	"net"
	"path/filepath"
	"sync"
	"testing"
)

// mockServer runs a minimal framing server that echos success responses.
type mockServer struct {
	listener net.Listener
	socketPath string
	wg         sync.WaitGroup
	// responses maps MsgType → response payload.  If not set, returns empty success.
	responses map[MsgType][]byte
}

func newMockServer(t *testing.T) *mockServer {
	t.Helper()
	sockPath := filepath.Join(t.TempDir(), "test.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("mock server listen: %v", err)
	}
	s := &mockServer{
		listener:   ln,
		socketPath: sockPath,
		responses:  make(map[MsgType][]byte),
	}
	s.wg.Add(1)
	go s.serve()
	return s
}

func (s *mockServer) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *mockServer) handleConn(conn net.Conn) {
	defer conn.Close()
	for {
		// Read 8-byte header.
		header := make([]byte, 8)
		if _, err := readFull(conn, header); err != nil {
			return
		}
		msgType := MsgType(binary.LittleEndian.Uint32(header[:4]))
		payloadLen := binary.LittleEndian.Uint32(header[4:8])
		payload := make([]byte, payloadLen)
		if payloadLen > 0 {
			if _, err := readFull(conn, payload); err != nil {
				return
			}
		}

		// Build response.
		respPayload := s.responses[msgType]
		frame := make([]byte, 1+len(respPayload))
		frame[0] = 0 // success
		copy(frame[1:], respPayload)

		respLen := make([]byte, 4)
		binary.LittleEndian.PutUint32(respLen, uint32(len(frame)))
		conn.Write(respLen)
		conn.Write(frame)
	}
}

func (s *mockServer) stop() {
	s.listener.Close()
	s.wg.Wait()
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestConnect(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer c.Close()
}

func TestAllocateGhostBuffer(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	// Mock response: 8-byte uint64 buffer ID = 42.
	idBuf := make([]byte, 8)
	binary.LittleEndian.PutUint64(idBuf, 42)
	srv.responses[MsgAllocateGhostBuffer] = idBuf

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	id, err := c.AllocateGhostBuffer(1024)
	if err != nil {
		t.Fatalf("AllocateGhostBuffer: %v", err)
	}
	if id != 42 {
		t.Errorf("expected id=42, got %d", id)
	}
}

func TestEncryptData(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	// Mock: echo ciphertext = "encrypted"
	srv.responses[MsgEncryptData] = []byte("encrypted")

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ct, err := c.EncryptData("warrior", []byte("hello"))
	if err != nil {
		t.Fatalf("EncryptData: %v", err)
	}
	if string(ct) != "encrypted" {
		t.Errorf("unexpected ciphertext: %q", ct)
	}
}

func TestEncryptUnknownMode(t *testing.T) {
	c := NewClient("/tmp/no.sock")
	_, err := c.EncryptData("unknown_mode", []byte("x"))
	if err == nil {
		t.Fatal("expected error for unknown mode")
	}
}

func TestListRelics(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	srv.responses[MsgListRelics] = []byte(`["relic-001","relic-002"]`)

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ids, err := c.ListRelics()
	if err != nil {
		t.Fatalf("ListRelics: %v", err)
	}
	if len(ids) != 2 || ids[0] != "relic-001" {
		t.Errorf("unexpected relic list: %v", ids)
	}
}

func TestPurgeAllBuffers(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.PurgeAllBuffers(); err != nil {
		t.Fatalf("PurgeAllBuffers: %v", err)
	}
}

func TestInitiateBurn(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.InitiateBurn("dim-001", "alice"); err != nil {
		t.Fatalf("InitiateBurn: %v", err)
	}
}

func TestConfirmAndExecuteBurn(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if err := c.ConfirmBurn("dim-001", "bob"); err != nil {
		t.Fatalf("ConfirmBurn: %v", err)
	}
	if err := c.ExecuteBurn("dim-001", true); err != nil {
		t.Fatalf("ExecuteBurn: %v", err)
	}
}

func TestReconnectAfterFailure(t *testing.T) {
	// First server — connect, then stop it.
	srv1 := newMockServer(t)
	c := NewClient(srv1.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	srv1.stop()

	// Next call should fail (server is gone).
	_, err := c.AllocateGhostBuffer(64)
	if err == nil {
		t.Fatal("expected error after server stopped")
	}

	// Start a second server on the same path and retry — should reconnect.
	ln, lnErr := net.Listen("unix", srv1.socketPath)
	if lnErr != nil {
		t.Skip("cannot rebind socket path; skip reconnect test")
	}
	srv2 := &mockServer{
		listener:  ln,
		socketPath: srv1.socketPath,
		responses: map[MsgType][]byte{
			MsgPurgeAllBuffers: {},
		},
	}
	srv2.wg.Add(1)
	go srv2.serve()
	defer srv2.stop()

	if err2 := c.PurgeAllBuffers(); err2 != nil {
		t.Fatalf("PurgeAllBuffers after reconnect: %v", err2)
	}
}

func TestGetLastActivity(t *testing.T) {
	srv := newMockServer(t)
	defer srv.stop()

	ts := uint64(1708300000)
	tsBuf := make([]byte, 8)
	binary.LittleEndian.PutUint64(tsBuf, ts)
	srv.responses[MsgGetLastActivity] = tsBuf

	c := NewClient(srv.socketPath)
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	got, err := c.GetLastActivity("user-001")
	if err != nil {
		t.Fatalf("GetLastActivity: %v", err)
	}
	if uint64(got) != ts {
		t.Errorf("expected %d, got %d", ts, got)
	}
}

package p2pnet

import (
	"testing"

	"github.com/abhinavnehra/omnyxnet_network/go/config"
	multiaddr "github.com/multiformats/go-multiaddr"
)

func TestIsQUICMultiaddr(t *testing.T) {
	tests := []struct {
		name string
		addr string
		want bool
	}{
		{name: "quic v1", addr: "/ip4/0.0.0.0/udp/0/quic-v1", want: true},
		{name: "quic", addr: "/ip6/::/udp/0/quic", want: true},
		{name: "tcp only", addr: "/ip4/0.0.0.0/tcp/0", want: false},
		{name: "invalid", addr: "not-a-multiaddr", want: false},
		{name: "peer id contains quic text", addr: "/ip4/127.0.0.1/tcp/4001/p2p/Qm1quicABC", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ma, err := multiaddr.NewMultiaddr(tt.addr)
			if err != nil {
				if tt.want {
					t.Fatalf("unexpected parse error for %q: %v", tt.addr, err)
				}
				return
			}
			if got := isQUICMultiaddr(ma); got != tt.want {
				t.Fatalf("isQUICMultiaddr(%q) = %v, want %v", tt.addr, got, tt.want)
			}
		})
	}
}

func TestFilterQUICAddrs(t *testing.T) {
	quicAddr, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/udp/4001/quic-v1")
	tcpAddr, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/tcp/4001")

	filtered := filterQUICAddrs([]multiaddr.Multiaddr{tcpAddr, quicAddr})
	if len(filtered) != 1 {
		t.Fatalf("expected 1 QUIC address, got %d", len(filtered))
	}
	if filtered[0].String() != quicAddr.String() {
		t.Fatalf("expected %s, got %s", quicAddr.String(), filtered[0].String())
	}
}

func TestDeriveWebTransportAddrs(t *testing.T) {
	quicV1, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/udp/4001/quic-v1")
	quic, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/udp/4001/quic")
	tcp, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/tcp/4001")

	addrs := deriveWebTransportAddrs([]multiaddr.Multiaddr{quicV1, quic, tcp})
	// Only quic-v1 should get a WebTransport variant
	if len(addrs) != 1 {
		t.Fatalf("expected 1 WebTransport address, got %d", len(addrs))
	}
	expected := "/ip4/127.0.0.1/udp/4001/quic-v1/webtransport"
	if addrs[0].String() != expected {
		t.Fatalf("expected %s, got %s", expected, addrs[0].String())
	}
}

func TestDeriveWebTransportAddrsEmpty(t *testing.T) {
	addrs := deriveWebTransportAddrs(nil)
	if len(addrs) != 0 {
		t.Fatalf("expected empty result for nil input, got %d", len(addrs))
	}

	tcp, _ := multiaddr.NewMultiaddr("/ip4/127.0.0.1/tcp/4001")
	addrs = deriveWebTransportAddrs([]multiaddr.Multiaddr{tcp})
	if len(addrs) != 0 {
		t.Fatalf("expected no WebTransport addresses for TCP-only input, got %d", len(addrs))
	}
}

func TestExtractIPFromMultiaddr(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		wantIP  string
	}{
		{"ipv4 quic", "/ip4/192.168.1.1/udp/4001/quic-v1", "192.168.1.1"},
		{"ipv6", "/ip6/::1/udp/4001/quic-v1", "::1"},
		{"tcp ipv4", "/ip4/10.0.0.1/tcp/4001", "10.0.0.1"},
		{"no ip component", "/dns4/example.com/tcp/4001", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ma, err := multiaddr.NewMultiaddr(tt.addr)
			if err != nil {
				t.Fatalf("failed to parse multiaddr %q: %v", tt.addr, err)
			}
			got := extractIPFromMultiaddr(ma)
			if got != tt.wantIP {
				t.Fatalf("extractIPFromMultiaddr(%q) = %q, want %q", tt.addr, got, tt.wantIP)
			}
		})
	}
}

func TestExtractIPFromMultiaddrNil(t *testing.T) {
	if got := extractIPFromMultiaddr(nil); got != "" {
		t.Fatalf("expected empty string for nil multiaddr, got %q", got)
	}
}

func TestNewConnectionGater(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.MaxConnsPerIP = 3

	g := newConnectionGater(cfg)
	if g == nil {
		t.Fatal("expected non-nil connection gater")
	}

	// Outbound dials should always be allowed
	if !g.InterceptPeerDial("test") {
		t.Fatal("expected outbound peer dial to be allowed")
	}

	ma, _ := multiaddr.NewMultiaddr("/ip4/192.168.1.1/udp/4001/quic-v1")
	if !g.InterceptAddrDial("test", ma) {
		t.Fatal("expected outbound addr dial to be allowed")
	}
}

func TestConnectionGaterRateLimiting(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.MaxConnsPerIP = 2

	g := newConnectionGater(cfg)

	// Simulate inbound connections from the same IP
	ma, _ := multiaddr.NewMultiaddr("/ip4/1.2.3.4/udp/4001/quic-v1")
	connAddrs := &mockConnMultiaddrs{remote: ma}

	// First two should be allowed (<=MaxConnsPerIP)
	if !g.InterceptAccept(connAddrs) {
		t.Fatal("expected first connection to be allowed")
	}
	if !g.InterceptAccept(connAddrs) {
		t.Fatal("expected second connection to be allowed")
	}
	// Third should be blocked (exceeds MaxConnsPerIP=2)
	if g.InterceptAccept(connAddrs) {
		t.Fatal("expected third connection from same IP to be rate-limited")
	}
}

// mockConnMultiaddrs is a minimal implementation of network.ConnMultiaddrs for testing.
type mockConnMultiaddrs struct {
	remote multiaddr.Multiaddr
}

func (m *mockConnMultiaddrs) LocalMultiaddr() multiaddr.Multiaddr  { return m.remote }
func (m *mockConnMultiaddrs) RemoteMultiaddr() multiaddr.Multiaddr { return m.remote }


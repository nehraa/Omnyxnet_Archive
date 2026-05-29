package p2pnet

import (
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/abhinavnehra/omnyxnet_network/go/logging"
	"github.com/libp2p/go-libp2p/core/control"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	multiaddr "github.com/multiformats/go-multiaddr"
)

// connectionGater implements connmgr.ConnectionGater to rate-limit inbound
// connections per remote IP address and reject obviously abusive peers.
type connectionGater struct {
	config *config.Config
	logger *logging.Logger

	mu      sync.Mutex
	ipConns map[string]*ipBucket
}

type ipBucket struct {
	count     int
	windowEnd time.Time
}

const ipWindowDuration = time.Minute

func newConnectionGater(cfg *config.Config) *connectionGater {
	return &connectionGater{
		config:  cfg,
		logger:  logging.NewLogger(logging.LevelInfo),
		ipConns: make(map[string]*ipBucket),
	}
}

// InterceptPeerDial is called when dialing a remote peer. Allow all outbound dials.
func (g *connectionGater) InterceptPeerDial(_ peer.ID) bool {
	return true
}

// InterceptAddrDial is called when dialing a specific address. Allow all.
func (g *connectionGater) InterceptAddrDial(_ peer.ID, _ multiaddr.Multiaddr) bool {
	return true
}

// InterceptAccept is called when accepting an inbound connection.
// It rate-limits new connections per source IP. Expired windows are evicted
// only when a new bucket is created, avoiding O(n) scans on the hot path.
func (g *connectionGater) InterceptAccept(addrs network.ConnMultiaddrs) bool {
	ip := extractIPFromMultiaddr(addrs.RemoteMultiaddr())
	if ip == "" {
		return true
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now()
	bucket, exists := g.ipConns[ip]

	if !exists || now.After(bucket.windowEnd) {
		// Evict expired entries before inserting a new bucket so the map
		// stays bounded without scanning on every accept of a known IP.
		for k, b := range g.ipConns {
			if now.After(b.windowEnd) {
				delete(g.ipConns, k)
			}
		}
		g.ipConns[ip] = &ipBucket{count: 0, windowEnd: now.Add(ipWindowDuration)}
		bucket = g.ipConns[ip]
	}

	if bucket.count >= g.config.MaxConnsPerIP {
		g.logger.Warn("Connection gater: rate limiting IP", "ip", ip, "count", bucket.count)
		return false
	}

	bucket.count++
	return true
}

// InterceptSecured is called after the security handshake. Allow all authenticated peers.
func (g *connectionGater) InterceptSecured(_ network.Direction, _ peer.ID, _ network.ConnMultiaddrs) bool {
	return true
}

// InterceptUpgraded is called once a connection is fully set up. Allow all.
func (g *connectionGater) InterceptUpgraded(_ network.Conn) (bool, control.DisconnectReason) {
	return true, 0
}

// extractIPFromMultiaddr extracts the IP address string from a multiaddr.
// Returns an empty string if the address is not an IP-based address.
func extractIPFromMultiaddr(ma multiaddr.Multiaddr) string {
	if ma == nil {
		return ""
	}
	for _, proto := range ma.Protocols() {
		if proto.Name == "ip4" || proto.Name == "ip6" {
			val, err := ma.ValueForProtocol(proto.Code)
			if err == nil {
				return val
			}
		}
	}
	return ""
}

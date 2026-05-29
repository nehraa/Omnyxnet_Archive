// Package network provides the network wrapper for Omnyxnet_Network
package network

import (
	"context"

	omnyxnetconfig "github.com/abhinavnehra/omnyxnet_network/go/config"
	p2pnet "github.com/abhinavnehra/omnyxnet_network/go/p2pnet"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

// NetworkHandle is the interface for network operations
type NetworkHandle interface {
	// Connect to a peer by multiaddr
	Connect(ctx context.Context, addr string) error

	// Disconnect from a peer
	Disconnect(ctx context.Context, peerID peer.ID) error

	// Get list of connected peers
	GetPeers() []PeerInfo

	// Get detailed info about a specific peer
	GetPeerInfo(peerID peer.ID) (PeerInfo, error)

	// Send data by memory address (zero-copy)
	SendByAddress(ctx context.Context, peerID peer.ID, addr uintptr, size int, callback SendCallback) error

	// Send raw bytes directly to a peer
	SendBytes(ctx context.Context, peerID peer.ID, data []byte, callback SendCallback) error

	// Send data to multiple peers from same address
	SendToMultiple(ctx context.Context, peerIDs []peer.ID, addr uintptr, size int, callback SendCallback) error

	// Send raw bytes directly to multiple peers
	SendBytesToMultiple(ctx context.Context, peerIDs []peer.ID, data []byte, callback SendCallback) error

	// Start receiving from multiple peers
	StartMultiPeerReceiver(callback ReceiveCallback) error

	// Initiate peer discovery
	StartDiscovery(ctx context.Context) error

	// ── ML-Layer Control Handlers ──────────────────────────────────────────
	// These are invoked by the Python ML layer to manage peer connections
	// based on Receptor metrics.

	// OnConnectPeer is the ML-layer control handler for requesting a new
	// outbound connection to the peer at addr.
	OnConnectPeer(addr string) error

	// OnDisconnectPeer is the ML-layer control handler for disconnecting the
	// peer identified by peerIDStr.
	OnDisconnectPeer(peerIDStr string) error

	// OnInitiateDiscovery is the ML-layer control handler for triggering
	// discovery of count new peers.
	OnInitiateDiscovery(count int) error

	// OnSetTargetPeerCount is the ML-layer control handler for adjusting
	// the target peer count.
	OnSetTargetPeerCount(count int) error

	// Shutdown gracefully
	Shutdown(ctx context.Context) error

	// Get the libp2p host
	Host() host.Host
}

// Config is an alias for the Omnyxnet_Network config
type Config = omnyxnetconfig.Config

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() *omnyxnetconfig.Config {
	return omnyxnetconfig.LoadFromEnv()
}

// DefaultConfig returns configuration with default values
func DefaultConfig() *omnyxnetconfig.Config {
	return omnyxnetconfig.DefaultConfig()
}

// PeerInfo contains information about a peer
type PeerInfo struct {
	ID         peer.ID
	Addrs      []string
	Connected  bool
	Latency    int64
	Throughput float64
	PacketLoss float64
	ErrorCount int
}

// SendCallback is invoked when send completes
type SendCallback func(peerID peer.ID, err error)

// ReceiveCallback is invoked when data arrives from any peer
type ReceiveCallback func(peerID peer.ID, data []byte)

// networkHandle wraps the Omnyxnet_Network implementation
type networkHandle struct {
	impl p2pnet.NetworkHandle
}

// Initialize creates a new network handle
func Initialize(cfg *omnyxnetconfig.Config) (NetworkHandle, error) {
	impl, err := p2pnet.Initialize(cfg)
	if err != nil {
		return nil, err
	}
	return &networkHandle{impl: impl}, nil
}

func (h *networkHandle) Connect(ctx context.Context, addr string) error {
	return h.impl.Connect(ctx, addr)
}

func (h *networkHandle) Disconnect(ctx context.Context, peerID peer.ID) error {
	return h.impl.Disconnect(ctx, peerID)
}

func (h *networkHandle) GetPeers() []PeerInfo {
	peers := h.impl.GetPeers()
	result := make([]PeerInfo, len(peers))
	for i, p := range peers {
		result[i] = PeerInfo{
			ID:         p.ID,
			Addrs:      p.Addrs,
			Connected:  p.Connected,
			Latency:    p.Latency.Milliseconds(),
			Throughput: p.Throughput,
			PacketLoss: p.PacketLoss,
			ErrorCount: p.ErrorCount,
		}
	}
	return result
}

func (h *networkHandle) GetPeerInfo(peerID peer.ID) (PeerInfo, error) {
	p, err := h.impl.GetPeerInfo(peerID)
	if err != nil {
		return PeerInfo{}, err
	}
	return PeerInfo{
		ID:         p.ID,
		Addrs:      p.Addrs,
		Connected:  p.Connected,
		Latency:    p.Latency.Milliseconds(),
		Throughput: p.Throughput,
		PacketLoss: p.PacketLoss,
		ErrorCount: p.ErrorCount,
	}, nil
}

func (h *networkHandle) SendByAddress(ctx context.Context, peerID peer.ID, addr uintptr, size int, callback SendCallback) error {
	return h.impl.SendByAddress(ctx, peerID, addr, size, p2pnet.SendCallback(callback))
}

func (h *networkHandle) SendBytes(ctx context.Context, peerID peer.ID, data []byte, callback SendCallback) error {
	return h.impl.SendBytes(ctx, peerID, data, p2pnet.SendCallback(callback))
}

func (h *networkHandle) SendToMultiple(ctx context.Context, peerIDs []peer.ID, addr uintptr, size int, callback SendCallback) error {
	return h.impl.SendToMultiple(ctx, peerIDs, addr, size, p2pnet.SendCallback(callback))
}

func (h *networkHandle) SendBytesToMultiple(ctx context.Context, peerIDs []peer.ID, data []byte, callback SendCallback) error {
	return h.impl.SendBytesToMultiple(ctx, peerIDs, data, p2pnet.SendCallback(callback))
}

func (h *networkHandle) StartMultiPeerReceiver(callback ReceiveCallback) error {
	return h.impl.StartMultiPeerReceiver(p2pnet.ReceiveCallback(callback))
}

func (h *networkHandle) StartDiscovery(ctx context.Context) error {
	return h.impl.StartDiscovery(ctx)
}

func (h *networkHandle) OnConnectPeer(addr string) error {
	return h.impl.OnConnectPeer(addr)
}

func (h *networkHandle) OnDisconnectPeer(peerIDStr string) error {
	return h.impl.OnDisconnectPeer(peerIDStr)
}

func (h *networkHandle) OnInitiateDiscovery(count int) error {
	return h.impl.OnInitiateDiscovery(count)
}

func (h *networkHandle) OnSetTargetPeerCount(count int) error {
	return h.impl.OnSetTargetPeerCount(count)
}

func (h *networkHandle) Shutdown(ctx context.Context) error {
	return h.impl.Shutdown(ctx)
}

func (h *networkHandle) Host() host.Host {
	return h.impl.Host()
}

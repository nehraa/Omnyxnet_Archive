package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/omnyxnet/comms/pkg/mlcontrol"
	"github.com/omnyxnet/comms/pkg/network"
	"github.com/omnyxnet/comms/pkg/protocol"
	"github.com/omnyxnet/comms/pkg/rustipc"

	"github.com/libp2p/go-libp2p/core/peer"
)

// CommsPlatform is the main communication platform application
type CommsPlatform struct {
	networkHandler network.NetworkHandle
	cfg            *network.Config
	ctx            context.Context
	cancel         context.CancelFunc
	messageChan    chan *Message

	// rustClient bridges Go ↔ Rust backend (closes Section 3.2 IPC gap).
	rustClient *rustipc.Client
	// mlServer exposes Receptor metrics to the Python ML layer.
	mlServer *mlcontrol.MLControlServer
}

// Message represents a communication message
type Message struct {
	ID        string
	Sender    peer.ID
	Content   []byte
	Timestamp time.Time
}

// NewCommsPlatform creates a new communication platform instance
func NewCommsPlatform(cfg *network.Config) (*CommsPlatform, error) {
	ctx, cancel := context.WithCancel(context.Background())

	cp := &CommsPlatform{
		cfg:         cfg,
		ctx:         ctx,
		cancel:      cancel,
		messageChan: make(chan *Message, 100),
	}

	// Initialize network using Omnyxnet_Network
	netHandler, err := network.Initialize(cfg)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to initialize network: %w", err)
	}
	cp.networkHandler = netHandler

	// Initialize Go → Rust IPC client (Requirement 23.1 / Section 3.2 gap).
	rustSocketPath := os.Getenv("OMNYXNET_RUST_SOCKET")
	if rustSocketPath == "" {
		rustSocketPath = "/tmp/omnyxnet_backend.sock"
	}
	cp.rustClient = rustipc.NewClient(rustSocketPath)
	// Non-fatal: backend may not be running yet.
	if err := cp.rustClient.Connect(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Rust IPC unavailable: %v\n", err)
	}

	// Initialize ML control server.
	mlListenAddr := os.Getenv("OMNYXNET_ML_LISTEN")
	if mlListenAddr == "" {
		mlListenAddr = "127.0.0.1:8080"
	}
	mlPushURL := os.Getenv("OMNYXNET_ML_PUSH_URL")
	cp.mlServer = mlcontrol.NewMLControlServer(mlListenAddr, netHandler, mlPushURL)

	return cp, nil
}

// Start starts the communication platform
func (cp *CommsPlatform) Start() error {
	fmt.Println("Starting OmnyxNet Communications Platform...")

	// Start receiving messages from peers
	err := cp.networkHandler.StartMultiPeerReceiver(cp.handleIncomingData)
	if err != nil {
		return fmt.Errorf("failed to start receiver: %w", err)
	}

	// Start peer discovery
	if err := cp.networkHandler.StartDiscovery(cp.ctx); err != nil {
		return fmt.Errorf("failed to start discovery: %w", err)
	}

	// Start ML control server in background.
	go func() {
		if err := cp.mlServer.Run(cp.ctx); err != nil {
			fmt.Fprintf(os.Stderr, "ML control server error: %v\n", err)
		}
	}()
	// Push Receptor metrics to the ML layer every 5 seconds.
	cp.mlServer.StartReceptorPush(cp.ctx, 5*time.Second)

	// Update last-activity in the Rust identity manager (Requirement 16.1).
	localID := cp.networkHandler.Host().ID().String()
	if err2 := cp.rustClient.UpdateLastActivity(localID); err2 != nil {
		// Non-fatal: log and continue.
		fmt.Fprintf(os.Stderr, "UpdateLastActivity: %v\n", err2)
	}

	fmt.Printf("Communications platform started. Node ID: %s\n", cp.networkHandler.Host().ID())
	fmt.Printf("Listening on: %v\n", cp.networkHandler.Host().Addrs())

	return nil
}

// SendMessage sends a message to a peer using zero-copy (recommended for large messages)
func (cp *CommsPlatform) SendMessage(peerID peer.ID, data []byte) error {
	callback := func(p peer.ID, err error) {
		if err != nil {
			fmt.Printf("Send to %s failed: %v\n", p, err)
		} else {
			fmt.Printf("Send to %s completed\n", p)
		}
	}
	return cp.networkHandler.SendBytes(cp.ctx, peerID, data, callback)
}

// SendMessageToMultiple sends a message to multiple peers
func (cp *CommsPlatform) SendMessageToMultiple(peerIDs []peer.ID, data []byte) error {
	callback := func(p peer.ID, err error) {
		if err != nil {
			fmt.Printf("Multicast to %s failed: %v\n", p, err)
		}
	}
	return cp.networkHandler.SendBytesToMultiple(cp.ctx, peerIDs, data, callback)
}

// ConnectToPeer connects to a specific peer by address
func (cp *CommsPlatform) ConnectToPeer(addr string) error {
	return cp.networkHandler.Connect(cp.ctx, addr)
}

// DisconnectFromPeer disconnects from a peer
func (cp *CommsPlatform) DisconnectFromPeer(peerID peer.ID) error {
	return cp.networkHandler.Disconnect(cp.ctx, peerID)
}

// GetConnectedPeers returns list of connected peers
func (cp *CommsPlatform) GetConnectedPeers() []network.PeerInfo {
	return cp.networkHandler.GetPeers()
}

// InitiateBurn sends a Mutual Burn request to the remote peer and notifies
// the Rust backend.  Implements Requirement 14 end-to-end.
func (cp *CommsPlatform) InitiateBurn(dimensionID, localUserID string, remotePeer peer.ID, signingKey []byte) error {
	// Notify Rust backend.
	if err := cp.rustClient.InitiateBurn(dimensionID, localUserID); err != nil {
		fmt.Fprintf(os.Stderr, "InitiateBurn Rust: %v\n", err)
	}
	// Notify remote peer via p2p channel.
	handler := protocol.NewHandler(
		dimensionID, localUserID, signingKey,
		func(ctx context.Context, pID peer.ID, data []byte) error {
			return cp.networkHandler.SendBytes(ctx, pID, data, nil)
		},
		func(dimID string, deleteRelics bool) {
			cp.onBurnExecuted(dimID, deleteRelics)
		},
		nil,
	)
	return handler.InitiateBurn(cp.ctx, remotePeer, true)
}

// onBurnExecuted is called when a Mutual Burn has been agreed by both parties.
// Purges Ghost Protocol buffers and triggers Rust ExecuteBurn.
func (cp *CommsPlatform) onBurnExecuted(dimensionID string, deleteRelics bool) {
	localID := cp.networkHandler.Host().ID().String()
	// Register both confirmations so ExecuteBurn doesn't reject us.
	_ = cp.rustClient.ConfirmBurn(dimensionID, localID)
	if err := cp.rustClient.ExecuteBurn(dimensionID, deleteRelics); err != nil {
		fmt.Fprintf(os.Stderr, "ExecuteBurn Rust: %v\n", err)
	}
}

// handleIncomingData processes incoming data from peers
func (cp *CommsPlatform) handleIncomingData(peerID peer.ID, data []byte) {
	msg := &Message{
		ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
		Sender:    peerID,
		Content:   data,
		Timestamp: time.Now(),
	}

	select {
	case cp.messageChan <- msg:
		fmt.Printf("Received %d bytes from %s\n", len(data), peerID)
	default:
		fmt.Println("Message channel full, dropping message")
	}
}

// GetMessageChan returns the message channel for consuming incoming messages
func (cp *CommsPlatform) GetMessageChan() <-chan *Message {
	return cp.messageChan
}

// Broadcast sends a message to all connected peers
func (cp *CommsPlatform) Broadcast(data []byte) error {
	peers := cp.GetConnectedPeers()
	if len(peers) == 0 {
		return fmt.Errorf("no peers connected")
	}
	peerIDs := make([]peer.ID, len(peers))
	for i, p := range peers {
		peerIDs[i] = p.ID
	}
	return cp.SendMessageToMultiple(peerIDs, data)
}

// Shutdown gracefully shuts down the platform
func (cp *CommsPlatform) Shutdown() error {
	cp.cancel()
	fmt.Println("Shutting down communications platform...")
	_ = cp.rustClient.Close()
	if err := cp.networkHandler.Shutdown(cp.ctx); err != nil {
		return fmt.Errorf("network shutdown error: %w", err)
	}
	fmt.Println("Communications platform stopped")
	return nil
}

func main() {
	cfg := network.LoadFromEnv()
	cfg.TargetPeerCount = 10
	cfg.EnableMDNS = true

	platform, err := NewCommsPlatform(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create platform: %v\n", err)
		os.Exit(1)
	}

	if err := platform.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start platform: %v\n", err)
		os.Exit(1)
	}

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				peers := platform.GetConnectedPeers()
				fmt.Printf("Status: %d connected peers\n", len(peers))
				for _, p := range peers {
					fmt.Printf("  - %s (latency: %dms)\n", p.ID, p.Latency)
				}
			case msg := <-platform.GetMessageChan():
				fmt.Printf("Message from %s: %s\n", msg.Sender, string(msg.Content))
			case <-platform.ctx.Done():
				return
			}
		}
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	fmt.Println("Press Ctrl+C to stop.")
	<-sigChan
	fmt.Println("Shutdown signal received...")
	if err := platform.Shutdown(); err != nil {
		fmt.Fprintf(os.Stderr, "Shutdown error: %v\n", err)
		os.Exit(1)
	}
}

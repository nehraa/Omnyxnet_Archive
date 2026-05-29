package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/capnproto"
	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/abhinavnehra/omnyxnet_network/go/ipc"
	"github.com/abhinavnehra/omnyxnet_network/go/logging"
	"github.com/abhinavnehra/omnyxnet_network/go/p2pnet"
	"github.com/libp2p/go-libp2p/core/peer"
)

func main() {
	// Set up logging
	logging.SetGlobalLevel(logging.LevelInfo)
	logger := logging.NewLogger(logging.LevelInfo)

	logger.Info("Starting Omnyxnet Network Layer")

	// Load configuration
	cfg := config.LoadFromEnv()

	// Override for testing
	cfg.TargetPeerCount = 10
	cfg.EnableMDNS = true

	logger.Info("Configuration loaded",
		"target_peers", cfg.TargetPeerCount,
		"enable_mdns", cfg.EnableMDNS,
	)

	// Connect to Rust backend
	logger.Info("Connecting to Rust backend...")
	rustClient, err := ipc.NewClient("127.0.0.1:9000")
	if err != nil {
		logger.Error("Failed to connect to Rust backend", "error", err)
		logger.Warn("Continuing without Rust backend integration")
		rustClient = nil
	} else {
		logger.Info("Connected to Rust backend successfully")
		
		// Generate encryption key
		if _, err := rustClient.Call("generate_key", map[string]interface{}{
			"mode": "warrior",
		}); err != nil {
			logger.Warn("Failed to generate encryption key", "error", err)
		}
	}

	// Initialize network
	ctx := context.Background()
	network, err := p2pnet.Initialize(cfg)
	if err != nil {
		logger.Error("Failed to initialize network", "error", err)
		os.Exit(1)
	}

	logger.Info("Network initialized successfully",
		"host_id", network.Host().ID(),
		"addrs", network.Host().Addrs(),
	)

	// Start peer discovery
	if err := network.StartDiscovery(ctx); err != nil {
		logger.Error("Failed to start discovery", "error", err)
		os.Exit(1)
	}

	// Start multi-peer receiver with encryption
	if err := network.StartMultiPeerReceiver(func(peerID peer.ID, data []byte) {
		logger.Info("Received data from peer",
			"peer", peerID,
			"size", len(data),
		)
		
		// Decrypt if Rust backend is available
		if rustClient != nil {
			decrypted, err := rustClient.DecryptData(data, "warrior")
			if err != nil {
				logger.Error("Failed to decrypt data", "error", err)
				return
			}
			
			// Forward decrypted message to frontend via Rust
			if err := rustClient.SendMessageToFrontend(map[string]interface{}{
				"type":       "MessageReceived",
				"sender_id":  peerID.String(),
				"content":    string(decrypted),
				"timestamp":  time.Now().Unix(),
				"encryption": "warrior",
			}); err != nil {
				logger.Error("Failed to forward message to frontend", "error", err)
			}
		}
	}); err != nil {
		logger.Error("Failed to start multi-peer receiver", "error", err)
	}

	// Initialize Cap'n Proto communication with Python ML layer
	metricsStreamer, err := capnproto.NewMetricsStreamer("/tmp/omnyxnet_ml.sock")
	if err != nil {
		logger.Error("Failed to create metrics streamer", "error", err)
	} else {
		// Connect to Python ML layer (will retry in background)
		go func() {
			for i := 0; i < 10; i++ {
				if err := metricsStreamer.Connect(); err == nil {
					logger.Info("Connected to Python ML layer")
					break
				}
				logger.Warn("Waiting for Python ML layer...", "attempt", i+1)
				time.Sleep(time.Second * 2)
			}
		}()
	}

	// Start control receiver for ML layer commands
	controlReceiver, err := capnproto.NewControlReceiver(
		"/tmp/omnyxnet_go.sock",
		network, // network implements ControlHandler interface
		"", // no auth token for now
	)
	if err != nil {
		logger.Error("Failed to create control receiver", "error", err)
	} else {
		if err := controlReceiver.Start(ctx); err != nil {
			logger.Error("Failed to start control receiver", "error", err)
		}
	}

	// Print status periodically and send to Rust backend
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for range ticker.C {
			peers := network.GetPeers()
			logger.Info("Network status",
				"connected_peers", len(peers),
				"target", cfg.TargetPeerCount,
			)

			// Send metrics to Rust backend for frontend
			if rustClient != nil {
				if err := rustClient.SendMessageToFrontend(map[string]interface{}{
					"type":            "MetricsUpdate",
					"active_peers":    len(peers),
					"total_power":     float64(len(peers)) * 100.0,
					"active_sessions": 1,
					"encryption_level": "Warrior",
					"ram_usage":       50.0,
					"throughput":      1024.0,
				}); err != nil {
					logger.Error("Failed to send metrics", "error", err)
				}
			}

			// Print details of connected peers
			for _, peerInfo := range peers {
				logger.Info("Peer info",
					"peer", peerInfo.ID,
					"latency", peerInfo.Latency,
					"throughput", fmt.Sprintf("%.2f KB/s", peerInfo.Throughput/1024),
					"connected_at", peerInfo.ConnectedAt.Format(time.RFC3339),
				)
			}
		}
	}()

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	logger.Info("Network layer running. Press Ctrl+C to stop.")
	<-sigChan

	logger.Info("Shutdown signal received, cleaning up...")

	// Graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Close Rust client
	if rustClient != nil {
		if err := rustClient.Close(); err != nil {
			logger.Error("Error closing Rust client", "error", err)
		}
	}

	// Shutdown control receiver
	if controlReceiver != nil {
		if err := controlReceiver.Stop(); err != nil {
			logger.Error("Error shutting down control receiver", "error", err)
		}
	}

	// Close metrics streamer
	if metricsStreamer != nil {
		if err := metricsStreamer.Close(); err != nil {
			logger.Error("Error closing metrics streamer", "error", err)
		}
	}

	if err := network.Shutdown(shutdownCtx); err != nil {
		logger.Error("Error during shutdown", "error", err)
	} else {
		logger.Info("Shutdown complete")
	}
}

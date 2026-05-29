// Package mlcontrol bridges the ML layer (Python AI module) with the Go
// networking layer.
//
// The ML layer observes Receptor metrics (latency, bandwidth, packet loss) and
// sends control commands back to the networking layer via this package:
//
//   OnConnectPeer(addr)         — request a new outbound connection
//   OnDisconnectPeer(peerID)    — drop a poorly performing peer
//   OnInitiateDiscovery(n)      — trigger discovery of n new peers
//   OnSetTargetPeerCount(n)     — adjust the target peer count
//
// This package provides:
//  1. An HTTP/JSON control endpoint that the Python ML layer calls.
//  2. A Receptor metrics push loop that streams metrics to the ML layer.
//
// Requirement: Networking Module §ML-Driven Peer Management
package mlcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/omnyxnet/comms/pkg/network"
)

// ReceptorMetrics is a snapshot of connection quality for a single peer.
type ReceptorMetrics struct {
	PeerID     string    `json:"peer_id"`
	LatencyMs  int64     `json:"latency_ms"`
	PacketLoss float32   `json:"packet_loss"`
	LastSeen   time.Time `json:"last_seen"`
}

// ControlCommand is an instruction sent from the ML layer to the network.
type ControlCommand struct {
	// Type: "connect", "disconnect", "discover", "set_target_count"
	Type string `json:"type"`
	// Addr is used for connect commands.
	Addr string `json:"addr,omitempty"`
	// PeerID is used for disconnect commands.
	PeerID string `json:"peer_id,omitempty"`
	// Count is used for discover and set_target_count commands.
	Count int `json:"count,omitempty"`
}

// MLControlServer hosts the HTTP control endpoint for the Python ML layer.
type MLControlServer struct {
	listenAddr string
	handler    network.NetworkHandle
	mu         sync.RWMutex
	// ML layer push endpoint (Python HTTP server).
	mlPushURL string
}

// NewMLControlServer creates a control server that exposes the given
// NetworkHandle to the ML layer via HTTP.
func NewMLControlServer(listenAddr string, handler network.NetworkHandle, mlPushURL string) *MLControlServer {
	return &MLControlServer{
		listenAddr: listenAddr,
		handler:    handler,
		mlPushURL:  mlPushURL,
	}
}

// Run starts the HTTP control server.  It blocks until ctx is cancelled.
func (s *MLControlServer) Run(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/control", s.handleControl)
	mux.HandleFunc("/metrics", s.handleMetrics)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	srv := &http.Server{
		Addr:         s.listenAddr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("ML control server: %w", err)
	}
	return nil
}

// handleControl processes a JSON ControlCommand from the ML layer.
func (s *MLControlServer) handleControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var cmd ControlCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	var err error
	switch cmd.Type {
	case "connect":
		err = s.handler.OnConnectPeer(cmd.Addr)
	case "disconnect":
		err = s.handler.OnDisconnectPeer(cmd.PeerID)
	case "discover":
		err = s.handler.OnInitiateDiscovery(cmd.Count)
	case "set_target_count":
		err = s.handler.OnSetTargetPeerCount(cmd.Count)
	default:
		http.Error(w, fmt.Sprintf("unknown command type %q", cmd.Type), http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"success":true}`))
}

// handleMetrics returns the current Receptor metrics for all peers as JSON.
func (s *MLControlServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	peers := s.handler.GetPeers()
	metrics := make([]ReceptorMetrics, 0, len(peers))
	for _, p := range peers {
		metrics = append(metrics, ReceptorMetrics{
			PeerID:      p.ID.String(),
			LatencyMs:   p.Latency,
			PacketLoss:  float32(p.PacketLoss),
			LastSeen:    time.Now(),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(metrics)
}

// StartReceptorPush launches a background goroutine that periodically pushes
// Receptor metrics to the ML layer at mlPushURL.
//
// The ML layer uses these metrics to decide when to connect, disconnect, or
// trigger discovery (ML-driven peer management flow).
func (s *MLControlServer) StartReceptorPush(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		client := &http.Client{Timeout: 5 * time.Second}

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if s.mlPushURL == "" {
					continue
				}
				if err := s.pushMetrics(ctx, client); err != nil {
					// Non-fatal: ML layer may not be running yet.
					_ = err
				}
			}
		}
	}()
}

// pushMetrics serialises Receptor metrics and HTTP-POSTs them to the ML layer.
func (s *MLControlServer) pushMetrics(ctx context.Context, client *http.Client) error {
	peers := s.handler.GetPeers()
	metrics := make([]ReceptorMetrics, 0, len(peers))
	for _, p := range peers {
		metrics = append(metrics, ReceptorMetrics{
			PeerID:      p.ID.String(),
			LatencyMs:   p.Latency,
			PacketLoss:  float32(p.PacketLoss),
			LastSeen:    time.Now(),
		})
	}

	body, err := json.Marshal(metrics)
	if err != nil {
		return fmt.Errorf("marshal metrics: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.mlPushURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build metrics push request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("metrics push to ML layer: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		return fmt.Errorf("metrics push: ML layer returned %d", resp.StatusCode)
	}
	return nil
}

// Package mesh implements the Mesh Networking Manager.
//
// On mobile devices (iOS/Android) the OS provides Bluetooth Low Energy and
// Wi-Fi Direct APIs for local peer discovery and data transfer.  This package
// provides:
//
//   1. A MeshNode interface that represents a local peer discovered via BLE/
//      Wi-Fi Direct and converts it to a standard Omnyxnet multiaddr.
//   2. A MeshManager that orchestrates multi-hop routing with TTL limiting
//      and topology management.
//   3. HTTP proxy handlers that the mobile SDK calls to report discovered
//      BLE/Wi-Fi Direct peers.
//
// Requirement: Networking Module §Mesh Networking Manager
package mesh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Transport identifies the local-area transport used to discover a peer.
type Transport string

const (
	TransportBLE      Transport = "ble"       // Bluetooth Low Energy
	TransportWiFiDirect Transport = "wifi_direct" // Wi-Fi Direct (P2P)
)

// maxTTL is the maximum number of relay hops allowed in the mesh.
const maxTTL = 3

// MeshNode represents a nearby peer discovered via local radio.
type MeshNode struct {
	// PeerID is the Omnyxnet peer ID (base58 multihash).
	PeerID string
	// MultiAddr is the libp2p multiaddr used to connect to this peer.
	MultiAddr string
	// Transport is the radio technology used to discover the peer.
	Transport Transport
	// RSSI is the received signal strength (dBm).  Lower magnitude = stronger.
	RSSI int
	// LastSeen is the time at which the peer was last advertised.
	LastSeen time.Time
}

// MeshEdge represents a link between two mesh nodes.
type MeshEdge struct {
	From      string
	To        string
	Hops      int
	LatencyMs int
}

// MeshTopology is a snapshot of the current mesh network graph.
type MeshTopology struct {
	Nodes []string
	Edges []MeshEdge
}

// MeshManager manages local-area mesh peer discovery and multi-hop routing.
type MeshManager struct {
	mu        sync.RWMutex
	nodes     map[string]*MeshNode  // key: PeerID
	edges     []MeshEdge
	enabled   bool
	// connectFn is called when a new mesh node should be connected via libp2p.
	connectFn func(ctx context.Context, multiAddr string) error
}

// NewMeshManager creates a MeshManager.
//
// connectFn is invoked when a new mesh neighbour is discovered and should be
// connected via the main NetworkHandle.
func NewMeshManager(connectFn func(ctx context.Context, multiAddr string) error) *MeshManager {
	return &MeshManager{
		nodes:     make(map[string]*MeshNode),
		connectFn: connectFn,
	}
}

// Enable or disable mesh mode.
func (m *MeshManager) Enable(enable bool) {
	m.mu.Lock()
	m.enabled = enable
	m.mu.Unlock()
}

// IsEnabled returns true if mesh mode is active.
func (m *MeshManager) IsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled
}

// AddNode registers or updates a locally discovered mesh node.
// If the node is new and mesh mode is enabled, an outbound connection is
// initiated via connectFn.
func (m *MeshManager) AddNode(ctx context.Context, node MeshNode) error {
	m.mu.Lock()
	_, existed := m.nodes[node.PeerID]
	m.nodes[node.PeerID] = &node
	enabled := m.enabled
	m.mu.Unlock()

	if !existed && enabled && m.connectFn != nil {
		if err := m.connectFn(ctx, node.MultiAddr); err != nil {
			// Non-fatal: log and continue.
			return fmt.Errorf("mesh connect to %s: %w", node.PeerID, err)
		}
	}
	return nil
}

// RemoveNode unregisters a mesh node (e.g. when BLE advertisement stops).
func (m *MeshManager) RemoveNode(peerID string) {
	m.mu.Lock()
	delete(m.nodes, peerID)
	m.mu.Unlock()
}

// GetTopology returns a snapshot of the current mesh topology.
func (m *MeshManager) GetTopology() MeshTopology {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nodeIDs := make([]string, 0, len(m.nodes))
	for id := range m.nodes {
		nodeIDs = append(nodeIDs, id)
	}
	edges := make([]MeshEdge, len(m.edges))
	copy(edges, m.edges)
	return MeshTopology{Nodes: nodeIDs, Edges: edges}
}

// UpdateEdge records a routing edge between two mesh nodes.
func (m *MeshManager) UpdateEdge(from, to string, hops, latencyMs int) error {
	if hops > maxTTL {
		return fmt.Errorf("mesh: hop count %d exceeds max TTL %d", hops, maxTTL)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Update existing edge or append a new one.
	for i, e := range m.edges {
		if e.From == from && e.To == to {
			m.edges[i].Hops = hops
			m.edges[i].LatencyMs = latencyMs
			return nil
		}
	}
	m.edges = append(m.edges, MeshEdge{
		From:      from,
		To:        to,
		Hops:      hops,
		LatencyMs: latencyMs,
	})
	return nil
}

// PruneStaleNodes removes nodes that have not been seen for more than maxAge.
func (m *MeshManager) PruneStaleNodes(maxAge time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for id, node := range m.nodes {
		if node.LastSeen.Before(cutoff) {
			delete(m.nodes, id)
			removed++
		}
	}
	return removed
}

// ─────────────────────────────────────────────────────────────────────────────
// HTTP handlers — called by the mobile SDK to report BLE/Wi-Fi Direct events
// ─────────────────────────────────────────────────────────────────────────────

// RegisterHTTPHandlers mounts the mesh management endpoints on mux.
func (m *MeshManager) RegisterHTTPHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/mesh/peer/add", m.handleAddPeer)
	mux.HandleFunc("/mesh/peer/remove", m.handleRemovePeer)
	mux.HandleFunc("/mesh/topology", m.handleTopology)
}

// handleAddPeer accepts a JSON MeshNode advertisement from the mobile SDK.
func (m *MeshManager) handleAddPeer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var node MeshNode
	if err := json.NewDecoder(r.Body).Decode(&node); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	node.LastSeen = time.Now()
	if err := m.AddNode(r.Context(), node); err != nil {
		// Non-fatal connection errors do not cause a 5xx response.
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"success":false,"error":%q}`, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"success":true}`))
}

// handleRemovePeer accepts a JSON {"peer_id":"..."} removal request.
func (m *MeshManager) handleRemovePeer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PeerID string `json:"peer_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	m.RemoveNode(req.PeerID)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"success":true}`))
}

// handleTopology returns the current mesh topology as JSON.
func (m *MeshManager) handleTopology(w http.ResponseWriter, r *http.Request) {
	topology := m.GetTopology()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(topology)
}

package mesh_test

import (
	"context"
	"testing"
	"time"

	"github.com/omnyxnet/comms/pkg/mesh"
)

func makeMesh(t *testing.T) *mesh.MeshManager {
	t.Helper()
	connected := make([]string, 0)
	connectFn := func(_ context.Context, addr string) error {
		connected = append(connected, addr)
		return nil
	}
	m := mesh.NewMeshManager(connectFn)
	return m
}

func TestMeshEnable(t *testing.T) {
	m := makeMesh(t)
	if m.IsEnabled() {
		t.Fatal("Expected mesh to be disabled by default")
	}
	m.Enable(true)
	if !m.IsEnabled() {
		t.Fatal("Expected mesh to be enabled after Enable(true)")
	}
}

func TestMeshAddAndGetTopology(t *testing.T) {
	m := makeMesh(t)
	m.Enable(true)

	node := mesh.MeshNode{
		PeerID:    "peer1",
		MultiAddr: "/ip4/192.168.1.1/udp/5001/quic-v1/p2p/peer1",
		Transport: mesh.TransportBLE,
		RSSI:      -70,
		LastSeen:  time.Now(),
	}
	// connectFn will be called but will add to the slice.
	err := m.AddNode(context.Background(), node)
	if err != nil {
		t.Fatalf("AddNode: %v", err)
	}

	topo := m.GetTopology()
	if len(topo.Nodes) != 1 {
		t.Fatalf("Expected 1 node, got %d", len(topo.Nodes))
	}
	if topo.Nodes[0] != "peer1" {
		t.Fatalf("Expected node ID 'peer1', got %q", topo.Nodes[0])
	}
}

func TestMeshRemoveNode(t *testing.T) {
	m := makeMesh(t)
	m.Enable(false) // disabled: no auto-connect
	node := mesh.MeshNode{
		PeerID:   "peer2",
		LastSeen: time.Now(),
	}
	_ = m.AddNode(context.Background(), node)
	m.RemoveNode("peer2")
	topo := m.GetTopology()
	if len(topo.Nodes) != 0 {
		t.Fatalf("Expected 0 nodes after removal, got %d", len(topo.Nodes))
	}
}

func TestMeshUpdateEdge(t *testing.T) {
	m := makeMesh(t)
	if err := m.UpdateEdge("a", "b", 2, 50); err != nil {
		t.Fatalf("UpdateEdge: %v", err)
	}
	topo := m.GetTopology()
	if len(topo.Edges) != 1 {
		t.Fatalf("Expected 1 edge, got %d", len(topo.Edges))
	}
	if topo.Edges[0].Hops != 2 {
		t.Fatalf("Expected hops=2, got %d", topo.Edges[0].Hops)
	}
}

func TestMeshUpdateEdgeExceedsTTL(t *testing.T) {
	m := makeMesh(t)
	err := m.UpdateEdge("a", "b", 10, 100) // maxTTL = 3
	if err == nil {
		t.Fatal("Expected error when hops > maxTTL, got nil")
	}
}

func TestMeshPruneStaleNodes(t *testing.T) {
	m := makeMesh(t)
	m.Enable(false)
	stale := mesh.MeshNode{
		PeerID:   "stale",
		LastSeen: time.Now().Add(-2 * time.Minute),
	}
	fresh := mesh.MeshNode{
		PeerID:   "fresh",
		LastSeen: time.Now(),
	}
	_ = m.AddNode(context.Background(), stale)
	_ = m.AddNode(context.Background(), fresh)

	removed := m.PruneStaleNodes(time.Minute)
	if removed != 1 {
		t.Fatalf("Expected 1 stale node removed, got %d", removed)
	}
	topo := m.GetTopology()
	if len(topo.Nodes) != 1 || topo.Nodes[0] != "fresh" {
		t.Fatalf("Expected only 'fresh' node remaining, got %v", topo.Nodes)
	}
}

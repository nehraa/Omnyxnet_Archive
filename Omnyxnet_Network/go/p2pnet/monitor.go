package p2pnet

import (
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/libp2p/go-libp2p/core/peer"
)

// ConnectionMonitor tracks connection quality metrics
type connectionMonitor struct {
	nh     *networkHandle
	config *config.Config

	metrics map[peer.ID]*monitorMetrics
	mu      sync.RWMutex
}

type monitorMetrics struct {
	Throughput float64
	PacketLoss float64
	BytesSent  uint64
	BytesRecv  uint64
	LastUpdate time.Time
}

func newConnectionMonitor(nh *networkHandle, config *config.Config) *connectionMonitor {
	cm := &connectionMonitor{
		nh:      nh,
		config:  config,
		metrics: make(map[peer.ID]*monitorMetrics),
	}

	// Start monitoring loop
	go cm.monitorLoop()

	return cm
}

func (cm *connectionMonitor) monitorLoop() {
	ticker := time.NewTicker(cm.config.MetricsInterval)
	defer ticker.Stop()

	for {
		select {
		case <-cm.nh.ctx.Done():
			return
		case <-ticker.C:
			cm.updateMetrics()
		}
	}
}

func (cm *connectionMonitor) updateMetrics() {
	// Acquire read lock on network handle's peers map first
	cm.nh.mu.RLock()
	peerIDs := make([]peer.ID, 0, len(cm.nh.peers))
	for peerID := range cm.nh.peers {
		peerIDs = append(peerIDs, peerID)
	}
	cm.nh.mu.RUnlock()

	cm.mu.Lock()
	defer cm.mu.Unlock()

	// Update metrics for all connected peers
	for _, peerID := range peerIDs {
		if _, exists := cm.metrics[peerID]; !exists {
			cm.metrics[peerID] = &monitorMetrics{
				LastUpdate: time.Now(),
			}
		}

		// Update metrics
		mm := cm.metrics[peerID]
		now := time.Now()

		// Get bandwidth stats
		stats := cm.nh.bandwidth.GetBandwidthForPeer(peerID)

		// Strings sent/recv total
		currentSent := uint64(stats.TotalOut)
		currentRecv := uint64(stats.TotalIn)

		// Calculate delta
		deltaSent := float64(0)
		deltaRecv := float64(0)

		if mm.BytesSent > 0 {
			if currentSent > mm.BytesSent {
				deltaSent = float64(currentSent - mm.BytesSent)
			}
		}

		if mm.BytesRecv > 0 {
			if currentRecv > mm.BytesRecv {
				deltaRecv = float64(currentRecv - mm.BytesRecv)
			}
		}

		// Calculate time delta in seconds
		timeDelta := now.Sub(mm.LastUpdate).Seconds()
		if timeDelta > 0 {
			// bytes per second
			mm.Throughput = (deltaSent + deltaRecv) / timeDelta
		}

		mm.BytesSent = currentSent
		mm.BytesRecv = currentRecv
		mm.LastUpdate = now

		// Packet loss currently requires lower-level access or ping drops
		// For now keeping it estimated/placeholder until we have a ping-based loss detector
		// But let's check if the receptor has error counts to approximate
		// Accessing receptor via nh.peers[peerID].receptor is possible but requires locking there
		// Keeping as 0 for now as proper packet loss requires specific protocol support
		mm.PacketLoss = 0.0
	}

	// Clean up metrics for disconnected peers
	activePeers := make(map[peer.ID]struct{}, len(peerIDs))
	for _, pid := range peerIDs {
		activePeers[pid] = struct{}{}
	}
	for peerID := range cm.metrics {
		if _, exists := activePeers[peerID]; !exists {
			delete(cm.metrics, peerID)
		}
	}
}

func (cm *connectionMonitor) getMetrics(peerID peer.ID) *monitorMetrics {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	if mm, exists := cm.metrics[peerID]; exists {
		// Return a copy
		return &monitorMetrics{
			Throughput: mm.Throughput,
			PacketLoss: mm.PacketLoss,
			BytesSent:  mm.BytesSent,
			BytesRecv:  mm.BytesRecv,
			LastUpdate: mm.LastUpdate,
		}
	}

	return nil
}

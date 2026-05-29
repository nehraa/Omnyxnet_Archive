package p2pnet

import (
	"context"
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/abhinavnehra/omnyxnet_network/go/logging"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/ping"
)

// Receptor monitors a peer and streams metrics to ML layer
type receptor struct {
	peerID peer.ID
	conn   network.Conn
	nh     *networkHandle
	config *config.Config
	logger *logging.Logger

	metrics Metrics
	mu      sync.RWMutex

	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool
}

// Metrics contains connection quality metrics
type Metrics struct {
	Timestamp   time.Time
	PeerID      peer.ID
	Latency     time.Duration
	Throughput  float64
	PacketLoss  float64
	ErrorCount  int
	BytesSent   uint64
	BytesRecv   uint64
	StreamCount int
	ConnState   ConnectionState
}

type ConnectionState int

const (
	StateConnecting ConnectionState = iota
	StateConnected
	StateDisconnecting
	StateDisconnected
	StateError
)

// GetTimestamp returns the timestamp
func (m Metrics) GetTimestamp() time.Time { return m.Timestamp }

// GetPeerID returns the peer ID
func (m Metrics) GetPeerID() peer.ID { return m.PeerID }

// GetLatency returns the latency
func (m Metrics) GetLatency() time.Duration { return m.Latency }

// GetThroughput returns the throughput
func (m Metrics) GetThroughput() float64 { return m.Throughput }

// GetPacketLoss returns the packet loss
func (m Metrics) GetPacketLoss() float64 { return m.PacketLoss }

// GetErrorCount returns the error count
func (m Metrics) GetErrorCount() int { return m.ErrorCount }

// GetBytesSent returns bytes sent
func (m Metrics) GetBytesSent() uint64 { return m.BytesSent }

// GetBytesRecv returns bytes received
func (m Metrics) GetBytesRecv() uint64 { return m.BytesRecv }

// GetStreamCount returns stream count
func (m Metrics) GetStreamCount() int { return m.StreamCount }

// GetConnState returns connection state
func (m Metrics) GetConnState() int { return int(m.ConnState) }

// Start begins monitoring and streaming metrics
func (r *receptor) Start(ctx context.Context) error {
	r.ctx, r.cancel = context.WithCancel(ctx)
	r.logger = logging.NewLogger(logging.LevelInfo).WithCorrelationID(r.peerID.String())
	r.logger.Debug("Starting receptor")

	// Initial state
	r.mu.Lock()
	r.metrics = Metrics{
		Timestamp: time.Now(),
		PeerID:    r.peerID,
		ConnState: StateConnected,
	}
	r.mu.Unlock()

	// Start metrics collection loop
	ticker := time.NewTicker(r.config.MetricsInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			r.logger.Debug("Receptor stopped")
			return nil

		case <-ticker.C:
			r.collectMetrics()
			r.streamMetrics()
		}
	}
}

// Stop stops the receptor
func (r *receptor) Stop() error {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	r.mu.Unlock()

	if r.cancel != nil {
		r.cancel()
	}

	// Notify ML layer of peer death
	r.notifyPeerDeath("peer_disconnected")

	r.logger.Debug("Receptor stopped")
	return nil
}

// GetMetrics returns current metrics
func (r *receptor) GetMetrics() Metrics {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.metrics
}

// PeerID returns the peer ID
func (r *receptor) PeerID() peer.ID {
	return r.peerID
}

func (r *receptor) collectMetrics() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.metrics.Timestamp = time.Now()

	// Measure latency using ping
	latency, err := r.measureLatency()
	if err != nil {
		r.metrics.ErrorCount++
		r.logger.Debug("Failed to measure latency", "error", err)
	} else {
		r.metrics.Latency = latency
	}

	// Get connection stats from libp2p
	stats := r.conn.Stat()
	r.metrics.StreamCount = stats.NumStreams

	// Get monitor metrics (throughput, packet loss)
	if monitorMetrics := r.nh.monitor.getMetrics(r.peerID); monitorMetrics != nil {
		r.metrics.Throughput = monitorMetrics.Throughput
		r.metrics.PacketLoss = monitorMetrics.PacketLoss
		r.metrics.BytesSent = monitorMetrics.BytesSent
		r.metrics.BytesRecv = monitorMetrics.BytesRecv
	}
}

func (r *receptor) measureLatency() (time.Duration, error) {
	ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
	defer cancel()

	pingService := ping.NewPingService(r.nh.host)
	resultChan := pingService.Ping(ctx, r.peerID)

	select {
	case result := <-resultChan:
		if result.Error != nil {
			return 0, result.Error
		}
		return result.RTT, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (r *receptor) streamMetrics() {
	metrics := r.GetMetrics()

	// Stream metrics to ML layer via metrics streamer
	if r.nh.metricsStreamer != nil {
		ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
		defer cancel()

		if err := r.nh.metricsStreamer.StreamMetrics(ctx, metrics); err != nil {
			r.logger.Debug("Failed to stream metrics to ML layer", "error", err)
		}
	}
}

func (r *receptor) notifyPeerDeath(reason string) {
	r.logger.Info("Notifying peer death", "reason", reason)

	// Send peer death notification to ML layer
	if r.nh.metricsStreamer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		if err := r.nh.metricsStreamer.NotifyPeerDeath(ctx, r.peerID, reason); err != nil {
			r.logger.Warn("Failed to notify ML layer of peer death", "error", err)
		}
	}
}

// receptorManager manages all receptors
type receptorManager struct {
	nh        *networkHandle
	config    *config.Config
	receptors map[peer.ID]*receptor
	mu        sync.RWMutex
}

func newReceptorManager(nh *networkHandle, config *config.Config) *receptorManager {
	return &receptorManager{
		nh:        nh,
		config:    config,
		receptors: make(map[peer.ID]*receptor),
	}
}

func (rm *receptorManager) createReceptor(peerID peer.ID, conn network.Conn) *receptor {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	r := &receptor{
		peerID: peerID,
		conn:   conn,
		nh:     rm.nh,
		config: rm.config,
	}

	rm.receptors[peerID] = r
	return r
}

func (rm *receptorManager) getReceptor(peerID peer.ID) (*receptor, bool) {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	r, exists := rm.receptors[peerID]
	return r, exists
}

func (rm *receptorManager) removeReceptor(peerID peer.ID) {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	if r, exists := rm.receptors[peerID]; exists {
		r.Stop()
		delete(rm.receptors, peerID)
	}
}

func (rm *receptorManager) getAllReceptors() []*receptor {
	rm.mu.RLock()
	defer rm.mu.RUnlock()

	receptors := make([]*receptor, 0, len(rm.receptors))
	for _, r := range rm.receptors {
		receptors = append(receptors, r)
	}
	return receptors
}

func (rm *receptorManager) shutdown() {
	rm.mu.Lock()
	defer rm.mu.Unlock()

	for _, r := range rm.receptors {
		r.Stop()
	}
	rm.receptors = make(map[peer.ID]*receptor)
}

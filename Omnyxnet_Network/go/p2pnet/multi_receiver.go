package p2pnet

import (
	"context"
	"io"
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/abhinavnehra/omnyxnet_network/go/logging"

	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
)

const DataProtocolID = protocol.ID("/omnyxnet/data/1.0.0")

// multiPeerReceiver handles concurrent receives from multiple peers
type multiPeerReceiver struct {
	nh       *networkHandle
	config   *config.Config
	logger   *logging.Logger
	callback ReceiveCallback

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	stats   ReceiverStats
	statsMu sync.RWMutex
}

// ReceiverStats contains receive statistics
type ReceiverStats struct {
	ActivePeers    int
	TotalBytesRecv uint64
	MessagesRecv   uint64
	AverageLatency time.Duration
}

func newMultiPeerReceiver(nh *networkHandle, config *config.Config) *multiPeerReceiver {
	return &multiPeerReceiver{
		nh:     nh,
		config: config,
		logger: logging.NewLogger(logging.LevelInfo),
	}
}

func (mpr *multiPeerReceiver) Start(ctx context.Context, callback ReceiveCallback) error {
	mpr.ctx, mpr.cancel = context.WithCancel(ctx)
	mpr.callback = callback

	mpr.logger.Info("Starting multi-peer receiver")

	// Set stream handler for data protocol
	mpr.nh.host.SetStreamHandler(DataProtocolID, mpr.handleStream)

	return nil
}

func (mpr *multiPeerReceiver) Stop() error {
	mpr.logger.Info("Stopping multi-peer receiver")

	if mpr.cancel != nil {
		mpr.cancel()
	}

	// Remove stream handler
	mpr.nh.host.RemoveStreamHandler(DataProtocolID)

	// Wait for all handlers to finish
	mpr.wg.Wait()

	return nil
}

func (mpr *multiPeerReceiver) GetStats() ReceiverStats {
	mpr.statsMu.RLock()
	defer mpr.statsMu.RUnlock()
	return mpr.stats
}

func (mpr *multiPeerReceiver) handleStream(stream network.Stream) {
	mpr.wg.Add(1)
	defer mpr.wg.Done()

	peerID := stream.Conn().RemotePeer()

	mpr.logger.Debug("Handling stream from peer", "peer", peerID)

	// Update stats
	mpr.statsMu.Lock()
	mpr.stats.ActivePeers++
	mpr.statsMu.Unlock()

	defer func() {
		mpr.statsMu.Lock()
		mpr.stats.ActivePeers--
		mpr.statsMu.Unlock()
		stream.Close()
	}()

	// Read data from stream
	buf := make([]byte, 65536) // 64KB buffer

	for {
		select {
		case <-mpr.ctx.Done():
			return
		default:
			n, err := stream.Read(buf)
			if err != nil {
				if err != io.EOF {
					mpr.logger.Debug("Error reading from stream", "peer", peerID, "error", err)
				}
				return
			}

			if n > 0 {
				// Make a copy of the data
				data := make([]byte, n)
				copy(data, buf[:n])

				// Update stats
				mpr.statsMu.Lock()
				mpr.stats.TotalBytesRecv += uint64(n)
				mpr.stats.MessagesRecv++
				mpr.statsMu.Unlock()

				// Invoke callback
				if mpr.callback != nil {
					mpr.callback(peerID, data)
				}
			}
		}
	}
}

// Helper function to send data to a peer (used by NetworkHandle)
func (mpr *multiPeerReceiver) sendToPeer(ctx context.Context, peerID peer.ID, data []byte) error {
	stream, err := mpr.nh.host.NewStream(ctx, peerID, DataProtocolID)
	if err != nil {
		return err
	}
	// Service tagging is best-effort; data send should proceed even if tagging fails.
	if err := stream.Scope().SetService("bulk-data"); err != nil {
		mpr.logger.Debug("Failed to tag stream service", "peer", peerID, "error", err)
	}
	defer stream.Close()

	_, err = stream.Write(data)
	return err
}

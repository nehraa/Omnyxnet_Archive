package p2pnet

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/abhinavnehra/omnyxnet_network/go/capnproto"
	"github.com/abhinavnehra/omnyxnet_network/go/config"
	"github.com/abhinavnehra/omnyxnet_network/go/logging"
	"github.com/abhinavnehra/omnyxnet_network/go/sharedmem"

	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/metrics"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	"github.com/libp2p/go-libp2p/p2p/net/connmgr"
	noise "github.com/libp2p/go-libp2p/p2p/security/noise"
	libp2ptls "github.com/libp2p/go-libp2p/p2p/security/tls"
	webtransport "github.com/libp2p/go-libp2p/p2p/transport/webtransport"
	multiaddr "github.com/multiformats/go-multiaddr"
	"go.opentelemetry.io/otel/attribute"
)

// NetworkHandle is the main interface to the P2P network layer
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
	// addr is the offset in shared memory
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

	// Shutdown gracefully
	Shutdown(ctx context.Context) error

	// Get the libp2p host
	Host() host.Host

	// ControlHandler interface methods (for ML layer control)
	OnConnectPeer(multiaddr string) error
	OnDisconnectPeer(peerID string) error
	OnInitiateDiscovery(count int) error
	OnSetTargetPeerCount(count int) error
}

// PeerInfo contains information about a peer
type PeerInfo struct {
	ID          peer.ID
	Addrs       []string
	Connected   bool
	Latency     time.Duration
	Throughput  float64 // bytes per second
	PacketLoss  float64 // percentage
	ErrorCount  int
	ConnectedAt time.Time
}

// SendCallback is invoked when send completes
type SendCallback func(peerID peer.ID, err error)

// ReceiveCallback is invoked when data arrives from any peer
type ReceiveCallback func(peerID peer.ID, data []byte)

// networkHandle implements NetworkHandle
type networkHandle struct {
	host            host.Host
	dht             *dht.IpfsDHT
	config          *config.Config
	receptorMgr     *receptorManager
	monitor         *connectionMonitor
	multiRecv       *multiPeerReceiver
	metricsStreamer *capnproto.MetricsStreamer
	controlReceiver *capnproto.ControlReceiver
	logger          *logging.Logger
	bandwidth       *metrics.BandwidthCounter
	sharedMem       *sharedmem.Manager
	mdnsService     mdns.Service

	mu     sync.RWMutex
	peers  map[peer.ID]*peerState
	ctx    context.Context
	cancel context.CancelFunc
}

type peerState struct {
	info     PeerInfo
	conn     network.Conn
	receptor *receptor
	lastSeen time.Time
}

// Initialize creates a new network handle
func Initialize(cfg *config.Config) (NetworkHandle, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	logger := logging.NewLogger(logging.LevelInfo)
	logger.Info("Initializing P2P network layer")

	// Create connection manager
	connMgr, err := connmgr.NewConnManager(
		cfg.TargetPeerCount*2/3, // Low water mark
		cfg.TargetPeerCount*4/3, // High water mark
		connmgr.WithGracePeriod(time.Minute),
	)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create connection manager: %w", err)
	}

	// Parse listen addresses
	listenAddrs := make([]multiaddr.Multiaddr, 0, len(cfg.ListenAddrs))
	for _, addr := range cfg.ListenAddrs {
		ma, err := multiaddr.NewMultiaddr(addr)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("invalid listen address %s: %w", addr, err)
		}
		if !cfg.EnableLegacyTCPFallback && !isQUICMultiaddr(ma) {
			cancel()
			return nil, fmt.Errorf("non-QUIC listen address %q rejected: enable legacy TCP fallback to allow it", addr)
		}
		listenAddrs = append(listenAddrs, ma)
	}

	// Add WebTransport listen address if enabled (reuses each QUIC-v1 port).
	if cfg.EnableWebTransport {
		wtAddrs := deriveWebTransportAddrs(listenAddrs)
		listenAddrs = append(listenAddrs, wtAddrs...)
		logger.Info("WebTransport listen addresses added", "addrs", wtAddrs)
	}

	// Create bandwidth counter
	bwc := metrics.NewBandwidthCounter()
	isMetered := IsMeteredConnection()

	resourceManager, err := newResourceManager(isMetered)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create resource manager: %w", err)
	}
	keepResourceManager := false
	defer func() {
		if !keepResourceManager {
			resourceManager.Close()
		}
	}()

	// Create libp2p host
	libp2pOpts := []libp2p.Option{
		libp2p.ListenAddrs(listenAddrs...),
		libp2p.ConnectionManager(connMgr),
		libp2p.EnableNATService(),
		libp2p.NATPortMap(),
		libp2p.EnableHolePunching(),
		libp2p.Security(noise.ID, noise.New),
		libp2p.Security(libp2ptls.ID, libp2ptls.New),
		libp2p.Ping(true),
		libp2p.BandwidthReporter(bwc),
		libp2p.ResourceManager(resourceManager),
	}
	if cfg.EnableConnectionGating {
		gater := newConnectionGater(cfg)
		libp2pOpts = append(libp2pOpts, libp2p.ConnectionGater(gater))
		logger.Info("Connection gating enabled", "maxConnsPerIP", cfg.MaxConnsPerIP)
	}
	if cfg.EnableWebTransport {
		libp2pOpts = append(libp2pOpts, libp2p.Transport(webtransport.New))
		logger.Info("WebTransport transport enabled")
	}
	if cfg.EnableRelay {
		relayOpts := GetRelayConfig(isMetered)
		libp2pOpts = append(libp2pOpts, libp2p.EnableRelay(), libp2p.EnableRelayService(relayOpts...))
		staticRelays := getStaticRelayPeers(cfg.BootstrapPeers, logger)
		if len(staticRelays) > 0 {
			libp2pOpts = append(libp2pOpts, libp2p.EnableAutoRelayWithStaticRelays(staticRelays))
		} else {
			libp2pOpts = append(libp2pOpts, libp2p.EnableAutoRelay())
		}
	}

	h, err := libp2p.New(libp2pOpts...)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to create libp2p host: %w", err)
	}

	logger.Info("Created libp2p host", "id", h.ID(), "addrs", h.Addrs())

	// Create DHT for peer discovery
	kadDHT, err := dht.New(ctx, h, dht.Mode(dht.ModeServer))
	if err != nil {
		cancel()
		h.Close()
		return nil, fmt.Errorf("failed to create DHT: %w", err)
	}

	// Bootstrap DHT
	if err := kadDHT.Bootstrap(ctx); err != nil {
		cancel()
		h.Close()
		return nil, fmt.Errorf("failed to bootstrap DHT: %w", err)
	}

	// Connect to bootstrap peers
	for _, addrStr := range cfg.BootstrapPeers {
		addr, err := multiaddr.NewMultiaddr(addrStr)
		if err != nil {
			logger.Warn("Invalid bootstrap address", "addr", addrStr, "error", err)
			continue
		}
		if !cfg.EnableLegacyTCPFallback && !isQUICMultiaddr(addr) {
			logger.Warn("Skipping non-QUIC bootstrap address while legacy TCP fallback is disabled", "addr", addrStr)
			continue
		}

		peerInfo, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			logger.Warn("Failed to parse bootstrap peer", "addr", addrStr, "error", err)
			continue
		}

		if err := h.Connect(ctx, *peerInfo); err != nil {
			logger.Warn("Failed to connect to bootstrap peer", "peer", peerInfo.ID, "error", err)
		} else {
			logger.Info("Connected to bootstrap peer", "peer", peerInfo.ID)
		}
	}

	// Initialize shared memory if configured
	var sm *sharedmem.Manager
	if cfg.SharedMemoryPath != "" {
		// Use default size of 100MB
		sm, err = sharedmem.NewManager(cfg.SharedMemoryPath, 100*1024*1024)
		if err != nil {
			logger.Warn("Failed to initialize shared memory", "error", err)
		} else {
			logger.Info("Initialized shared memory", "path", cfg.SharedMemoryPath)
		}
	}

	nh := &networkHandle{
		host:      h,
		dht:       kadDHT,
		config:    cfg,
		logger:    logger,
		peers:     make(map[peer.ID]*peerState),
		ctx:       ctx,
		cancel:    cancel,
		bandwidth: bwc,
		sharedMem: sm,
	}
	keepResourceManager = true

	// Create receptor manager
	nh.receptorMgr = newReceptorManager(nh, cfg)

	// Create connection monitor
	nh.monitor = newConnectionMonitor(nh, cfg)

	// Create multi-peer receiver
	nh.multiRecv = newMultiPeerReceiver(nh, cfg)

	// Create metrics streamer for ML layer communication
	if cfg.MLLayerAddr != "" {
		metricsStreamer, err := capnproto.NewMetricsStreamer(cfg.MLLayerAddr)
		if err != nil {
			logger.Warn("Failed to create metrics streamer", "error", err)
		} else {
			nh.metricsStreamer = metricsStreamer
			// Try to connect to ML layer (non-blocking)
			go func() {
				if err := metricsStreamer.Connect(); err != nil {
					logger.Warn("Failed to connect to ML layer", "error", err)
				}
			}()
		}
	}

	// Create control receiver
	if cfg.GoLayerAddr != "" {
		controlReceiver, err := capnproto.NewControlReceiver(cfg.GoLayerAddr, nh, cfg.ControlAuthToken)
		if err != nil {
			logger.Warn("Failed to create control receiver", "error", err)
		} else {
			nh.controlReceiver = controlReceiver
			// Start listening
			go func() {
				if err := controlReceiver.Start(nh.ctx); err != nil {
					logger.Warn("Control receiver error", "error", err)
				}
			}()
		}
	}

	// Set up connection notifications
	h.Network().Notify(&network.NotifyBundle{
		ConnectedF: func(n network.Network, conn network.Conn) {
			nh.handlePeerConnected(conn)
		},
		DisconnectedF: func(n network.Network, conn network.Conn) {
			nh.handlePeerDisconnected(conn)
		},
	})

	// Start mDNS discovery if enabled
	if cfg.EnableMDNS {
		if err := nh.startMDNS(); err != nil {
			logger.Warn("Failed to start mDNS", "error", err)
		}
	}

	return nh, nil
}

func (nh *networkHandle) Connect(ctx context.Context, addr string) error {
	ctx, span := startSpan(ctx, "p2pnet.Connect", attribute.String("addr", addr))
	defer span.End()

	ma, err := multiaddr.NewMultiaddr(addr)
	if err != nil {
		err = fmt.Errorf("invalid multiaddr: %w", err)
		recordSpanError(span, err)
		return err
	}
	if !nh.config.EnableLegacyTCPFallback && !isQUICMultiaddr(ma) {
		err = fmt.Errorf("non-QUIC peer address rejected while legacy TCP fallback is disabled: %s", addr)
		recordSpanError(span, err)
		return err
	}

	peerInfo, err := peer.AddrInfoFromP2pAddr(ma)
	if err != nil {
		err = fmt.Errorf("failed to parse peer info: %w", err)
		recordSpanError(span, err)
		return err
	}

	// Set connection timeout
	connCtx, cancel := context.WithTimeout(ctx, nh.config.ConnectionTimeout)
	defer cancel()

	if err := nh.connectAddrInfo(connCtx, *peerInfo); err != nil {
		err = fmt.Errorf("failed to connect to peer %s: %w", peerInfo.ID, err)
		recordSpanError(span, err)
		return err
	}

	nh.logger.Info("Connected to peer", "peer", peerInfo.ID, "addr", addr)
	return nil
}

func (nh *networkHandle) Disconnect(ctx context.Context, peerID peer.ID) error {
	if err := nh.host.Network().ClosePeer(peerID); err != nil {
		return fmt.Errorf("failed to disconnect from peer %s: %w", peerID, err)
	}

	nh.logger.Info("Disconnected from peer", "peer", peerID)
	return nil
}

func (nh *networkHandle) GetPeers() []PeerInfo {
	nh.mu.RLock()
	defer nh.mu.RUnlock()

	peers := make([]PeerInfo, 0, len(nh.peers))
	for _, state := range nh.peers {
		peers = append(peers, state.info)
	}
	return peers
}

func (nh *networkHandle) GetPeerInfo(peerID peer.ID) (PeerInfo, error) {
	nh.mu.RLock()
	defer nh.mu.RUnlock()

	state, exists := nh.peers[peerID]
	if !exists {
		return PeerInfo{}, fmt.Errorf("peer not found: %s", peerID)
	}

	return state.info, nil
}

func (nh *networkHandle) SendByAddress(ctx context.Context, peerID peer.ID, addr uintptr, size int, callback SendCallback) error {
	// If using shared memory, read data from offset
	if nh.sharedMem == nil {
		return fmt.Errorf("shared memory not initialized")
	}

	// Read data from shared memory (offset = addr)
	// uintptr here is interpreted as offset in shared memory
	offset := int64(addr)
	data, err := nh.sharedMem.Read(offset, size)
	if err != nil {
		return fmt.Errorf("failed to read from shared memory: %w", err)
	}

	// Reuse direct-byte send path after extracting payload from shared memory.
	return nh.SendBytes(ctx, peerID, data, callback)
}

func (nh *networkHandle) SendToMultiple(ctx context.Context, peerIDs []peer.ID, addr uintptr, size int, callback SendCallback) error {
	// If using shared memory, read data from offset
	if nh.sharedMem == nil {
		return fmt.Errorf("shared memory not initialized")
	}

	// Read data from shared memory (offset = addr)
	// uintptr here is interpreted as offset in shared memory
	offset := int64(addr)
	data, err := nh.sharedMem.Read(offset, size)
	if err != nil {
		return fmt.Errorf("failed to read from shared memory: %w", err)
	}

	return nh.SendBytesToMultiple(ctx, peerIDs, data, callback)
}

func (nh *networkHandle) SendBytes(ctx context.Context, peerID peer.ID, data []byte, callback SendCallback) error {
	ctx, span := startSpan(ctx, "p2pnet.SendBytes",
		attribute.String("peer_id", peerID.String()),
		attribute.Int("data_len", len(data)),
	)
	defer span.End()

	stream, err := nh.host.NewStream(ctx, peerID, DataProtocolID)
	if err != nil {
		err = fmt.Errorf("failed to open stream: %w", err)
		recordSpanError(span, err)
		return err
	}
	// Service tagging is best-effort; data delivery should continue even if tagging fails.
	if err := stream.Scope().SetService("bulk-data"); err != nil {
		nh.logger.Debug("Failed to tag stream service", "peer", peerID, "error", err)
	}

	go func() {
		defer stream.Close()
		_, err := stream.Write(data)
		if callback != nil {
			callback(peerID, err)
		}
	}()

	return nil
}

func (nh *networkHandle) SendBytesToMultiple(ctx context.Context, peerIDs []peer.ID, data []byte, callback SendCallback) error {
	var wg sync.WaitGroup
	for _, pid := range peerIDs {
		wg.Add(1)
		go func(peerID peer.ID) {
			defer wg.Done()
			stream, err := nh.host.NewStream(ctx, peerID, DataProtocolID)
			if err != nil {
				if callback != nil {
					callback(peerID, err)
				}
				return
			}
			// Service tagging is best-effort; data delivery should continue even if tagging fails.
			if err := stream.Scope().SetService("bulk-data"); err != nil {
				nh.logger.Debug("Failed to tag stream service", "peer", peerID, "error", err)
			}
			defer stream.Close()

			_, err = stream.Write(data)
			if callback != nil {
				callback(peerID, err)
			}
		}(pid)
	}

	go func() {
		wg.Wait()
	}()

	return nil
}

func (nh *networkHandle) StartMultiPeerReceiver(callback ReceiveCallback) error {
	return nh.multiRecv.Start(nh.ctx, callback)
}

// ControlHandler implementation

func (nh *networkHandle) OnConnectPeer(addr string) error {
	return nh.Connect(nh.ctx, addr)
}

func (nh *networkHandle) OnDisconnectPeer(peerIDStr string) error {
	id, err := peer.Decode(peerIDStr)
	if err != nil {
		return fmt.Errorf("invalid peer ID: %w", err)
	}
	return nh.Disconnect(nh.ctx, id)
}

func (nh *networkHandle) OnInitiateDiscovery(count int) error {
	nh.logger.Info("Received discovery request from ML layer", "count", count)
	// Trigger discovery immediately
	// For now, we just log it as standard discovery loop handles it
	// But we could force a refresh
	return nh.StartDiscovery(nh.ctx)
}

func (nh *networkHandle) OnSetTargetPeerCount(count int) error {
	nh.logger.Info("Updating target peer count", "count", count)
	nh.config.TargetPeerCount = count
	return nil
}

func (nh *networkHandle) StartDiscovery(ctx context.Context) error {
	// Discover peers using DHT
	peers, err := nh.dht.GetClosestPeers(ctx, string(nh.host.ID()))
	if err != nil {
		return err
	}

	count := 0
	for _, p := range peers {
		if p == nh.host.ID() {
			continue
		}

		if nh.host.Network().Connectedness(p) == network.Connected {
			continue
		}

		peerInfo := peer.AddrInfo{ID: p}
		if err := nh.connectAddrInfo(ctx, peerInfo); err != nil {
			nh.logger.Debug("Failed to connect to discovered peer", "peer", p, "error", err)
		} else {
			nh.logger.Info("Connected to discovered peer", "peer", p)
			count++
		}
	}

	return nil
}

func (nh *networkHandle) Shutdown(ctx context.Context) error {
	nh.cancel()

	// Stop all receptors first
	nh.receptorMgr.shutdown()

	if nh.metricsStreamer != nil {
		nh.metricsStreamer.Close()
	}

	if nh.controlReceiver != nil {
		nh.controlReceiver.Stop()
	}

	if nh.mdnsService != nil {
		nh.mdnsService.Close()
	}

	if nh.sharedMem != nil {
		nh.sharedMem.Close()
	}

	if err := nh.host.Close(); err != nil {
		return fmt.Errorf("failed to close host: %w", err)
	}

	return nil
}

func (nh *networkHandle) Host() host.Host {
	return nh.host
}

func (nh *networkHandle) handlePeerConnected(conn network.Conn) {
	peerID := conn.RemotePeer()
	nh.logger.Info("Peer connected", "peer", peerID)

	// Log the peer's decentralized identifier (DID) for identity audit.
	// ExtractPublicKey is available for Ed25519 and Secp256k1 peer IDs.
	if pubKey, err := peerID.ExtractPublicKey(); err == nil {
		if did, err := PubKeyDID(pubKey); err == nil {
			nh.logger.Info("Peer DID", "peer", peerID, "did", did)
		}
	}

	nh.mu.Lock()
	defer nh.mu.Unlock()

	// Get peer addresses
	addrs := nh.host.Peerstore().Addrs(peerID)
	addrStrs := make([]string, len(addrs))
	for i, addr := range addrs {
		addrStrs[i] = addr.String()
	}

	// Create peer state
	state := &peerState{
		info: PeerInfo{
			ID:          peerID,
			Addrs:       addrStrs,
			Connected:   true,
			ConnectedAt: time.Now(),
		},
		conn:     conn,
		lastSeen: time.Now(),
	}

	nh.peers[peerID] = state

	// Create receptor for this peer
	receptor := nh.receptorMgr.createReceptor(peerID, conn)
	state.receptor = receptor

	// Start receptor
	go receptor.Start(nh.ctx)
}

func (nh *networkHandle) handlePeerDisconnected(conn network.Conn) {
	peerID := conn.RemotePeer()
	nh.logger.Info("Peer disconnected", "peer", peerID)

	nh.mu.Lock()
	defer nh.mu.Unlock()

	if state, exists := nh.peers[peerID]; exists {
		// Stop receptor
		if state.receptor != nil {
			state.receptor.Stop()
		}

		// Remove from peers
		delete(nh.peers, peerID)
	}

	// Remove receptor
	nh.receptorMgr.removeReceptor(peerID)
}

func (nh *networkHandle) startMDNS() error {
	nh.logger.Info("Starting mDNS discovery")

	discoveryService := mdns.NewMdnsService(nh.host, "omnyxnet", &mdnsNotifee{nh: nh})
	if err := discoveryService.Start(); err != nil {
		return err
	}
	nh.mdnsService = discoveryService
	return nil
}

type mdnsNotifee struct {
	nh *networkHandle
}

func (n *mdnsNotifee) HandlePeerFound(peerInfo peer.AddrInfo) {
	n.nh.logger.Info("mDNS discovered peer", "peer", peerInfo.ID)

	if err := n.nh.connectAddrInfo(n.nh.ctx, peerInfo); err != nil {
		n.nh.logger.Debug("Failed to connect to mDNS peer", "peer", peerInfo.ID, "error", err)
	}
}

func getStaticRelayPeers(bootstrapPeers []string, logger *logging.Logger) []peer.AddrInfo {
	staticRelays := make([]peer.AddrInfo, 0, len(bootstrapPeers))
	for _, addrStr := range bootstrapPeers {
		addr, err := multiaddr.NewMultiaddr(addrStr)
		if err != nil {
			logger.Debug("Skipping invalid static relay address", "addr", addrStr, "error", err)
			continue
		}

		peerInfo, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			logger.Debug("Skipping non-peer static relay address", "addr", addrStr, "error", err)
			continue
		}

		staticRelays = append(staticRelays, *peerInfo)
	}

	return staticRelays
}

func (nh *networkHandle) connectAddrInfo(ctx context.Context, info peer.AddrInfo) error {
	if nh.config.EnableLegacyTCPFallback {
		return nh.host.Connect(ctx, info)
	}

	addrs := info.Addrs
	if len(addrs) == 0 {
		addrs = nh.host.Peerstore().Addrs(info.ID)
	}

	quicAddrs := filterQUICAddrs(addrs)
	if len(quicAddrs) == 0 {
		return fmt.Errorf("no QUIC addresses available for peer %s", info.ID)
	}

	info.Addrs = quicAddrs
	return nh.host.Connect(ctx, info)
}

func isQUICMultiaddr(ma multiaddr.Multiaddr) bool {
	for _, proto := range ma.Protocols() {
		if proto.Name == "quic" || proto.Name == "quic-v1" {
			return true
		}
	}
	return false
}

func filterQUICAddrs(addrs []multiaddr.Multiaddr) []multiaddr.Multiaddr {
	filtered := make([]multiaddr.Multiaddr, 0, len(addrs))
	for _, addr := range addrs {
		if isQUICMultiaddr(addr) {
			filtered = append(filtered, addr)
		}
	}
	return filtered
}

// deriveWebTransportAddrs builds a WebTransport multiaddr for every quic-v1
// listen address by appending the /webtransport component.
func deriveWebTransportAddrs(listenAddrs []multiaddr.Multiaddr) []multiaddr.Multiaddr {
	wtSuffix, err := multiaddr.NewMultiaddr("/webtransport")
	if err != nil {
		// webtransport protocol not compiled in; skip silently.
		return nil
	}
	var result []multiaddr.Multiaddr
	for _, addr := range listenAddrs {
		if isQUICv1Multiaddr(addr) {
			result = append(result, addr.Encapsulate(wtSuffix))
		}
	}
	return result
}

func isQUICv1Multiaddr(ma multiaddr.Multiaddr) bool {
	for _, proto := range ma.Protocols() {
		if proto.Name == "quic-v1" {
			return true
		}
	}
	return false
}

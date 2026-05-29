# Design Document: P2P Network Layer with ML-Based Node Intelligence

## Overview

The P2P Network Layer is a high-performance, standalone networking library that combines Go-based libp2p networking with Python-based machine learning for intelligent peer management. The system uses Receptor objects to stream real-time metrics from peers to an ML layer that predicts node health and resource availability. This enables proactive peer management, automatic discovery, and intelligent routing decisions.

The library is designed for maximum efficiency with zero-copy data transfer, asynchronous I/O, and shared memory buffers for bulk data. It serves as a foundational networking component that other distributed systems can build upon.

## Architecture

### High-Level System Architecture

```mermaid
graph TB
    subgraph "Client Application"
        APP[Application Code]
    end
    
    subgraph "Go Layer - P2P Substrate"
        LIBP2P[libp2p Host]
        CONN[Connection Manager]
        DISC[Discovery Service]
        REC1[Receptor 1]
        REC2[Receptor 2]
        RECN[Receptor N]
        MPR[Multi-Peer Receiver]
        SHM[Shared Memory Manager]
        
        LIBP2P --> CONN
        LIBP2P --> DISC
        CONN --> REC1
        CONN --> REC2
        CONN --> RECN
        LIBP2P --> MPR
    end
    
    subgraph "Python Layer - ML Intelligence"
        CAPNP[Cap'n Proto Interface]
        POOL[Peer Pool Manager]
        BITNET[BitNet Predictor]
        TRAINER[Model Trainer]
        
        CAPNP --> POOL
        POOL --> BITNET
        BITNET --> TRAINER
    end
    
    subgraph "Peer Network"
        PEER1[Peer 1]
        PEER2[Peer 2]
        PEERN[Peer N]
    end
    
    APP -->|API Calls| LIBP2P
    APP -->|Memory Address| SHM
    
    REC1 -.->|Metrics Stream| CAPNP
    REC2 -.->|Metrics Stream| CAPNP
    RECN -.->|Metrics Stream| CAPNP
    
    POOL -->|Connect/Disconnect| CONN
    POOL -->|Initiate Discovery| DISC
    
    LIBP2P <-->|P2P Protocol| PEER1
    LIBP2P <-->|P2P Protocol| PEER2
    LIBP2P <-->|P2P Protocol| PEERN
    
    MPR -->|Data Callbacks| APP
    
    style BITNET fill:#f9f,stroke:#333,stroke-width:3px
    style REC1 fill:#ff9,stroke:#333,stroke-width:2px
    style REC2 fill:#ff9,stroke:#333,stroke-width:2px
    style RECN fill:#ff9,stroke:#333,stroke-width:2px
```

### Receptor Lifecycle and Metrics Flow

```mermaid
sequenceDiagram
    participant DISC as Discovery Service
    participant CONN as Connection Manager
    participant REC as Receptor
    participant PEER as Remote Peer
    participant ML as ML Layer
    
    DISC->>CONN: New Peer Discovered
    CONN->>PEER: Establish Connection
    PEER-->>CONN: Connection Established
    CONN->>REC: Create Receptor
    REC->>PEER: Start Monitoring
    
    loop Every Second
        REC->>PEER: Measure Latency
        PEER-->>REC: Pong
        REC->>REC: Calculate Metrics
        REC->>ML: Stream Metrics (Cap'n Proto)
    end
    
    ML->>ML: Predict Node Health
    
    alt Node Health < 50%
        ML->>DISC: Initiate Discovery
        ML->>CONN: Prepare for Replacement
    end
    
    alt Peer Disconnects
        PEER-->>REC: Connection Lost
        REC->>ML: Notify Peer Death
        REC->>REC: Terminate
        ML->>DISC: Find Replacement
    end
```


### ML-Driven Peer Pool Management

```mermaid
stateDiagram-v2
    [*] --> Initializing
    Initializing --> Discovering: Start Discovery
    Discovering --> Connecting: Peers Found
    Connecting --> Monitoring: Target Reached
    
    Monitoring --> Predicting: Collect Metrics
    Predicting --> Monitoring: Health Good
    Predicting --> Discovering: Health Degrading
    
    Monitoring --> Replacing: Peer Died
    Replacing --> Discovering: Need Replacement
    Discovering --> Connecting: New Peer Found
    
    Monitoring --> [*]: Shutdown
```

## Components and Interfaces

### 1. P2P Substrate (Go + libp2p)

**Responsibilities:**
- Initialize and manage libp2p host
- Handle peer connections and disconnections
- Provide peer discovery (DHT, mDNS)
- Create and manage Receptor objects
- Implement multi-peer simultaneous receiving
- Manage shared memory buffers

**Key Interfaces:**

```go
package p2pnet

import (
    "context"
    "time"
    
    "github.com/libp2p/go-libp2p/core/host"
    "github.com/libp2p/go-libp2p/core/peer"
    "github.com/libp2p/go-libp2p/core/network"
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
    SendByAddress(ctx context.Context, peerID peer.ID, addr uintptr, size int, callback SendCallback) error
    
    // Send data to multiple peers from same address
    SendToMultiple(ctx context.Context, peerIDs []peer.ID, addr uintptr, size int, callback SendCallback) error
    
    // Start receiving from multiple peers
    StartMultiPeerReceiver(callback ReceiveCallback) error
    
    // Initiate peer discovery
    StartDiscovery(ctx context.Context) error
    
    // Shutdown gracefully
    Shutdown(ctx context.Context) error
}

// PeerInfo contains information about a peer
type PeerInfo struct {
    ID           peer.ID
    Addrs        []string
    Connected    bool
    Latency      time.Duration
    Throughput   float64  // bytes per second
    PacketLoss   float64  // percentage
    ErrorCount   int
    ConnectedAt  time.Time
}

// SendCallback is invoked when send completes
type SendCallback func(peerID peer.ID, err error)

// ReceiveCallback is invoked when data arrives from any peer
type ReceiveCallback func(peerID peer.ID, data []byte)

// Initialize creates a new network handle
func Initialize(config Config) (NetworkHandle, error) {
    // Implementation
}

// Config holds network configuration
type Config struct {
    ListenAddrs      []string
    BootstrapPeers   []string
    TargetPeerCount  int
    EnableMDNS       bool
    EnableRelay      bool
    MetricsInterval  time.Duration
    SharedMemoryPath string
}
```

**Receptor Interface:**

```go
// Receptor monitors a peer and streams metrics to ML layer
type Receptor interface {
    // Start monitoring and streaming metrics
    Start(ctx context.Context) error
    
    // Stop monitoring
    Stop() error
    
    // Get current metrics
    GetMetrics() Metrics
    
    // Get peer ID
    PeerID() peer.ID
}

// Metrics contains connection quality metrics
type Metrics struct {
    Timestamp    time.Time
    PeerID       peer.ID
    Latency      time.Duration
    Throughput   float64
    PacketLoss   float64
    ErrorCount   int
    BytesSent    uint64
    BytesRecv    uint64
    StreamCount  int
    ConnState    ConnectionState
}

type ConnectionState int

const (
    StateConnecting ConnectionState = iota
    StateConnected
    StateDisconnecting
    StateDisconnected
    StateError
)

// ReceptorManager creates and manages receptors
type ReceptorManager interface {
    // Create receptor for a peer
    CreateReceptor(peerID peer.ID, conn network.Conn) (Receptor, error)
    
    // Get all active receptors
    GetReceptors() []Receptor
    
    // Remove receptor
    RemoveReceptor(peerID peer.ID) error
}
```

**Multi-Peer Receiver:**

```go
// MultiPeerReceiver handles concurrent receives from multiple peers
type MultiPeerReceiver interface {
    // Start receiving from all connected peers
    Start(ctx context.Context, callback ReceiveCallback) error
    
    // Stop receiving
    Stop() error
    
    // Get receive statistics
    GetStats() ReceiverStats
}

type ReceiverStats struct {
    ActivePeers     int
    TotalBytesRecv  uint64
    MessagesRecv    uint64
    AverageLatency  time.Duration
}
```

**Shared Memory Manager:**

```go
// SharedMemoryManager handles shared memory buffers for Go-Python communication
type SharedMemoryManager interface {
    // Allocate shared memory region
    Allocate(size int) (*SharedBuffer, error)
    
    // Free shared memory region
    Free(buffer *SharedBuffer) error
    
    // Write data to shared memory
    Write(buffer *SharedBuffer, data []byte) error
    
    // Read data from shared memory
    Read(buffer *SharedBuffer) ([]byte, error)
}

type SharedBuffer struct {
    ID      string
    Address uintptr
    Size    int
    Path    string  // Memory-mapped file path
}
```

### 2. ML Layer (Python + BitNet)

**Responsibilities:**
- Receive and process metrics from all Receptors
- Predict node health and resource availability
- Maintain target peer pool size
- Initiate discovery when peers fail or health degrades
- Train and update BitNet model
- Provide peer recommendations to clients

**Key Interfaces:**

```python
from dataclasses import dataclass
from typing import List, Dict, Optional, Callable
from enum import Enum
import asyncio

class ConnectionState(Enum):
    CONNECTING = 0
    CONNECTED = 1
    DISCONNECTING = 2
    DISCONNECTED = 3
    ERROR = 4

@dataclass
class Metrics:
    """Metrics received from a Receptor"""
    timestamp: float
    peer_id: str
    latency_ms: float
    throughput_bps: float
    packet_loss_pct: float
    error_count: int
    bytes_sent: int
    bytes_recv: int
    stream_count: int
    conn_state: ConnectionState

@dataclass
class NodeHealthPrediction:
    """Predicted health of a node"""
    peer_id: str
    availability_probability: float  # 0.0 to 1.0
    predicted_uptime_minutes: float
    confidence: float
    timestamp: float

@dataclass
class ResourceAvailability:
    """Predicted resource availability"""
    peer_id: str
    cpu_available_pct: float
    memory_available_mb: float
    bandwidth_available_mbps: float
    confidence: float

class MLLayer:
    """Main ML layer interface"""
    
    def __init__(self, config: MLConfig):
        """Initialize ML layer with configuration"""
        pass
    
    async def start(self):
        """Start ML layer and begin processing metrics"""
        pass
    
    async def stop(self):
        """Stop ML layer gracefully"""
        pass
    
    async def process_metrics(self, metrics: Metrics):
        """Process incoming metrics from a Receptor"""
        pass
    
    async def on_peer_death(self, peer_id: str):
        """Handle notification of peer death"""
        pass
    
    def get_peer_health(self, peer_id: str) -> Optional[NodeHealthPrediction]:
        """Get health prediction for a specific peer"""
        pass
    
    def get_all_health_predictions(self) -> List[NodeHealthPrediction]:
        """Get health predictions for all peers"""
        pass
    
    def get_peers_with_resources(self, 
                                  min_cpu: float = 0.0,
                                  min_memory: float = 0.0,
                                  min_bandwidth: float = 0.0) -> List[ResourceAvailability]:
        """Get peers with available resources above thresholds"""
        pass
    
    def set_target_peer_count(self, count: int):
        """Set target number of peers to maintain"""
        pass
    
    def get_current_peer_count(self) -> int:
        """Get current number of active peers"""
        pass

@dataclass
class MLConfig:
    """Configuration for ML layer"""
    target_peer_count: int = 20
    model_path: str = "models/bitnet_node_health.bin"
    prediction_interval_sec: float = 60.0
    health_threshold: float = 0.5
    max_buffer_size: int = 1000
    training_enabled: bool = True
    training_interval_hours: float = 24.0
```

**Peer Pool Manager:**

```python
class PeerPoolManager:
    """Manages the pool of active peers"""
    
    def __init__(self, ml_layer: MLLayer, go_interface: GoInterface):
        self.ml_layer = ml_layer
        self.go_interface = go_interface
        self.target_count = 20
        self.active_peers: Dict[str, Metrics] = {}
    
    async def maintain_pool(self):
        """Continuously maintain target peer count"""
        while True:
            current_count = len(self.active_peers)
            
            if current_count < self.target_count:
                # Need more peers
                needed = self.target_count - current_count
                await self.go_interface.initiate_discovery(needed)
            
            # Check health of existing peers
            predictions = self.ml_layer.get_all_health_predictions()
            for pred in predictions:
                if pred.availability_probability < 0.5:
                    # Peer likely to fail, find replacement
                    await self.go_interface.initiate_discovery(1)
            
            await asyncio.sleep(10)  # Check every 10 seconds
    
    def add_peer(self, peer_id: str):
        """Add peer to pool"""
        self.active_peers[peer_id] = None
    
    def remove_peer(self, peer_id: str):
        """Remove peer from pool"""
        if peer_id in self.active_peers:
            del self.active_peers[peer_id]
    
    def update_metrics(self, metrics: Metrics):
        """Update metrics for a peer"""
        self.active_peers[metrics.peer_id] = metrics
```

**BitNet Predictor:**

```python
class BitNetPredictor:
    """BitNet-based node health predictor"""
    
    def __init__(self, model_path: str):
        self.model = self._load_model(model_path)
        self.feature_extractor = FeatureExtractor()
    
    def predict_health(self, metrics_history: List[Metrics]) -> NodeHealthPrediction:
        """
        Predict node health based on metrics history
        
        Args:
            metrics_history: Recent metrics for the node (last 5 minutes)
            
        Returns:
            NodeHealthPrediction with availability probability
        """
        features = self.feature_extractor.extract(metrics_history)
        prediction = self.model.predict(features)
        
        return NodeHealthPrediction(
            peer_id=metrics_history[-1].peer_id,
            availability_probability=prediction['availability'],
            predicted_uptime_minutes=prediction['uptime'],
            confidence=prediction['confidence'],
            timestamp=time.time()
        )
    
    def predict_resources(self, metrics_history: List[Metrics]) -> ResourceAvailability:
        """Predict resource availability"""
        features = self.feature_extractor.extract(metrics_history)
        prediction = self.model.predict_resources(features)
        
        return ResourceAvailability(
            peer_id=metrics_history[-1].peer_id,
            cpu_available_pct=prediction['cpu'],
            memory_available_mb=prediction['memory'],
            bandwidth_available_mbps=prediction['bandwidth'],
            confidence=prediction['confidence']
        )
    
    def _load_model(self, path: str):
        """Load BitNet model from disk"""
        # Implementation using BitNet library
        pass

class FeatureExtractor:
    """Extract features from metrics for ML model"""
    
    def extract(self, metrics_history: List[Metrics]) -> List[float]:
        """
        Extract numerical features from metrics history
        
        Features include:
        - Average latency and variance
        - Latency trend (increasing/decreasing)
        - Throughput average and variance
        - Packet loss rate
        - Error rate and trend
        - Connection stability (disconnection frequency)
        - Time-of-day patterns
        """
        features = []
        
        # Latency features
        latencies = [m.latency_ms for m in metrics_history]
        features.append(np.mean(latencies))
        features.append(np.std(latencies))
        features.append(self._calculate_trend(latencies))
        
        # Throughput features
        throughputs = [m.throughput_bps for m in metrics_history]
        features.append(np.mean(throughputs))
        features.append(np.std(throughputs))
        
        # Packet loss
        packet_losses = [m.packet_loss_pct for m in metrics_history]
        features.append(np.mean(packet_losses))
        
        # Error rate
        error_counts = [m.error_count for m in metrics_history]
        features.append(sum(error_counts))
        features.append(self._calculate_trend(error_counts))
        
        # Connection stability
        state_changes = self._count_state_changes(metrics_history)
        features.append(state_changes)
        
        # Time-of-day (cyclical encoding)
        hour = datetime.now().hour
        features.append(np.sin(2 * np.pi * hour / 24))
        features.append(np.cos(2 * np.pi * hour / 24))
        
        return features
    
    def _calculate_trend(self, values: List[float]) -> float:
        """Calculate trend (positive = increasing, negative = decreasing)"""
        if len(values) < 2:
            return 0.0
        # Simple linear regression slope
        x = np.arange(len(values))
        slope, _ = np.polyfit(x, values, 1)
        return slope
    
    def _count_state_changes(self, metrics_history: List[Metrics]) -> int:
        """Count connection state changes"""
        changes = 0
        for i in range(1, len(metrics_history)):
            if metrics_history[i].conn_state != metrics_history[i-1].conn_state:
                changes += 1
        return changes
```

**Model Trainer:**

```python
class ModelTrainer:
    """Trains and updates the BitNet model"""
    
    def __init__(self, predictor: BitNetPredictor):
        self.predictor = predictor
        self.training_data: List[TrainingExample] = []
    
    def collect_training_example(self, 
                                  metrics_history: List[Metrics],
                                  actual_outcome: NodeOutcome):
        """Collect training data from actual outcomes"""
        features = self.predictor.feature_extractor.extract(metrics_history)
        example = TrainingExample(
            features=features,
            label=actual_outcome.failed,
            uptime=actual_outcome.uptime_minutes
        )
        self.training_data.append(example)
    
    async def train_periodically(self, interval_hours: float):
        """Periodically retrain model with new data"""
        while True:
            await asyncio.sleep(interval_hours * 3600)
            
            if len(self.training_data) >= 1000:
                await self._retrain()
    
    async def _retrain(self):
        """Retrain model with collected data"""
        # Split data
        train_data, val_data = self._split_data(self.training_data)
        
        # Train BitNet model
        # Implementation using BitNet training API
        
        # Validate
        accuracy = self._validate(val_data)
        
        if accuracy > 0.70:
            # Update model
            self.predictor.model = new_model
        
        # Clear old training data
        self.training_data = self.training_data[-5000:]  # Keep recent 5000

@dataclass
class TrainingExample:
    features: List[float]
    label: bool  # True if node failed
    uptime: float  # Actual uptime in minutes

@dataclass
class NodeOutcome:
    peer_id: str
    failed: bool
    uptime_minutes: float
    timestamp: float
```


### 3. Cap'n Proto Interface (Go ↔ Python)

**Responsibilities:**
- Define schemas for all cross-language messages
- Serialize/deserialize metrics, predictions, and control messages
- Provide zero-copy serialization where possible
- Generate language bindings for Go and Python

**Cap'n Proto Schema:**

```capnp
# network_ml.capnp
@0xf1e2d3c4b5a69788;

# Metrics streamed from Receptor to ML layer
struct MetricsMessage {
  timestamp @0 :UInt64;
  peerId @1 :Text;
  latencyMs @2 :Float64;
  throughputBps @3 :Float64;
  packetLossPct @4 :Float64;
  errorCount @5 :UInt32;
  bytesSent @6 :UInt64;
  bytesRecv @7 :UInt64;
  streamCount @8 :UInt32;
  connState @9 :ConnectionState;
}

enum ConnectionState {
  connecting @0;
  connected @1;
  disconnecting @2;
  disconnected @3;
  error @4;
}

# Peer death notification
struct PeerDeathNotification {
  peerId @0 :Text;
  timestamp @1 :UInt64;
  reason @2 :Text;
}

# Health prediction from ML layer
struct HealthPrediction {
  peerId @0 :Text;
  availabilityProbability @1 :Float64;
  predictedUptimeMinutes @2 :Float64;
  confidence @3 :Float64;
  timestamp @4 :UInt64;
}

# Resource availability prediction
struct ResourcePrediction {
  peerId @0 :Text;
  cpuAvailablePct @1 :Float64;
  memoryAvailableMb @2 :Float64;
  bandwidthAvailableMbps @3 :Float64;
  confidence @4 :Float64;
}

# Control messages from ML layer to Go layer
struct ControlMessage {
  union {
    connectPeer @0 :ConnectPeerCommand;
    disconnectPeer @1 :DisconnectPeerCommand;
    initiateDiscovery @2 :InitiateDiscoveryCommand;
    setTargetPeerCount @3 :SetTargetPeerCountCommand;
  }
}

struct ConnectPeerCommand {
  multiaddr @0 :Text;
}

struct DisconnectPeerCommand {
  peerId @0 :Text;
}

struct InitiateDiscoveryCommand {
  count @0 :UInt32;  # Number of peers to discover
}

struct SetTargetPeerCountCommand {
  count @0 :UInt32;
}

# Response messages
struct Response {
  success @0 :Bool;
  error @1 :Text;
}

# Batch messages for efficiency
struct MetricsBatch {
  metrics @0 :List(MetricsMessage);
}

struct HealthPredictionBatch {
  predictions @0 :List(HealthPrediction);
}
```

**Go Implementation:**

```go
package capnproto

import (
    "context"
    capnp "capnproto.org/go/capnp/v3"
    "github.com/yourusername/p2pnet/schema"
)

// MetricsStreamer sends metrics to Python ML layer
type MetricsStreamer interface {
    // Stream single metrics message
    StreamMetrics(ctx context.Context, metrics Metrics) error
    
    // Stream batch of metrics for efficiency
    StreamMetricsBatch(ctx context.Context, batch []Metrics) error
    
    // Notify peer death
    NotifyPeerDeath(ctx context.Context, peerID string, reason string) error
}

type metricsStreamer struct {
    conn *capnp.Conn
}

func NewMetricsStreamer(pythonAddr string) (MetricsStreamer, error) {
    // Connect to Python ML layer via Unix socket or TCP
    conn, err := capnp.Dial("unix", pythonAddr)
    if err != nil {
        return nil, err
    }
    
    return &metricsStreamer{conn: conn}, nil
}

func (s *metricsStreamer) StreamMetrics(ctx context.Context, metrics Metrics) error {
    // Create Cap'n Proto message
    msg, seg, err := capnp.NewMessage(capnp.SingleSegment(nil))
    if err != nil {
        return err
    }
    
    metricsMsg, err := schema.NewRootMetricsMessage(seg)
    if err != nil {
        return err
    }
    
    // Populate message
    metricsMsg.SetTimestamp(uint64(metrics.Timestamp.Unix()))
    metricsMsg.SetPeerId(metrics.PeerID.String())
    metricsMsg.SetLatencyMs(float64(metrics.Latency.Milliseconds()))
    metricsMsg.SetThroughputBps(metrics.Throughput)
    metricsMsg.SetPacketLossPct(metrics.PacketLoss)
    metricsMsg.SetErrorCount(uint32(metrics.ErrorCount))
    metricsMsg.SetBytesSent(metrics.BytesSent)
    metricsMsg.SetBytesRecv(metrics.BytesRecv)
    metricsMsg.SetStreamCount(uint32(metrics.StreamCount))
    metricsMsg.SetConnState(toCapnpConnState(metrics.ConnState))
    
    // Send message
    return s.conn.Send(ctx, msg)
}

// ControlReceiver receives control messages from Python ML layer
type ControlReceiver interface {
    // Start receiving control messages
    Start(ctx context.Context, handler ControlHandler) error
    
    // Stop receiving
    Stop() error
}

type ControlHandler interface {
    OnConnectPeer(multiaddr string) error
    OnDisconnectPeer(peerID string) error
    OnInitiateDiscovery(count int) error
    OnSetTargetPeerCount(count int) error
}

type controlReceiver struct {
    conn    *capnp.Conn
    handler ControlHandler
}

func NewControlReceiver(pythonAddr string, handler ControlHandler) (ControlReceiver, error) {
    conn, err := capnp.Dial("unix", pythonAddr)
    if err != nil {
        return nil, err
    }
    
    return &controlReceiver{
        conn:    conn,
        handler: handler,
    }, nil
}

func (r *controlReceiver) Start(ctx context.Context, handler ControlHandler) error {
    for {
        select {
        case <-ctx.Done():
            return ctx.Err()
        default:
            msg, err := r.conn.Recv(ctx)
            if err != nil {
                return err
            }
            
            controlMsg, err := schema.ReadRootControlMessage(msg)
            if err != nil {
                continue
            }
            
            // Handle message based on type
            switch controlMsg.Which() {
            case schema.ControlMessage_Which_connectPeer:
                cmd, _ := controlMsg.ConnectPeer()
                multiaddr, _ := cmd.Multiaddr()
                r.handler.OnConnectPeer(multiaddr)
                
            case schema.ControlMessage_Which_disconnectPeer:
                cmd, _ := controlMsg.DisconnectPeer()
                peerID, _ := cmd.PeerId()
                r.handler.OnDisconnectPeer(peerID)
                
            case schema.ControlMessage_Which_initiateDiscovery:
                cmd, _ := controlMsg.InitiateDiscovery()
                r.handler.OnInitiateDiscovery(int(cmd.Count()))
                
            case schema.ControlMessage_Which_setTargetPeerCount:
                cmd, _ := controlMsg.SetTargetPeerCount()
                r.handler.OnSetTargetPeerCount(int(cmd.Count()))
            }
        }
    }
}
```

**Python Implementation:**

```python
import capnp
import asyncio
from typing import Callable

# Load schema
network_ml_capnp = capnp.load('network_ml.capnp')

class MetricsReceiver:
    """Receives metrics from Go Receptors"""
    
    def __init__(self, listen_addr: str):
        self.listen_addr = listen_addr
        self.server = None
        self.callback: Optional[Callable[[Metrics], None]] = None
    
    async def start(self, callback: Callable[[Metrics], None]):
        """Start receiving metrics"""
        self.callback = callback
        self.server = await capnp.AsyncIoStream.create_server(
            self._handle_connection,
            self.listen_addr
        )
    
    async def _handle_connection(self, stream):
        """Handle incoming connection from Go"""
        while True:
            try:
                msg = await stream.read_message()
                metrics_msg = msg.as_struct(network_ml_capnp.MetricsMessage)
                
                # Convert to Python Metrics object
                metrics = Metrics(
                    timestamp=metrics_msg.timestamp,
                    peer_id=metrics_msg.peerId,
                    latency_ms=metrics_msg.latencyMs,
                    throughput_bps=metrics_msg.throughputBps,
                    packet_loss_pct=metrics_msg.packetLossPct,
                    error_count=metrics_msg.errorCount,
                    bytes_sent=metrics_msg.bytesSent,
                    bytes_recv=metrics_msg.bytesRecv,
                    stream_count=metrics_msg.streamCount,
                    conn_state=ConnectionState(metrics_msg.connState)
                )
                
                # Invoke callback
                if self.callback:
                    await self.callback(metrics)
                    
            except Exception as e:
                print(f"Error receiving metrics: {e}")
                break
    
    async def stop(self):
        """Stop receiving"""
        if self.server:
            self.server.close()

class ControlSender:
    """Sends control messages to Go layer"""
    
    def __init__(self, go_addr: str):
        self.go_addr = go_addr
        self.conn = None
    
    async def connect(self):
        """Connect to Go layer"""
        stream = await capnp.AsyncIoStream.create_connection(self.go_addr)
        self.conn = capnp.TwoPartyClient(stream)
    
    async def connect_peer(self, multiaddr: str):
        """Instruct Go layer to connect to peer"""
        msg = network_ml_capnp.ControlMessage.new_message()
        cmd = msg.init('connectPeer')
        cmd.multiaddr = multiaddr
        await self.conn.send(msg)
    
    async def disconnect_peer(self, peer_id: str):
        """Instruct Go layer to disconnect from peer"""
        msg = network_ml_capnp.ControlMessage.new_message()
        cmd = msg.init('disconnectPeer')
        cmd.peerId = peer_id
        await self.conn.send(msg)
    
    async def initiate_discovery(self, count: int):
        """Instruct Go layer to discover new peers"""
        msg = network_ml_capnp.ControlMessage.new_message()
        cmd = msg.init('initiateDiscovery')
        cmd.count = count
        await self.conn.send(msg)
    
    async def set_target_peer_count(self, count: int):
        """Set target peer count"""
        msg = network_ml_capnp.ControlMessage.new_message()
        cmd = msg.init('setTargetPeerCount')
        cmd.count = count
        await self.conn.send(msg)

class GoInterface:
    """High-level interface to Go layer"""
    
    def __init__(self, go_addr: str):
        self.control_sender = ControlSender(go_addr)
    
    async def connect(self):
        await self.control_sender.connect()
    
    async def connect_peer(self, multiaddr: str):
        await self.control_sender.connect_peer(multiaddr)
    
    async def disconnect_peer(self, peer_id: str):
        await self.control_sender.disconnect_peer(peer_id)
    
    async def initiate_discovery(self, count: int):
        await self.control_sender.initiate_discovery(count)
    
    async def set_target_peer_count(self, count: int):
        await self.control_sender.set_target_peer_count(count)
```

### 4. Shared Memory Buffer (Go ↔ Python)

**Responsibilities:**
- Provide high-throughput data transfer for bulk data (>1MB)
- Use memory-mapped files for cross-process access
- Implement synchronization for concurrent access
- Minimize memory copies

**Go Implementation:**

```go
package sharedmem

import (
    "fmt"
    "os"
    "sync"
    "syscall"
)

// SharedBuffer represents a shared memory region
type SharedBuffer struct {
    ID      string
    Size    int
    Path    string
    data    []byte
    file    *os.File
    mu      sync.RWMutex
}

// Manager manages shared memory buffers
type Manager struct {
    buffers map[string]*SharedBuffer
    mu      sync.RWMutex
    basePath string
}

func NewManager(basePath string) *Manager {
    return &Manager{
        buffers:  make(map[string]*SharedBuffer),
        basePath: basePath,
    }
}

// Allocate creates a new shared memory buffer
func (m *Manager) Allocate(id string, size int) (*SharedBuffer, error) {
    m.mu.Lock()
    defer m.mu.Unlock()
    
    // Create memory-mapped file
    path := fmt.Sprintf("%s/%s.shm", m.basePath, id)
    file, err := os.Create(path)
    if err != nil {
        return nil, err
    }
    
    // Set file size
    if err := file.Truncate(int64(size)); err != nil {
        file.Close()
        return nil, err
    }
    
    // Memory-map the file
    data, err := syscall.Mmap(
        int(file.Fd()),
        0,
        size,
        syscall.PROT_READ|syscall.PROT_WRITE,
        syscall.MAP_SHARED,
    )
    if err != nil {
        file.Close()
        return nil, err
    }
    
    buffer := &SharedBuffer{
        ID:   id,
        Size: size,
        Path: path,
        data: data,
        file: file,
    }
    
    m.buffers[id] = buffer
    return buffer, nil
}

// Write writes data to shared buffer
func (b *SharedBuffer) Write(data []byte) error {
    b.mu.Lock()
    defer b.mu.Unlock()
    
    if len(data) > b.Size {
        return fmt.Errorf("data size %d exceeds buffer size %d", len(data), b.Size)
    }
    
    copy(b.data, data)
    return nil
}

// Read reads data from shared buffer
func (b *SharedBuffer) Read() []byte {
    b.mu.RLock()
    defer b.mu.RUnlock()
    
    result := make([]byte, b.Size)
    copy(result, b.data)
    return result
}

// Free releases the shared buffer
func (m *Manager) Free(id string) error {
    m.mu.Lock()
    defer m.mu.Unlock()
    
    buffer, exists := m.buffers[id]
    if !exists {
        return fmt.Errorf("buffer %s not found", id)
    }
    
    // Unmap memory
    if err := syscall.Munmap(buffer.data); err != nil {
        return err
    }
    
    // Close and remove file
    buffer.file.Close()
    os.Remove(buffer.Path)
    
    delete(m.buffers, id)
    return nil
}

// GetAddress returns the memory address of the buffer
func (b *SharedBuffer) GetAddress() uintptr {
    return uintptr(unsafe.Pointer(&b.data[0]))
}
```

**Python Implementation:**

```python
import mmap
import os
from typing import Optional

class SharedBuffer:
    """Shared memory buffer for Python"""
    
    def __init__(self, id: str, size: int, path: str):
        self.id = id
        self.size = size
        self.path = path
        self.file = None
        self.mmap = None
    
    def open(self):
        """Open and map the shared memory file"""
        self.file = open(self.path, 'r+b')
        self.mmap = mmap.mmap(self.file.fileno(), self.size)
    
    def write(self, data: bytes):
        """Write data to shared buffer"""
        if len(data) > self.size:
            raise ValueError(f"Data size {len(data)} exceeds buffer size {self.size}")
        
        self.mmap.seek(0)
        self.mmap.write(data)
        self.mmap.flush()
    
    def read(self) -> bytes:
        """Read data from shared buffer"""
        self.mmap.seek(0)
        return self.mmap.read(self.size)
    
    def close(self):
        """Close the shared buffer"""
        if self.mmap:
            self.mmap.close()
        if self.file:
            self.file.close()

class SharedMemoryManager:
    """Manages shared memory buffers in Python"""
    
    def __init__(self, base_path: str):
        self.base_path = base_path
        self.buffers: Dict[str, SharedBuffer] = {}
    
    def open_buffer(self, id: str, size: int) -> SharedBuffer:
        """Open an existing shared buffer created by Go"""
        path = f"{self.base_path}/{id}.shm"
        
        if not os.path.exists(path):
            raise FileNotFoundError(f"Shared buffer {path} not found")
        
        buffer = SharedBuffer(id, size, path)
        buffer.open()
        
        self.buffers[id] = buffer
        return buffer
    
    def close_buffer(self, id: str):
        """Close a shared buffer"""
        if id in self.buffers:
            self.buffers[id].close()
            del self.buffers[id]
```

## Data Models

### Metrics Data Flow

```
Peer Connection → Receptor → Metrics Collection → Cap'n Proto Serialization → 
Python ML Layer → Feature Extraction → BitNet Inference → Health Prediction → 
Peer Pool Manager → Control Messages → Go Layer → Connect/Disconnect Actions
```

### Metrics History Storage

```python
class MetricsHistory:
    """Stores metrics history for each peer"""
    
    def __init__(self, max_history_minutes: int = 60):
        self.max_history_minutes = max_history_minutes
        self.history: Dict[str, List[Metrics]] = {}
    
    def add_metrics(self, metrics: Metrics):
        """Add metrics to history"""
        peer_id = metrics.peer_id
        
        if peer_id not in self.history:
            self.history[peer_id] = []
        
        self.history[peer_id].append(metrics)
        
        # Trim old metrics
        cutoff_time = time.time() - (self.max_history_minutes * 60)
        self.history[peer_id] = [
            m for m in self.history[peer_id]
            if m.timestamp >= cutoff_time
        ]
    
    def get_history(self, peer_id: str, minutes: int = 5) -> List[Metrics]:
        """Get recent metrics history for a peer"""
        if peer_id not in self.history:
            return []
        
        cutoff_time = time.time() - (minutes * 60)
        return [
            m for m in self.history[peer_id]
            if m.timestamp >= cutoff_time
        ]
    
    def remove_peer(self, peer_id: str):
        """Remove peer from history"""
        if peer_id in self.history:
            del self.history[peer_id]
```


## Correctness Properties

*A property is a characteristic or behavior that should hold true across all valid executions of a system—essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.*


### Property Reflection

After analyzing all acceptance criteria, consolidations to eliminate redundancy:

- **Timing properties (2.2, 2.4, 3.3, 4.3, 6.1, 8.3, 9.4, 10.5, 20.3, 20.4, 24.4)**: Group by component
- **Metrics completeness (5.3, 6.3, 9.3, 16.1)**: Combine into comprehensive metrics property
- **Resource constraints (10.4, 20.5)**: Combine memory usage properties
- **Peer management (7.2, 7.3, 7.4, 8.4)**: Combine ML layer peer pool management
- **Stream independence (18.4, 18.5, 15.5)**: Combine into stream isolation property

### Core Properties

**Property 1: NAT Traversal Connectivity**
*For any* two peers where at least one is behind NAT, the P2P substrate should establish connectivity either directly or through relay nodes.
**Validates: Requirements 1.4**

**Property 2: Connection Establishment Time**
*For any* reachable peer, connection establishment should complete within 5 seconds.
**Validates: Requirements 2.2**

**Property 3: Resource Cleanup on Disconnect**
*For any* peer disconnection, all streams and resources should be released within 1 second.
**Validates: Requirements 2.4**

**Property 4: Descriptive Error Messages**
*For any* connection failure, the error message should include the failure reason and peer information.
**Validates: Requirements 2.5**

**Property 5: Peer Discovery Time**
*For any* active network, discovery should find at least one peer within 30 seconds of initiation.
**Validates: Requirements 3.3**

**Property 6: Continuous Discovery**
*For any* running network instance, peer discovery should continue in the background and find new peers periodically.
**Validates: Requirements 3.4**

**Property 7: Discovery Notifications**
*For any* newly discovered peer, the ML layer should receive a notification within 1 second.
**Validates: Requirements 3.5**

**Property 8: Peer List Completeness**
*For any* peer in the peer list, the entry should include peer ID, multiaddr, and connection status.
**Validates: Requirements 4.2**

**Property 9: Peer List Query Performance**
*For any* peer list query, the response should be returned within 10ms.
**Validates: Requirements 4.3**

**Property 10: Peer List Consistency**
*For any* peer connection or disconnection event, the peer list should reflect the change within 100ms.
**Validates: Requirements 4.4**

**Property 11: Receptor Creation**
*For any* established peer connection, a Receptor object should be created and bound to that peer.
**Validates: Requirements 5.1**

**Property 12: Receptor Monitoring**
*For any* active Receptor, it should continuously monitor the peer connection and collect metrics.
**Validates: Requirements 5.2**

**Property 13: Comprehensive Metrics Collection**
*For any* Receptor, collected metrics should include timestamp, peer ID, latency, throughput, packet loss, error count, bytes sent/received, stream count, and connection state.
**Validates: Requirements 5.3, 6.3, 16.1**

**Property 14: Real-Time Metrics Streaming**
*For any* Receptor, metrics should be streamed to the ML layer at least once per second.
**Validates: Requirements 5.4, 6.1**

**Property 15: Receptor Cleanup on Peer Death**
*For any* peer disconnection, the Receptor should notify the ML layer and terminate gracefully within 1 second.
**Validates: Requirements 5.5**

**Property 16: Metrics Buffering**
*For any* Receptor unable to deliver metrics, it should buffer up to 100 samples without dropping data.
**Validates: Requirements 6.4**

**Property 17: Automatic Peer Pool Management**
*For any* time when active peer count falls below target, the ML layer should initiate discovery and connect to new peers to reach the target.
**Validates: Requirements 7.2, 7.3**

**Property 18: Peer Removal on Death**
*For any* peer death notification, the ML layer should remove the peer from the pool within 1 second.
**Validates: Requirements 7.4**

**Property 19: Universal Health Analysis**
*For any* peer with metrics history, the BitNet predictor should analyze the metrics and produce a health prediction.
**Validates: Requirements 8.1**

**Property 20: Health Prediction Output**
*For any* peer, the health prediction should include availability probability for the next 5 minutes.
**Validates: Requirements 8.2**

**Property 21: Prediction Update Frequency**
*For any* peer, health predictions should be updated at least once per minute.
**Validates: Requirements 8.3, 9.4**

**Property 22: Proactive Replacement**
*For any* peer with predicted availability below 50%, the ML layer should initiate discovery for replacement peers.
**Validates: Requirements 8.4**

**Property 23: Resource Prediction Completeness**
*For any* resource availability prediction, it should include estimated CPU, memory, and bandwidth availability.
**Validates: Requirements 9.2, 9.3**

**Property 24: Inference Memory Constraint**
*For any* inference operation, the BitNet predictor should consume no more than 1GB RAM.
**Validates: Requirements 10.4**

**Property 25: Prediction Performance**
*For any* set of peers, the BitNet predictor should complete predictions for all peers within 500ms.
**Validates: Requirements 10.5**

**Property 26: Training Data Collection**
*For any* peer failure or success event, the ML layer should collect the metrics history and actual outcome as training data.
**Validates: Requirements 11.1**

**Property 27: Non-Blocking Retraining**
*For any* retraining operation, ongoing predictions should continue without interruption.
**Validates: Requirements 11.3**

**Property 28: Cap'n Proto Serialization**
*For any* metrics message sent from Go to Python, Cap'n Proto serialization should be used.
**Validates: Requirements 12.3**

**Property 29: Cap'n Proto Deserialization**
*For any* Cap'n Proto message received in Python, it should be successfully deserialized into Python objects.
**Validates: Requirements 12.4**

**Property 30: Concurrent Shared Memory Access**
*For any* shared memory buffer, concurrent readers and writers should access it safely without data corruption.
**Validates: Requirements 13.2**

**Property 31: Automatic Transport Selection**
*For any* data transfer, if size exceeds 1MB, shared memory should be used instead of Cap'n Proto.
**Validates: Requirements 13.3**

**Property 32: Zero-Copy Send**
*For any* send-by-address operation, data should be read directly from the provided address without intermediate copying.
**Validates: Requirements 14.2**

**Property 33: Multi-Peer Send from Single Address**
*For any* memory address, data should be sendable to multiple peers without requiring separate copies per peer.
**Validates: Requirements 14.3**

**Property 34: Send Completion Callback**
*For any* send-by-address operation, the completion callback should be invoked when the send completes or fails.
**Validates: Requirements 14.5**

**Property 35: Concurrent Multi-Peer Receiving**
*For any* set of connected peers, the multi-peer receiver should receive data from all peers concurrently.
**Validates: Requirements 15.1**

**Property 36: Receive Callback Invocation**
*For any* data arriving from a peer, the receive callback should be invoked with the peer ID and data.
**Validates: Requirements 15.3**

**Property 37: Multi-Peer Receiver Scalability**
*For any* network with up to 100 concurrent peers, the multi-peer receiver should handle all connections without dropping data.
**Validates: Requirements 15.4**

**Property 38: Receive Buffer Isolation**
*For any* two peers, blocking or slow receiving from one peer should not affect receiving from the other peer.
**Validates: Requirements 15.5, 18.4**

**Property 39: Throughput Calculation**
*For any* connection, throughput should be calculated based on bytes sent and received over time.
**Validates: Requirements 16.3**

**Property 40: Metrics Provision to Receptors**
*For any* connection, the connection monitor should provide quality metrics to the Receptor for streaming.
**Validates: Requirements 16.5**

**Property 41: Goroutine Limit**
*For any* running network instance, the number of concurrent goroutines should not exceed a configured maximum.
**Validates: Requirements 17.5**

**Property 42: Stream Multiplexing**
*For any* peer connection, multiple logical streams should be supported over a single connection.
**Validates: Requirements 18.1**

**Property 43: Named Streams**
*For any* client request, named streams should be creatable for different purposes (e.g., "metrics", "data", "control").
**Validates: Requirements 18.3**

**Property 44: Independent Stream Flow Control**
*For any* stream, flow control should be independent from other streams on the same connection.
**Validates: Requirements 18.5**

**Property 45: Graceful Failure Handling**
*For any* connection failure, the network library should handle it gracefully without crashing the process.
**Validates: Requirements 19.1**

**Property 46: Exponential Backoff Retry**
*For any* unreachable peer, connection retries should use exponential backoff timing.
**Validates: Requirements 19.2**

**Property 47: Detailed Error Messages**
*For any* failure mode, error messages should include error type, context, and actionable information.
**Validates: Requirements 19.3**

**Property 48: ML Layer Crash Resilience**
*For any* ML layer crash, the P2P substrate should continue operating and buffer metrics until ML layer recovers.
**Validates: Requirements 19.4**

**Property 49: Circuit Breaker for Failing Peers**
*For any* peer with repeated failures, a circuit breaker should open and prevent further connection attempts for a cooldown period.
**Validates: Requirements 19.5**

**Property 50: Scalability to 1000 Peers**
*For any* network instance, it should support at least 1000 concurrent peer connections without degradation.
**Validates: Requirements 20.1**

**Property 51: Low Latency Metrics Streaming**
*For any* metrics stream, latency from collection to ML layer receipt should be less than 10ms.
**Validates: Requirements 20.3**

**Property 52: High-Volume Metrics Processing**
*For any* 1000 peers sending metrics, the ML layer should process all metrics within 1 second.
**Validates: Requirements 20.4**

**Property 53: Memory Efficiency**
*For any* network with 100 active peers, total memory consumption should be less than 500MB.
**Validates: Requirements 20.5**

**Property 54: Configuration Validation**
*For any* invalid configuration value, the network library should reject it and return a descriptive error.
**Validates: Requirements 21.3**

**Property 55: Runtime Reconfiguration**
*For any* non-critical parameter, it should be reconfigurable at runtime without restarting the network.
**Validates: Requirements 21.5**

**Property 56: Correlated Logging**
*For any* operation spanning multiple components, all log entries should include a correlation ID.
**Validates: Requirements 22.2**

**Property 57: Log Safety**
*For any* log entry, it should not contain sensitive information such as private keys or payload data.
**Validates: Requirements 22.5**

**Property 58: Peer Authentication**
*For any* peer connection attempt, the peer should be authenticated using cryptographic identity verification.
**Validates: Requirements 23.2**

**Property 59: Unauthenticated Peer Rejection**
*For any* peer failing authentication, the connection should be rejected immediately.
**Validates: Requirements 23.3**

**Property 60: Rate Limiting**
*For any* peer sending requests above the rate limit, subsequent requests should be throttled or rejected.
**Validates: Requirements 23.5**

**Property 61: Graceful Shutdown**
*For any* shutdown request, all peer connections should be closed gracefully within 5 seconds.
**Validates: Requirements 24.2, 24.4**

**Property 62: Metrics Flush on Shutdown**
*For any* shutdown, buffered metrics should be flushed to the ML layer before the process exits.
**Validates: Requirements 24.3**

**Property 63: Receptor Notification on Shutdown**
*For any* shutdown, all Receptors should be notified to terminate before shutdown completes.
**Validates: Requirements 24.5**

## Error Handling

### Error Categories

**Network Errors:**
- Connection timeout
- Peer unreachable
- Stream errors
- Protocol errors

**ML Layer Errors:**
- Prediction failures
- Model loading errors
- Training failures
- Resource exhaustion

**Synchronization Errors:**
- Cap'n Proto serialization failures
- Shared memory access errors
- Message delivery failures

**Resource Errors:**
- Memory allocation failures
- Goroutine limit exceeded
- Buffer overflow

### Error Handling Strategies

**Retry with Exponential Backoff:**
- Connection failures
- Temporary ML layer unavailability
- Transient network errors

**Immediate Failure:**
- Authentication failures
- Invalid configuration
- Unrecoverable protocol errors

**Graceful Degradation:**
- ML layer crash → buffer metrics, continue networking
- Discovery failure → use existing peers
- Prediction failure → use default heuristics

**Circuit Breaker:**
- Repeated connection failures → open circuit, cooldown period
- Repeated ML errors → disable predictions temporarily

## Testing Strategy

### Dual Testing Approach

**Unit Tests:**
- Specific connection scenarios
- Edge cases (empty peer list, single peer, max peers)
- Error conditions (network failures, invalid inputs)
- Component integration (Go-Python communication)

**Property-Based Tests:**
- Universal properties across all inputs
- Randomized peer configurations
- Minimum 100 iterations per property test
- Each test references design property

### Property-Based Testing Configuration

**Libraries:**
- **Go**: Use `gopter` or `rapid`
- **Python**: Use `hypothesis`

**Configuration:**
- Minimum 100 iterations: `PBT_ITERATIONS=100`
- Reproducible seeds: `PBT_SEED=<value>`
- Shrinking enabled for minimal failing examples

**Test Tagging:**
```go
// Feature: p2p-network-layer, Property 1: NAT Traversal Connectivity
func TestNATTraversal(t *testing.T) {
    // Test implementation
}
```

### Testing Challenges

**Network Simulation:**
- Use libp2p test utilities for network simulation
- Mock NAT scenarios
- Inject latency and packet loss

**ML Testing:**
- Mock BitNet for unit tests
- Use pre-trained model for integration tests
- Validate predictions with test dataset

**Performance Testing:**
- Benchmark with 1000 simulated peers
- Measure throughput and latency
- Profile memory usage

## Implementation Roadmap

### Phase 1: Core P2P Substrate (Weeks 1-2)
- libp2p initialization
- Peer connection/disconnection
- Basic discovery (DHT, mDNS)
- Stream multiplexing

### Phase 2: Receptor and Metrics (Weeks 3-4)
- Receptor implementation
- Metrics collection
- Cap'n Proto schemas
- Go-Python communication

### Phase 3: ML Layer (Weeks 5-7)
- BitNet integration
- Feature extraction
- Health prediction
- Peer pool management

### Phase 4: Advanced Features (Weeks 8-9)
- Shared memory buffers
- Zero-copy send
- Multi-peer receiver
- Circuit breakers

### Phase 5: Production Hardening (Weeks 10-11)
- Comprehensive error handling
- Logging and monitoring
- Performance optimization
- Documentation

### Phase 6: Testing and Deployment (Week 12)
- Property-based tests
- Integration tests
- Performance benchmarks
- Production deployment

## Conclusion

The P2P Network Layer provides a production-ready networking library with intelligent peer management through ML-based health prediction. The system combines Go's efficient networking with Python's ML capabilities, using Cap'n Proto and shared memory for zero-copy communication. The library is designed for high performance, scalability, and resilience, making it suitable for distributed edge computing applications.

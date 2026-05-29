@0xf1e2d3c4b5a69788;

using Go = import "/go.capnp";
$Go.package("schema");
$Go.import("github.com/abhinavnehra/omnyxnet_network/go/schema");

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

# Wrapper that multiplexes MetricsMessage and PeerDeathNotification on one socket.
# The Go layer sends MetricsEvent frames; Python decodes the union to dispatch.
struct MetricsEvent {
  union {
    metrics   @0 :MetricsMessage;
    peerDeath @1 :PeerDeathNotification;
  }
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

# Control messages from ML layer to Go layer.
# authToken carries the CONTROL_AUTH_TOKEN shared secret (empty = unauthenticated).
struct ControlMessage {
  authToken @4 :Text;
  union {
    connectPeer      @0 :ConnectPeerCommand;
    disconnectPeer   @1 :DisconnectPeerCommand;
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

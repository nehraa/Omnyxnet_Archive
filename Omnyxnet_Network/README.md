# Omnyxnet Network Layer

High-performance P2P networking library with ML-based node intelligence.

## Features

- **P2P Networking**: Built on libp2p with DHT and mDNS discovery
- **Resilient Connectivity**: Hole punching, AutoRelay fallback, and relay service caps for metered links
- **QUIC-First Transport**: QUIC-only by default with optional legacy TCP fallback
- **ML-Based Intelligence**: Custom 1-bit neural network using BitNet techniques for node health prediction
- **Zero-Copy Communication**: Efficient Go-Python communication via Cap'n Proto and shared memory
- **Automatic Peer Management**: ML layer maintains target peer count and proactively replaces failing nodes
- **High Performance**: Supports 1000+ concurrent peers with <500ms inference time

## Quick Start

### Prerequisites

- Go 1.21+
- Python 3.9+
- Cap'n Proto compiler

### Build

```bash
# Install dependencies
go mod download
python3 -m pip install -r requirements.txt

# Generate Cap'n Proto bindings
make capnp

# Build Go components
make go-build

# Setup Python environment
make py-setup
```

### Run

Terminal 1 - Start Go P2P Layer:
```bash
./bin/omnyxnet
```

Terminal 2 - Start Python ML Layer:
```bash
./venv/bin/python python/main.py
```

## Architecture

```
┌─────────────────────────────────────────┐
│         Client Application              │
└─────────────────┬───────────────────────┘
                  │
     ┌────────────┴────────────┐
     │                         │
┌────▼─────────┐      ┌───────▼────────┐
│  Go P2P      │◄────►│  Python ML     │
│  Substrate   │      │  Layer         │
│              │      │                │
│ - libp2p     │      │ - BitNet       │
│ - Receptors  │      │ - Predictions  │
│ - Metrics    │      │ - Peer Pool    │
└──────┬───────┘      └────────────────┘
       │
       │ P2P Protocol
       │
┌──────▼───────────────────────────┐
│       Peer Network               │
│  (Other nodes running same lib)  │
└──────────────────────────────────┘
```

## Components

### Go P2P Substrate (`go/p2pnet/`)
- **network.go**: libp2p host initialization, connection management, NAT traversal
- **receptor.go**: Per-peer monitoring, metrics collection, streaming to ML layer
- **monitor.go**: Connection quality tracking (latency, throughput, packet loss)
- **multi_receiver.go**: Concurrent data receiving from multiple peers

### Python ML Layer (`python/ml/`)
- **bitnet/model.py**: Custom 1-bit neural network with ternary quantization
- **bitnet_predictor.py**: Node health and resource prediction
- **feature_extractor.py**: Converts network metrics to ML features
- **peer_pool_manager.py**: Maintains target peer count, health monitoring
  and churn-risk based mitigation (preemptive discovery + disconnect)
- **metrics_history.py**: Time-series storage of peer metrics

### Communication (`schema/`)
- **network_ml.capnp**: Cap'n Proto message schemas for Go↔Python communication

## Custom 1-Bit Model

We implement a custom neural network using techniques from Microsoft's BitNet research:

- **Ternary Weight Quantization**: Weights constrained to {-1, 0, +1}
- **8-bit Activations**: Activations quantized to 8-bit integers
- **Small Model Size**: <200MB, suitable for edge deployment
- **Fast Inference**: <500ms for 1000 peers

### Model Architecture

- Input: 15 numerical features extracted from network metrics
- Hidden: 3 layers of BitLinear with 128 units each
- Output: Multi-task heads for:
  - Node health (availability probability, uptime prediction)
  - Resource availability (CPU, memory, bandwidth)

## Configuration

Environment variables:
- `TARGET_PEER_COUNT`: Number of peers to maintain (default: 20)
- `ENABLE_MDNS`: Enable mDNS discovery (default: true)
- `ENABLE_LEGACY_TCP_FALLBACK`: Allow non-QUIC/TCP peer addresses (default: false)
- `ML_LAYER_ADDR`: Unix socket for ML metrics receiver (default: /tmp/omnyxnet_ml.sock)
- `GO_LAYER_ADDR`: Unix socket for Go control receiver (default: /tmp/omnyxnet_go.sock)
- `CONTROL_AUTH_TOKEN`: Optional shared token required for control commands when set
- `SHARED_MEMORY_PATH`: Path for shared memory files (default: /tmp/omnyxnet_shm)
- `OMNYXNET_METERED_CONNECTION`: When true, applies stricter relay/resource limits to reduce data usage (default: false)

## Performance

- Supports **1000+ concurrent peer connections**
- **<10ms** metrics streaming latency
- **<500ms** prediction inference for all peers
- **<500MB** memory usage with 100 active peers

## Testing

```bash
# Run Go tests
make test-go

# Run Python tests
make test-python

# Run all tests
make test
```

## License

MIT License - see LICENSE file for details

## Contributing

Contributions welcome! Please open an issue or pull request.

## References

- BitNet: Scaling 1-bit Transformers for Large Language Models (Microsoft Research)
- libp2p: Modular peer-to-peer networking stack
- Cap'n Proto: Insanely fast data interchange format

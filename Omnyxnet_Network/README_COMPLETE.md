# OmnyxNet Complete System Documentation

## System Overview

OmnyxNet is a privacy-first, RAM-only P2P communication platform with:
- **Rust Backend Core**: Ghost Protocol, encryption, file operations, IPC coordination
- **Go Networking Layer**: P2P connections via Omnyxnet_Network, ML-driven peer management
- **Python ML Layer**: BitNet models for translation, emotion analysis, peer health prediction
- **Next.js Frontend**: Soft, sleek UI with real-time WebSocket connection to backend

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                   Frontend (Next.js)                             │
│  - Dashboard, Ghost Lobby, Vibe Nebula, Dream Map               │
│  - WebSocket client connects to Rust backend                    │
└───────────────────────────┬─────────────────────────────────────┘
                            │
                     WebSocket (JSON)
                            │
┌───────────────────────────▼─────────────────────────────────────┐
│              Rust Backend Core (omnyxnet_core)                   │
│                                                                   │
│  - Ghost Protocol (RAM-only storage with mlock)                  │
│  - Encryption (Fortress/Warrior/Berserker)                       │
│  - File Operations (Relics, AI models)                           │
│  - Entropy Collection (mic/camera/accelerometer)                 │
│  - Shared Memory Manager                                         │
│  - WebSocket Bridge (port 8080)                                  │
│  - Cap'n Proto IPC Server (port 9000)                            │
│                                                                   │
└──────────┬────────────────────────────────┬─────────────────────┘
           │                                │
    Cap'n Proto IPC                  Cap'n Proto IPC
           │                                │
┌──────────▼────────────┐        ┌─────────▼──────────┐
│  Go Networking        │        │   Python ML        │
│                       │◄───────┤                    │
│  - Omnyxnet_Network   │ Unix   │  - BitNet Models   │
│  - P2P Connections    │ Socket │  - Translation     │
│  - Receptors          │ (CSV)  │  - Emotion         │
│  - Compression        │        │  - Digital Twin    │
│  - Mesh Networking    │        │  - Peer Health     │
│                       │        │  - Pool Manager    │
└───────────────────────┘        └────────────────────┘
```

## Components

### 1. Rust Backend Core (`Omnyxnet_Network/rust/`)

**Purpose**: Core backend providing Ghost Protocol, encryption, and IPC coordination

**Modules**:
- `ghost_protocol.rs`: RAM-only memory management with mlock()
- `encryption.rs`: Fortress/Warrior/Berserker encryption modes
- `file_ops.rs`: Relic storage, AI model loading, secure deletion
- `entropy.rs`: Hardware entropy collection
- `shared_mem.rs`: Memory-mapped files for high-bandwidth IPC
- `ipc_server.rs`: Cap'n Proto RPC server
- `websocket_bridge.rs`: WebSocket bridge for frontend
- `main.rs`: Entry point, coordinates all modules

**Build & Run**:
```bash
cd Omnyxnet_Network/rust
cargo build --release
cargo run --release
```

**Environment Variables**:
- `OMNYXNET_DATA_DIR`: Base directory for data (default: `~/.omnyxnet`)
- `OMNYXNET_IPC_ADDR`: IPC server address (default: `127.0.0.1:9000`)
- `OMNYXNET_WS_ADDR`: WebSocket bridge address (default: `127.0.0.1:8080`)

**Ports**:
- `8080`: WebSocket bridge for frontend
- `9000`: Cap'n Proto IPC server for Go/Python

### 2. Go Networking Layer (`Omnyxnet_Network/go/`)

**Purpose**: P2P networking using Omnyxnet_Network library

**Modules**:
- `p2pnet/network.go`: Main networking logic
- `p2pnet/receptor.go`: Per-peer monitoring
- `p2pnet/multi_receiver.go`: Multi-peer receiver
- `capnproto/comm.go`: IPC communication
- `sharedmem/manager.go`: Shared memory

**Build & Run**:
```bash
cd Omnyxnet_Network
go run cmd/main.go
```

**Features**:
- P2P connections via libp2p
- Peer discovery (DHT + mDNS)
- Receptor metrics streaming
- Unix socket IPC with Python
- ML-driven peer management

### 3. Python ML Layer (`Omnyxnet_Network/python/`)

**Purpose**: BitNet models for AI features and peer health prediction

**Modules**:
- `ml/bitnet_predictor.py`: BitNet model inference
- `ml/feature_extractor.py`: Feature engineering
- `ml/peer_pool_manager.py`: Peer management
- `ml/metrics_history.py`: Metrics storage
- `capnproto/comm.py`: IPC communication

**Setup & Run**:
```bash
cd Omnyxnet_Network
python3 -m venv venv
source venv/bin/activate
pip install -r requirements.txt
python python/main.py
```

**Features**:
- BitNet 1.58-bit models
- Node health prediction
- Peer pool management
- Unix socket IPC with Go

### 4. Next.js Frontend (`omnyxnet-frontend/`)

**Purpose**: User interface with soft, sleek design

**Components**:
- `Dashboard.tsx`: Main dashboard
- `GhostLobby.tsx`: Chat interface
- `VibeNebula.tsx`: 3D match visualization
- `DreamMap.tsx`: Relationship terrain
- `FortressMode.tsx`: Encryption UI
- `BerserkerMode.tsx`: No encryption UI

**Setup & Run**:
```bash
cd omnyxnet-frontend
npm install
npm run dev
```

**Features**:
- WebSocket connection to Rust backend
- Real-time message passing
- Framer Motion animations
- Three.js 3D visualizations
- Tailwind CSS styling

## Data Flow

### Message Send Flow

1. User types message in Ghost Lobby
2. Frontend sends via WebSocket to Rust backend
3. Rust encrypts message (if Fortress/Warrior mode)
4. Rust forwards to Go networking layer via IPC
5. Go compresses and sends via P2P to recipient
6. Recipient's Go receives and decompresses
7. Recipient's Rust decrypts
8. Recipient's frontend displays message

### Metrics Flow

1. Go Receptors collect peer metrics every second
2. Go sends metrics to Python via Unix socket (CSV format)
3. Python parses and stores in metrics history
4. Python runs BitNet prediction on metrics
5. If peer health < 50%, Python sends DISCOVER command to Go
6. Go initiates peer discovery
7. Metrics also sent to Rust backend
8. Rust forwards to frontend via WebSocket
9. Frontend displays in Dashboard

### Encryption Modes

**Fortress Mode** (Asymmetric):
- RSA for key exchange
- AES-256-GCM for data encryption
- Highest security, slower performance

**Warrior Mode** (Symmetric):
- AES-256-GCM for data encryption
- Shared key between peers
- Good security, fast performance

**Berserker Mode** (None):
- No encryption
- Fastest performance
- Use only for public data

## Running the Complete System

### 1. Start Rust Backend

```bash
cd Omnyxnet_Network/rust
cargo run --release
```

Expected output:
```
Starting OmnyxNet Core Backend
Initializing Ghost Protocol memory manager...
Initializing encryption engine...
Starting IPC server on 127.0.0.1:9000...
Starting WebSocket bridge on 127.0.0.1:8080...
OmnyxNet Core Backend ready
```

### 2. Start Go Networking Layer

```bash
cd Omnyxnet_Network
go run cmd/main.go
```

Expected output:
```
Initializing Omnyxnet_Network...
Starting P2P networking...
Connected to Rust backend via IPC
Listening for peers...
```

### 3. Start Python ML Layer

```bash
cd Omnyxnet_Network
source venv/bin/activate
python python/main.py
```

Expected output:
```
Loading BitNet models...
Starting IPC receiver...
Connected to Go networking layer
Peer pool manager started
```

### 4. Start Frontend

```bash
cd omnyxnet-frontend
npm run dev
```

Expected output:
```
Ready on http://localhost:3000
```

### 5. Open Browser

Navigate to `http://localhost:3000`

You should see:
- Dashboard with network metrics
- Ghost Lobby for messaging
- Vibe Nebula for peer discovery
- All components connected to backend

## Testing

### Test Rust Backend

```bash
cd Omnyxnet_Network/rust
cargo test
```

### Test Go Networking

```bash
cd Omnyxnet_Network
go test ./go/...
```

### Test Python ML

```bash
cd Omnyxnet_Network
source venv/bin/activate
pytest tests/
```

## Configuration

### Rust Backend

Edit `~/.omnyxnet/config.toml`:
```toml
[backend]
ipc_addr = "127.0.0.1:9000"
ws_addr = "127.0.0.1:8080"
data_dir = "~/.omnyxnet"

[ghost_protocol]
max_buffer_size = 10485760  # 10MB

[encryption]
default_mode = "warrior"
```

### Go Networking

Edit `Omnyxnet_Network/config.yaml`:
```yaml
network:
  listen_port: 4001
  max_peers: 50
  target_peer_count: 10
  enable_mesh: true
```

### Python ML

Edit `Omnyxnet_Network/python/config.json`:
```json
{
  "bitnet": {
    "model_path": "models/bitnet_model.pth",
    "device": "cpu"
  },
  "peer_pool": {
    "target_count": 10,
    "health_threshold": 50
  }
}
```

## Troubleshooting

### Frontend can't connect to backend

Check that Rust backend is running on port 8080:
```bash
lsof -i :8080
```

### Go can't connect to Rust IPC

Check that Rust backend is running on port 9000:
```bash
lsof -i :9000
```

### Python can't connect to Go

Check Unix socket exists:
```bash
ls -la /tmp/omnyxnet_*.sock
```

### No peers connecting

Check firewall settings:
```bash
sudo ufw allow 4001/tcp
```

## Next Steps

### Implement Missing Features

1. **Translation**: Integrate BitNet translation model
2. **Emotion Analysis**: Implement emotion detection from audio
3. **Digital Twin**: Train personalized language models
4. **Vibe Matching**: Implement semantic similarity matching
5. **Haptic Feedback**: Map vocal characteristics to haptics
6. **Soundscape Generation**: Generate emotion-based audio
7. **Bio-Signature**: Implement camera-based verification
8. **Relic Generation**: Create conversation artifacts

### Optimize Performance

1. Replace CSV IPC with Cap'n Proto binary
2. Implement zero-copy data transfer
3. Add connection pooling
4. Optimize BitNet inference
5. Add caching layers

### Add Mobile Support

1. iOS app (Swift/SwiftUI)
2. Android app (Kotlin/Jetpack Compose)
3. Mobile-optimized UI
4. Battery optimization
5. NPU acceleration

## License

MIT License - See LICENSE file for details

## Contributors

- OmnyxNet Team

## Support

For issues and questions:
- GitHub Issues: https://github.com/omnyxnet/omnyxnet
- Discord: https://discord.gg/omnyxnet
- Email: support@omnyxnet.io

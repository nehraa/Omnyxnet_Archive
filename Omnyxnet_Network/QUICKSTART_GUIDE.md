# 🚀 OmnyxNet Quick Start Guide

## 30-Second Start

```bash
cd Omnyxnet_Network
./start_complete_system.sh
```

That's it! The system will:
1. Build all components
2. Start Rust backend, Go networking, Python ML
3. Open the test frontend in your browser

## What You'll See

### Frontend (Browser)
- Real-time network metrics
- 3D Dream Map visualization
- Message history
- Encryption mode controls

### Console Output
- Component status (Rust, Go, Python)
- Service endpoints (IPC: 9000, WebSocket: 8080)
- Log file locations

## Test the System

### 1. Test Dream Map
```bash
python3 test_dream_map.py
```

Expected output:
```
✓ Dream Map generation test passed
✓ Emotion to terrain test passed
✓ Message processing test passed
✓ IPC integration test passed
```

### 2. Test AI Features
```bash
python3 test_ai_features.py
```

### 3. Test Frontend
1. Open `test_frontend.html` in browser
2. Click "Connect" button
3. Watch metrics update in real-time
4. Switch to "Dream Map" tab to see 3D visualization

## Train AI Models (Optional)

### Download Sample Audio
```bash
python3 python/ml/download_audio_samples.py
```

### Train All Models
```bash
python3 python/ml/train_models.py
```

Training takes ~5-10 minutes on CPU, ~1-2 minutes on GPU.

## Manual Component Start

If you prefer to start components individually:

### Terminal 1 - Rust Backend
```bash
cd rust
cargo run --release
```

### Terminal 2 - Go Networking
```bash
go run cmd/main.go
```

### Terminal 3 - Python ML Layer
```bash
python3 python/main.py
```

### Terminal 4 - Frontend
```bash
open test_frontend.html
```

## Troubleshooting

### Port Already in Use
```bash
# Check what's using port 9000 or 8080
lsof -i :9000
lsof -i :8080

# Kill the process
kill -9 <PID>
```

### Rust Build Fails
```bash
# Update Rust
rustup update

# Clean and rebuild
cd rust
cargo clean
cargo build --release
```

### Python Dependencies Missing
```bash
# Create virtual environment
python3 -m venv venv
source venv/bin/activate

# Install dependencies
pip install -r requirements.txt
```

### Go Build Fails
```bash
# Update dependencies
go mod tidy
go mod download

# Rebuild
go build -o bin/omnyxnet-go cmd/main.go
```

## System Requirements

### Minimum
- Rust 1.70+
- Go 1.21+
- Python 3.9+
- 4GB RAM
- 2 CPU cores

### Recommended
- Rust 1.75+
- Go 1.22+
- Python 3.11+
- 8GB RAM
- 4+ CPU cores
- GPU (for AI model training)

## Key Endpoints

- **Rust IPC Server**: `127.0.0.1:9000`
- **WebSocket Bridge**: `127.0.0.1:8080`
- **Frontend**: `test_frontend.html` (file://)

## Log Files

After starting the system, check logs:

```bash
# View all logs
tail -f logs/rust.log logs/go.log logs/python.log

# View specific component
tail -f logs/rust.log
tail -f logs/go.log
tail -f logs/python.log
```

## Stop the System

Press `Ctrl+C` in the terminal where you ran `start_complete_system.sh`

Or manually:
```bash
# Find processes
ps aux | grep omnyxnet

# Kill them
kill <PID>
```

## What's Running?

### Rust Backend
- Ghost Protocol (RAM-only memory)
- Encryption Engine (3 modes)
- IPC Server (JSON-RPC)
- WebSocket Bridge (frontend communication)

### Go Networking
- libp2p P2P networking
- DHT and mDNS discovery
- Peer connection management
- Receptor objects for monitoring

### Python ML Layer
- BitNet Translation (10 languages)
- Emotion Analyzer (10 emotions)
- Digital Twin (personalized AI)
- Dream Map (3D visualization)
- Peer pool management

### Frontend
- WebSocket client
- Real-time metrics display
- 3D Dream Map with Three.js
- Message history
- Encryption controls

## Next Steps

1. **Explore the Frontend**
   - Switch between tabs (Metrics, Dream Map, Messages)
   - Try different encryption modes
   - Send test messages

2. **Train AI Models**
   - Download audio samples
   - Train translation, emotion, and digital twin models
   - Test with your own data

3. **Read Documentation**
   - `README_NEW.md` - Complete overview
   - `TRAIN_AI_MODELS.md` - Training guide
   - `COMPLETE_IMPLEMENTATION_STATUS.md` - Feature list

4. **Customize**
   - Modify encryption modes
   - Adjust peer count targets
   - Configure network settings

## Support

For issues or questions:
1. Check logs in `logs/` directory
2. Review documentation in project root
3. Run test suites to verify functionality
4. Check system requirements

## Quick Commands Reference

```bash
# Start everything
./start_complete_system.sh

# Test Dream Map
python3 test_dream_map.py

# Test AI features
python3 test_ai_features.py

# Train models
python3 python/ml/train_models.py

# Build Rust
cd rust && cargo build --release

# Build Go
go build -o bin/omnyxnet-go cmd/main.go

# View logs
tail -f logs/*.log

# Clean build
cd rust && cargo clean
rm -rf bin/
```

## Success Indicators

✅ System is working if you see:
- "All components running!" message
- Frontend connects successfully
- Metrics update in real-time
- Dream Map renders in 3D
- No errors in log files

---

**Ready to go!** 🚀

For detailed information, see `README_NEW.md`

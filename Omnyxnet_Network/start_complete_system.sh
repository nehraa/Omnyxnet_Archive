#!/bin/bash
# Complete System Startup Script
# Starts Rust backend, Go networking, Python ML layer with AI features

set -e

echo "=========================================="
echo "OmnyxNet Complete System Startup"
echo "=========================================="

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Check if running from correct directory
if [ ! -f "rust/Cargo.toml" ]; then
    echo -e "${RED}Error: Must run from Omnyxnet_Network directory${NC}"
    exit 1
fi

# Create logs directory
mkdir -p logs

echo ""
echo "Step 1: Building Rust backend..."
cd rust
cargo build --release
if [ $? -ne 0 ]; then
    echo -e "${RED}Failed to build Rust backend${NC}"
    exit 1
fi
echo -e "${GREEN}✓ Rust backend built successfully${NC}"
cd ..

echo ""
echo "Step 2: Building Go networking layer..."
go build -o bin/omnyxnet-go cmd/main.go
if [ $? -ne 0 ]; then
    echo -e "${RED}Failed to build Go networking layer${NC}"
    exit 1
fi
echo -e "${GREEN}✓ Go networking layer built successfully${NC}"

echo ""
echo "Step 3: Setting up Python environment..."
if [ ! -d "venv" ]; then
    python3 -m venv venv
fi
source venv/bin/activate
pip install -q -r requirements.txt
echo -e "${GREEN}✓ Python environment ready${NC}"

echo ""
echo "=========================================="
echo "Starting Components"
echo "=========================================="

# Function to cleanup on exit
cleanup() {
    echo ""
    echo "Shutting down components..."
    kill $RUST_PID $GO_PID $PYTHON_PID 2>/dev/null
    wait $RUST_PID $GO_PID $PYTHON_PID 2>/dev/null
    echo "Shutdown complete"
    exit 0
}

trap cleanup SIGINT SIGTERM

echo ""
echo "Starting Rust backend (IPC: 9000, WebSocket: 8080)..."
./rust/target/release/omnyxnet-core > logs/rust.log 2>&1 &
RUST_PID=$!
sleep 2

if ! ps -p $RUST_PID > /dev/null; then
    echo -e "${RED}Failed to start Rust backend${NC}"
    cat logs/rust.log
    exit 1
fi
echo -e "${GREEN}✓ Rust backend started (PID: $RUST_PID)${NC}"

echo ""
echo "Starting Go networking layer..."
./bin/omnyxnet-go > logs/go.log 2>&1 &
GO_PID=$!
sleep 2

if ! ps -p $GO_PID > /dev/null; then
    echo -e "${RED}Failed to start Go networking layer${NC}"
    cat logs/go.log
    exit 1
fi
echo -e "${GREEN}✓ Go networking layer started (PID: $GO_PID)${NC}"

echo ""
echo "Starting Python ML layer with AI features..."
python3 python/main.py > logs/python.log 2>&1 &
PYTHON_PID=$!
sleep 2

if ! ps -p $PYTHON_PID > /dev/null; then
    echo -e "${RED}Failed to start Python ML layer${NC}"
    cat logs/python.log
    exit 1
fi
echo -e "${GREEN}✓ Python ML layer started (PID: $PYTHON_PID)${NC}"

echo ""
echo "=========================================="
echo "System Status"
echo "=========================================="
echo -e "${GREEN}All components running!${NC}"
echo ""
echo "Components:"
echo "  • Rust Backend (PID: $RUST_PID)"
echo "    - IPC Server: 127.0.0.1:9000"
echo "    - WebSocket: 127.0.0.1:8080"
echo "  • Go Networking (PID: $GO_PID)"
echo "    - P2P Network: libp2p"
echo "    - Encryption: Warrior mode"
echo "  • Python ML Layer (PID: $PYTHON_PID)"
echo "    - Translation: 10 languages"
echo "    - Emotion Analysis: 10 emotions"
echo "    - Digital Twin: Personalized AI"
echo ""
echo "Test Frontend:"
echo "  • Open: test_frontend.html in your browser"
echo "  • Or run: open test_frontend.html"
echo ""
echo "Logs:"
echo "  • Rust: logs/rust.log"
echo "  • Go: logs/go.log"
echo "  • Python: logs/python.log"
echo ""
echo "Press Ctrl+C to stop all components"
echo "=========================================="

# Try to open test frontend in browser
if command -v open &> /dev/null; then
    echo ""
    echo "Opening test frontend in browser..."
    open test_frontend.html &
elif command -v xdg-open &> /dev/null; then
    echo ""
    echo "Opening test frontend in browser..."
    xdg-open test_frontend.html &
else
    echo ""
    echo "Please open test_frontend.html manually in your browser"
fi

# Monitor logs
tail -f logs/rust.log logs/go.log logs/python.log &
TAIL_PID=$!

# Wait for interrupt
wait $RUST_PID $GO_PID $PYTHON_PID

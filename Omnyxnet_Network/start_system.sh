#!/bin/bash

# Start OmnyxNet System (Go + Python)
# This script starts both the Go networking layer and Python ML layer

set -e

echo "Starting OmnyxNet System..."

# Colors for output
GREEN='\033[0;32m'
BLUE='\033[0;34m'
RED='\033[0;31m'
NC='\033[0m' # No Color

# Cleanup function
cleanup() {
    echo -e "\n${RED}Shutting down...${NC}"
    kill $(jobs -p) 2>/dev/null || true
    rm -f /tmp/omnyxnet_ml.sock /tmp/omnyxnet_go.sock 2>/dev/null || true
    exit 0
}

trap cleanup SIGINT SIGTERM

# Clean up old sockets
rm -f /tmp/omnyxnet_ml.sock /tmp/omnyxnet_go.sock

# Check if Python virtual environment exists
if [ ! -d "venv" ]; then
    echo -e "${BLUE}Creating Python virtual environment...${NC}"
    python3 -m venv venv
    source venv/bin/activate
    pip install -r requirements.txt
else
    source venv/bin/activate
fi

# Build Go binary if needed
if [ ! -f "bin/omnyxnet" ] || [ "cmd/main.go" -nt "bin/omnyxnet" ]; then
    echo -e "${BLUE}Building Go networking layer...${NC}"
    go build -o bin/omnyxnet ./cmd/main.go
fi

# Start Python ML layer in background
echo -e "${GREEN}Starting Python ML layer...${NC}"
python python/main.py > logs/ml_layer.log 2>&1 &
ML_PID=$!
echo "Python ML layer started (PID: $ML_PID)"

# Wait a bit for Python to start listening
sleep 2

# Start Go networking layer in background
echo -e "${GREEN}Starting Go networking layer...${NC}"
./bin/omnyxnet > logs/go_layer.log 2>&1 &
GO_PID=$!
echo "Go networking layer started (PID: $GO_PID)"

echo -e "${GREEN}System started successfully!${NC}"
echo ""
echo "Logs:"
echo "  - Go layer: logs/go_layer.log"
echo "  - ML layer: logs/ml_layer.log"
echo ""
echo "Press Ctrl+C to stop"

# Wait for both processes
wait

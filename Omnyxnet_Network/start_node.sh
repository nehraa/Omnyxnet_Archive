#!/bin/bash

# Configuration
export GO_LAYER_ADDR="unix:///tmp/omnyxnet_go.sock"
export ML_LAYER_ADDR="unix:///tmp/omnyxnet_ml.sock"
export SHARED_MEMORY_PATH="/tmp/omnyxnet_shm"
export TARGET_PEER_COUNT=20
export ENABLE_MDNS=true
export PYTHONPATH=$(pwd)/python

# Cleanup function
cleanup() {
    echo "Stopping nodes..."
    kill $PYTHON_PID 2>/dev/null
    kill $GO_PID 2>/dev/null
    rm -f $GO_LAYER_ADDR_PATH $ML_LAYER_ADDR_PATH $SHARED_MEMORY_PATH
    exit 0
}

# Trap signals
trap cleanup SIGINT SIGTERM

echo "Starting Omnyxnet P2P Node with ML Intelligence..."

# 1. Start Python ML Layer
echo "Starting Python ML Layer..."
python3 python/main.py > ml_layer.log 2>&1 &
PYTHON_PID=$!
echo "Python ML Layer started (PID: $PYTHON_PID). Logs: ml_layer.log"

# Wait for ML layer to initialize socket
sleep 2

# 2. Start Go P2P Layer
echo "Starting Go P2P Layer..."
go run cmd/main.go > go_layer.log 2>&1 &
GO_PID=$!
echo "Go P2P Layer started (PID: $GO_PID). Logs: go_layer.log"

echo "Node is running. Press Ctrl+C to stop."

# Wait for processes
wait $GO_PID $PYTHON_PID

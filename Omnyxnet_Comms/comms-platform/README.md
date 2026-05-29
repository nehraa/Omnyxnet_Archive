# OmnyxNet Communications Platform

A production-ready P2P communication platform built on the Omnyxnet_Network library.

## Project Structure

```
comms-platform/
├── go/                    # Go networking wrapper
│   ├── main.go           # Main application
│   └── pkg/network/      # Network wrapper for Omnyxnet_Network
├── python/               # Python AI/ML module
└── schema/              # Cap'n Proto schemas
```

## How to Pass Messages to Omnyxnet_Network

The system provides two ways to send data through the Omnyxnet_Network library:

### 1. Regular Send (SendBytes) - For Small Data

Use `SendBytes` when you have data in a byte slice and want to send it to a peer:

```go
// Create context
ctx := context.Background()

// Your data to send
data := []byte("Hello, peer!")

// Define callback for completion notification
callback := func(peerID peer.ID, err error) {
    if err != nil {
        fmt.Printf("Send failed: %v\n", err)
    } else {
        fmt.Printf("Sent to %s successfully\n", peerID)
    }
}

// Send the data
err := network.SendBytes(ctx, peerID, data, callback)
```

### 2. Zero-Copy Send (SendByAddress) - For Large Data (Recommended)

Use `SendByAddress` for zero-copy transmission - ideal for Ghost Protocol RAM buffers:

```go
// For zero-copy, write data to shared memory first
// then use the offset as the address

// Write to shared memory at offset 0
offset := uintptr(0)  // offset in shared memory
size := len(data)

// Define callback
callback := func(peerID peer.ID, err error) {
    // Handle completion
}

// Send by address (zero-copy)
err := network.SendByAddress(ctx, peerID, offset, size, callback)
```

### 3. Sending to Multiple Peers

```go
// Send to multiple peers
peerIDs := []peer.ID{peerID1, peerID2, peerID3}

// Using SendBytesToMultiple
err := network.SendBytesToMultiple(ctx, peerIDs, data, callback)

// Or using SendToMultiple for zero-copy
err := network.SendToMultiple(ctx, peerIDs, offset, size, callback)
```

### 4. Receiving Messages

```go
// Set up receiver callback
receiveCallback := func(peerID peer.ID, data []byte) {
    fmt.Printf("Received %d bytes from %s\n", len(data), peerID)
    // Process the data
}

// Start the receiver
err := network.StartMultiPeerReceiver(receiveCallback)
```

## Building and Running

### Prerequisites

- Go 1.21+
- Python 3.10+ (for ML layer)

### Build the Platform

```bash
cd comms-platform/go
go build -o omnyxnet-comms .
```

### Run the Platform

```bash
./omnyxnet-comms
```

### Run with Python ML Layer

```bash
# Terminal 1: Start Go P2P layer
cd Omnyxnet_Network
./bin/omnyxnet

# Terminal 2: Start Python ML layer
cd Omnyxnet_Network
./venv/bin/python python/main.py
```

## Configuration

The platform can be configured via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| TARGET_PEER_COUNT | 20 | Number of peers to maintain |
| ENABLE_MDNS | true | Enable mDNS discovery |
| ENABLE_LEGACY_TCP_FALLBACK | false | Allow non-QUIC addresses |
| SHARED_MEMORY_PATH | /tmp/omnyxnet_shm | Path for shared memory |
| ML_LAYER_ADDR | /tmp/omnyxnet_ml.sock | Unix socket for ML metrics |
| GO_LAYER_ADDR | /tmp/omnyxnet_go.sock | Unix socket for Go control |

## API Reference

### NetworkHandle Interface

```go
type NetworkHandle interface {
    // Connection management
    Connect(ctx context.Context, addr string) error
    Disconnect(ctx context.Context, peerID peer.ID) error
    GetPeers() []PeerInfo
    GetPeerInfo(peerID peer.ID) (PeerInfo, error)
    
    // Data transmission - zero-copy
    SendByAddress(ctx context.Context, peerID peer.ID, addr uintptr, size int, callback SendCallback) error
    SendToMultiple(ctx context.Context, peerIDs []peer.ID, addr uintptr, size int, callback SendCallback) error
    
    // Data transmission - with copy
    SendBytes(ctx context.Context, peerID peer.ID, data []byte, callback SendCallback) error
    SendBytesToMultiple(ctx context.Context, peerIDs []peer.ID, data []byte, callback SendCallback) error
    
    // Receiving
    StartMultiPeerReceiver(callback ReceiveCallback) error
    
    // Discovery
    StartDiscovery(ctx context.Context) error
    
    // Lifecycle
    Shutdown(ctx context.Context) error
    Host() host.Host
}
```

## Example: Complete Message Flow

```go
package main

import (
    "context"
    "fmt"
    
    "github.com/omnyxnet/comms/pkg/network"
    "github.com/libp2p/go-libp2p/core/peer"
)

func main() {
    // Load configuration
    cfg := network.LoadFromEnv()
    cfg.TargetPeerCount = 10
    
    // Initialize network
    netHandle, err := network.Initialize(cfg)
    if err != nil {
        panic(err)
    }
    
    ctx := context.Background()
    
    // Start receiving messages
    netHandle.StartMultiPeerReceiver(func(p peer.ID, data []byte) {
        fmt.Printf("Received from %s: %s\n", p, string(data))
    })
    
    // Connect to a peer
    peerAddr := "/ip4/127.0.0.1/udp/5001/quic-v1/p2p/QmPeerID..."
    if err := netHandle.Connect(ctx, peerAddr); err != nil {
        fmt.Printf("Failed to connect: %v\n", err)
        return
    }
    
    // Send a message (regular copy)
    message := []byte("Hello, World!")
    callback := func(p peer.ID, err error) {
        if err != nil {
            fmt.Printf("Error: %v\n", err)
        } else {
            fmt.Println("Message sent successfully!")
        }
    }
    netHandle.SendBytes(ctx, peerID, message, callback)
    
    // Or use zero-copy (for large data in shared memory):
    // offset := uintptr(0)  // where data is in shared memory
    // netHandle.SendByAddress(ctx, peerID, offset, len(message), callback)
    
    // Wait for messages
    select {}
}
```

## Performance Characteristics

- **Zero-copy send**: ~50μs per MB (recommended for large messages)
- **Regular send**: ~150μs per MB (for small messages)
- **Latency (local)**: <1ms
- **Latency (internet)**: 20-100ms

## Testing

```bash
# Run Go tests
cd comms-platform/go
go test ./...

# Run Python tests
cd Omnyxnet_Network
./venv/bin/python -m pytest tests/python -v
```

## License

MIT License

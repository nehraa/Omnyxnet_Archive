# Design Document: OmnyxNet Communications Platform

## Overview

The OmnyxNet Communications Platform is a privacy-first, RAM-only P2P communication system that combines military-grade encryption options with gamified social experiences and on-device AI capabilities. The platform is built on a multi-language architecture where each subsystem uses the most appropriate programming language, with inter-process communication handled via Cap'n Proto.

### Core Design Principles

1. **Privacy by Architecture**: All communication data exists only in volatile memory (RAM). No persistent storage of messages, voice, or video.
2. **Zero-Trust Networking**: Direct P2P connections using the Omnyxnet_Network library with optional end-to-end encryption.
3. **On-Device AI**: All AI inference runs locally using BitNet 1-bit LLM models optimized for mobile NPUs.
4. **Language-Optimal Design**: Use Rust for file operations and system-level code, Python for AI/ML, and other languages as appropriate, with Cap'n Proto IPC.
5. **Compression by Default**: All data is compressed before transmission to optimize bandwidth.
6. **Mobile-First**: Optimized for iOS and Android with efficient battery and memory usage.

### Technology Stack

**Backend Core (Rust)**
- File operations and persistent storage (Relics, models)
- RAM management and Ghost Protocol enforcement
- Encryption layer (Fortress: asymmetric, Warrior: symmetric, Berserker: none)
- Entropy collection from hardware sensors
- Cap'n Proto IPC server
- Shared memory management for high-bandwidth data

**AI/ML Module (Python)**
- BitNet 1.58-bit model training and inference
- Translation, emotion analysis, Digital Twin
- Vibe profile generation
- NPU/GPU acceleration via PyTorch/ONNX
- Cap'n Proto IPC client

**Networking Layer (Go)**
- Omnyxnet_Network library integration for P2P connections
- Data compression (zstd, Opus, H.265)
- Mesh networking via Bluetooth/Wi-Fi Direct
- NAT traversal and connection management
- ML-driven peer management via Cap'n Proto
- Cap'n Proto IPC for Go-Python and Go-Rust communication

**Frontend (Platform-Specific)**
- iOS: Swift/SwiftUI
- Android: Kotlin/Jetpack Compose
- 3D visualization (Dream Map, Vibe Nebula)
- Haptic feedback integration
- Camera/sensor access
- Cap'n Proto IPC client

**IPC Layer**
- Cap'n Proto for all cross-language communication
- Shared memory for high-bandwidth data (video frames, audio buffers)
- Message queues for asynchronous operations
- Error handling across language boundaries

## Architecture

### High-Level System Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                      Frontend Layer                              │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐          │
│  │   UI/UX      │  │  3D Render   │  │   Sensors    │          │
│  │  (Swift/     │  │   Engine     │  │  (Camera,    │          │
│  │   Kotlin)    │  │              │  │   Haptics)   │          │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘          │
│         │                 │                 │                    │
│         └─────────────────┴─────────────────┘                    │
│                           │                                      │
│                    Cap'n Proto IPC                               │
│                           │                                      │
├───────────────────────────┼──────────────────────────────────────┤
│                           │                                      │
│                    ┌──────▼───────┐                              │
│                    │  IPC Router  │                              │
│                    │  (Cap'n      │                              │
│                    │   Proto)     │                              │
│                    └──┬────┬────┬─┘                              │
│                       │    │    │                                │
│         ┌─────────────┘    │    └─────────────┐                 │
│         │                  │                  │                 │
│  ┌──────▼───────┐   ┌──────▼───────┐   ┌──────▼───────┐        │
│  │   Backend    │   │   AI/ML      │   │  Networking  │        │
│  │   Core       │◄──┤   Module     │◄──┤   Module     │        │
│  │   (Rust)     │   │   (Python)   │   │   (Go)       │        │
│  │              │   │              │   │              │        │
│  │ • Ghost      │   │ • BitNet     │   │ • Omnyxnet   │        │
│  │   Protocol   │   │   1.58-bit   │   │   Network    │        │
│  │ • Encryption │   │ • Translation│   │ • Compress   │        │
│  │ • File Ops   │   │ • Emotion    │   │ • Mesh Net   │        │
│  │ • Entropy    │   │ • Dig Twin   │   │ • ML Control │        │
│  │ • Shared Mem │   │ • NPU Accel  │   │ • Receptors  │        │
│  └──────────────┘   └──────────────┘   └──────────────┘        │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘

Module Communication Patterns:
Frontend (Swift/Kotlin) ←Cap'n Proto→ Backend Core (Rust)
Backend Core (Rust) ←Cap'n Proto→ AI Module (Python)
Backend Core (Rust) ←Cap'n Proto→ Networking (Go)
AI Module (Python) ←Cap'n Proto→ Networking (Go) [ML peer mgmt]
Backend Core (Rust) ←Shared Memory→ All Modules [video/audio]
```

### Data Flow Architecture

**Message Send Flow:**
```
User Input → Frontend → IPC → Backend (Encrypt) → IPC → Networking (Compress) → Omnyxnet Send → P2P
```

**Message Receive Flow:**
```
P2P → Omnyxnet Receive → Networking (Decompress) → IPC → Backend (Decrypt) → IPC → Frontend → Display
```

**AI Translation Flow:**
```
Audio Input → Frontend → Shared Memory → AI Module (BitNet Translate) → Shared Memory → Frontend → Audio Output
```

**Zero-Copy Send Flow (Optimized):**
```
Ghost Buffer (RAM) → Get Memory Address → Networking (SendByAddress) → Omnyxnet → P2P
```

**ML-Driven Peer Management Flow:**
```
Networking (Receptor Metrics) → IPC → AI Module (Analyze) → IPC → Networking (OnConnectPeer/OnDisconnectPeer)
```

### RAM-Only Ghost Protocol

The Ghost Protocol ensures that all communication data exists only in volatile memory:

**Memory Allocation Strategy:**
- Use `mlock()` on Unix/Linux to prevent swapping to disk
- Use `VirtualLock()` on Windows for the same purpose
- Allocate communication buffers from a dedicated memory pool
- Tag all communication memory with a special marker for tracking

**Memory Wiping:**
- On app closure: Overwrite all communication memory with random bytes (3-pass)
- On Dimension purge: Immediate overwrite of session-specific memory
- On Burn command: Coordinated overwrite on both devices

**Rust Implementation Pattern:**
```rust
struct GhostBuffer {
    data: Vec<u8>,
    locked: bool,
}

impl GhostBuffer {
    fn new(size: usize) -> Self {
        let mut buf = vec![0u8; size];
        // Lock memory to prevent swapping
        unsafe { mlock(buf.as_ptr(), size) };
        GhostBuffer { data: buf, locked: true }
    }
}

impl Drop for GhostBuffer {
    fn drop(&mut self) {
        // Secure wipe before deallocation
        secure_wipe(&mut self.data);
        unsafe { munlock(self.data.as_ptr(), self.data.len()) };
    }
}

fn secure_wipe(data: &mut [u8]) {
    use rand::RngCore;
    let mut rng = rand::thread_rng();
    // 3-pass overwrite
    for _ in 0..3 {
        rng.fill_bytes(data);
    }
}
```

## Components and Interfaces

### 1. Backend Core Module (Rust)

**Responsibilities:**
- Ghost Protocol enforcement
- Encryption/decryption
- File operations (Relics, models)
- Entropy collection
- Cap'n Proto IPC server

**Key Components:**

**GhostMemoryManager**
- Manages RAM-only buffers for all communication data
- Tracks all allocated communication memory
- Implements secure wiping on deallocation
- Prevents swapping to disk

**EncryptionEngine**
- Implements three encryption modes: Fortress (asymmetric), Warrior (symmetric), Berserker (none)
- Key generation using hardware entropy
- Integration with Omnyxnet_Network for encrypted transmission

**EntropyCollector**
- Collects entropy from microphone (ambient noise)
- Collects entropy from camera sensor noise
- Collects entropy from accelerometer jitter
- Feeds entropy pool for key generation

**FileOperationsManager**
- Handles Relic storage/retrieval
- Manages AI model file loading
- Implements secure deletion for Ghost Identity deliquescence
- Validates file integrity

**Cap'n Proto Interfaces:**
```capnp
interface BackendCore {
    allocateGhostBuffer @0 (size :UInt64) -> (bufferId :UInt64);
    freeGhostBuffer @1 (bufferId :UInt64);
    purgeAllBuffers @2 ();
    
    encryptData @3 (data :Data, mode :EncryptionMode) -> (encrypted :Data);
    decryptData @4 (encrypted :Data) -> (data :Data);
    
    generateKey @5 (mode :EncryptionMode) -> (key :Data);
    collectEntropy @6 (source :EntropySource) -> (entropy :Data);
    
    storeRelic @7 (relic :RelicData) -> (success :Bool);
    loadRelic @8 (relicId :Text) -> (relic :RelicData);
    
    loadAIModel @9 (modelPath :Text) -> (modelData :Data);
}

enum EncryptionMode {
    fortress @0;
    warrior @1;
    berserker @2;
}

enum EntropySource {
    microphone @0;
    camera @1;
    accelerometer @2;
}
```

### 2. AI/ML Module (Python)

**Responsibilities:**
- BitNet model inference
- Real-time translation
- Emotion analysis
- Digital Twin training and inference
- Vibe profile generation

**Key Components:**

**BitNetInferenceEngine**
- Loads and manages BitNet 1-bit LLM models
- Handles NPU/GPU acceleration
- Provides inference APIs for all AI features

**TranslationService**
- Language detection
- Real-time speech translation
- Voice characteristic preservation
- Prosody matching

**EmotionAnalyzer**
- Analyzes speech for emotional content
- Generates emotion vectors for soundscape generation
- Tracks conversation sentiment for Dream Map

**DigitalTwinEngine**
- Trains personalized language model from user conversations
- Generates responses in user's style
- Provides offline proxy functionality

**VibeProfileGenerator**
- Generates semantic embeddings from user preferences
- Creates Taste_Profile vectors
- Computes similarity metrics for matching

**Cap'n Proto Interfaces:**
```capnp
interface AIModule {
    loadModel @0 (modelType :ModelType, modelData :Data) -> (success :Bool);
    
    translate @1 (audio :Data, sourceLang :Text, targetLang :Text) 
        -> (translatedAudio :Data, translatedText :Text);
    
    analyzeEmotion @2 (audio :Data) -> (emotionVector :List(Float32));
    
    trainDigitalTwin @3 (conversationData :Data) -> (progress :Float32);
    digitalTwinRespond @4 (message :Text) -> (response :Text);
    
    generateVibeProfile @5 (userData :UserData) -> (profileVector :List(Float32));
    computeVibeSimilarity @6 (profile1 :List(Float32), profile2 :List(Float32)) 
        -> (similarity :Float32);
}

enum ModelType {
    translation @0;
    emotion @1;
    digitalTwin @2;
    vibeProfile @3;
}
```

**BitNet Model Architecture:**

BitNet uses 1.58-bit ternary quantization for weights {-1, 0, +1} while maintaining 8-bit precision for activations. This provides significant memory and computation savings while maintaining competitive accuracy.

**Architecture Details:**
- **Weight Quantization**: 1.58-bit ternary weights {-1, 0, +1}
- **Activation Quantization**: 8-bit integer activations
- **Inference Performance**: <500ms on mobile NPU, <2s on CPU fallback
- **Memory Footprint**: <1GB RAM during inference

```python
import torch
import torch.nn as nn

class BitNetLayer(nn.Module):
    """
    BitNet layer with 1.58-bit ternary weights and 8-bit activations
    """
    def __init__(self, in_features, out_features):
        super().__init__()
        # Weights stored as ternary {-1, 0, +1}
        # Using float for storage but constrained to {-1, 0, 1}
        self.weights = nn.Parameter(
            torch.randint(-1, 2, (out_features, in_features)).float()
        )
        # Scale factors for each output feature
        self.scales = nn.Parameter(torch.ones(out_features))
        
    def quantize_weights(self):
        """Quantize weights to ternary {-1, 0, +1}"""
        with torch.no_grad():
            # Threshold-based ternary quantization
            threshold = 0.5 * self.weights.abs().mean()
            quantized = torch.zeros_like(self.weights)
            quantized[self.weights > threshold] = 1.0
            quantized[self.weights < -threshold] = -1.0
            self.weights.copy_(quantized)
    
    def forward(self, x):
        # Quantize activations to 8-bit integers
        x_quant = self.quantize_activation(x, bits=8)
        
        # Matrix multiply with ternary weights
        # This is highly efficient as weights are only {-1, 0, 1}
        output = torch.matmul(x_quant, self.weights.T)
        
        # Scale output
        return output * self.scales.unsqueeze(0)
    
    @staticmethod
    def quantize_activation(x, bits=8):
        """Quantize activations to specified bit width"""
        # Compute quantization scale
        x_min, x_max = x.min(), x.max()
        scale = (2 ** bits - 1) / (x_max - x_min + 1e-8)
        
        # Quantize and dequantize
        x_quant = torch.round((x - x_min) * scale)
        x_dequant = x_quant / scale + x_min
        
        return x_dequant


class BitNetTransformer(nn.Module):
    """
    Complete BitNet transformer for translation/emotion/twin models
    """
    def __init__(self, vocab_size, d_model, n_heads, n_layers):
        super().__init__()
        self.embedding = nn.Embedding(vocab_size, d_model)
        self.layers = nn.ModuleList([
            BitNetTransformerLayer(d_model, n_heads)
            for _ in range(n_layers)
        ])
        self.output = BitNetLayer(d_model, vocab_size)
        
    def forward(self, x):
        x = self.embedding(x)
        for layer in self.layers:
            x = layer(x)
        return self.output(x)
    
    def quantize_all_weights(self):
        """Quantize all BitNet layers to ternary"""
        for module in self.modules():
            if isinstance(module, BitNetLayer):
                module.quantize_weights()


class BitNetTransformerLayer(nn.Module):
    """Single transformer layer with BitNet"""
    def __init__(self, d_model, n_heads):
        super().__init__()
        self.attention = BitNetMultiHeadAttention(d_model, n_heads)
        self.ffn = nn.Sequential(
            BitNetLayer(d_model, 4 * d_model),
            nn.ReLU(),
            BitNetLayer(4 * d_model, d_model)
        )
        self.norm1 = nn.LayerNorm(d_model)
        self.norm2 = nn.LayerNorm(d_model)
        
    def forward(self, x):
        # Self-attention with residual
        x = x + self.attention(self.norm1(x))
        # FFN with residual
        x = x + self.ffn(self.norm2(x))
        return x


class BitNetMultiHeadAttention(nn.Module):
    """Multi-head attention using BitNet layers"""
    def __init__(self, d_model, n_heads):
        super().__init__()
        self.n_heads = n_heads
        self.d_k = d_model // n_heads
        
        self.q_proj = BitNetLayer(d_model, d_model)
        self.k_proj = BitNetLayer(d_model, d_model)
        self.v_proj = BitNetLayer(d_model, d_model)
        self.out_proj = BitNetLayer(d_model, d_model)
        
    def forward(self, x):
        batch_size, seq_len, d_model = x.shape
        
        # Project to Q, K, V
        q = self.q_proj(x).view(batch_size, seq_len, self.n_heads, self.d_k)
        k = self.k_proj(x).view(batch_size, seq_len, self.n_heads, self.d_k)
        v = self.v_proj(x).view(batch_size, seq_len, self.n_heads, self.d_k)
        
        # Transpose for attention computation
        q = q.transpose(1, 2)  # (batch, heads, seq, d_k)
        k = k.transpose(1, 2)
        v = v.transpose(1, 2)
        
        # Scaled dot-product attention
        scores = torch.matmul(q, k.transpose(-2, -1)) / (self.d_k ** 0.5)
        attn = torch.softmax(scores, dim=-1)
        out = torch.matmul(attn, v)
        
        # Concatenate heads and project
        out = out.transpose(1, 2).contiguous().view(batch_size, seq_len, d_model)
        return self.out_proj(out)
```

**Training Pipeline:**

```python
def train_bitnet_model(model, train_loader, epochs=10):
    """
    Quantization-aware training for BitNet models
    """
    optimizer = torch.optim.AdamW(model.parameters(), lr=1e-4)
    criterion = nn.CrossEntropyLoss()
    
    for epoch in range(epochs):
        for batch in train_loader:
            inputs, targets = batch
            
            # Forward pass
            outputs = model(inputs)
            loss = criterion(outputs, targets)
            
            # Backward pass
            optimizer.zero_grad()
            loss.backward()
            optimizer.step()
            
            # Quantize weights after each update
            model.quantize_all_weights()
        
        print(f"Epoch {epoch}: Loss = {loss.item()}")
    
    return model


def export_for_mobile(model, output_path):
    """
    Export BitNet model for mobile deployment
    """
    # Ensure all weights are quantized
    model.quantize_all_weights()
    model.eval()
    
    # Convert to TorchScript for mobile
    scripted = torch.jit.script(model)
    
    # Optimize for mobile
    from torch.utils.mobile_optimizer import optimize_for_mobile
    optimized = optimize_for_mobile(scripted)
    
    # Save
    optimized._save_for_lite_interpreter(output_path)
    
    print(f"Model exported to {output_path}")
    print(f"Model size: {os.path.getsize(output_path) / 1024 / 1024:.2f} MB")
```

**Model Sizes (Target):**
- **Translation Model**: ~300MB (multilingual speech-to-speech with prosody)
- **Emotion Analysis**: ~100MB (real-time emotion detection from speech)
- **Digital Twin**: ~200MB (personalized language model)
- **Vibe Profile**: ~50MB (semantic embedding generation)

**NPU Acceleration:**

```python
import coremltools as ct

def convert_to_coreml_for_npu(model, output_path):
    """
    Convert BitNet model to Core ML for iOS NPU acceleration
    """
    # Trace the model
    example_input = torch.randint(0, 1000, (1, 128))
    traced_model = torch.jit.trace(model, example_input)
    
    # Convert to Core ML
    mlmodel = ct.convert(
        traced_model,
        inputs=[ct.TensorType(shape=(1, 128))],
        compute_units=ct.ComputeUnit.ALL  # Use NPU when available
    )
    
    # Save
    mlmodel.save(output_path)
    print(f"Core ML model saved to {output_path}")
```

### 3. Networking Module

**Responsibilities:**
- P2P connection management via Omnyxnet_Network
- Data compression/decompression
- Mesh networking (Bluetooth/Wi-Fi Direct)
- NAT traversal
- ML-driven peer management

**Key Components:**

**P2PConnectionManager**
- Wraps Omnyxnet_Network library
- Manages peer discovery and connection establishment
- Handles connection migration
- Integrates with encryption layer

**CompressionEngine**
- Lossless compression for text/metadata (zstd)
- Lossy compression for audio (Opus codec)
- Lossy compression for video (H.265/HEVC)
- Adaptive quality based on bandwidth

**MeshNetworkManager**
- Bluetooth Low Energy for peer discovery
- Wi-Fi Direct for high-bandwidth connections
- Multi-hop routing with TTL limits
- Mesh topology management

**Omnyxnet_Network Integration Details:**

The Omnyxnet_Network library provides a comprehensive P2P networking stack with the following API patterns:

**Initialization and Connection Management:**
```go
// Initialize the network with configuration
handle, err := omnyxnet.Initialize(cfg)
if err != nil {
    return fmt.Errorf("network init failed: %w", err)
}

// Connect to a peer
ctx := context.Background()
err = omnyxnet.Connect(ctx, "peer-address")

// Disconnect from a peer
err = omnyxnet.Disconnect(ctx, peerID)
```

**Data Transmission - Two Patterns:**

1. **Zero-Copy Pattern (Optimal for Ghost Protocol RAM buffers):**
```go
// Send data by memory address (zero-copy)
// This is ideal for Ghost Protocol buffers that are already in RAM
callback := func(success bool, err error) {
    if !success {
        log.Printf("Send failed: %v", err)
    }
}

// Single peer
err = omnyxnet.SendByAddress(ctx, peerID, bufferAddr, bufferSize, callback)

// Multiple peers
err = omnyxnet.SendToMultiple(ctx, peerIDs, bufferAddr, bufferSize, callback)
```

2. **Direct Byte Slice Pattern (With Copy):**
```go
// Send data as byte slice (involves copy)
// Use when data is not in a Ghost Protocol buffer
data := []byte("message content")

// Single peer
err = omnyxnet.SendBytes(ctx, peerID, data, callback)

// Multiple peers
err = omnyxnet.SendBytesToMultiple(ctx, peerIDs, data, callback)
```

**Data Reception:**
```go
// Start multi-peer receiver with callback
receiveCallback := func(peerID peer.ID, data []byte) {
    // Process received data
    processIncomingData(peerID, data)
}

err = omnyxnet.StartMultiPeerReceiver(receiveCallback)
```

**ML Layer Control Handlers:**

The Omnyxnet_Network library provides control handlers that allow the ML layer (Python) to manage peer connections:

```go
// ML layer requests connection to a peer
err = omnyxnet.OnConnectPeer(peerAddress)

// ML layer requests disconnection from a peer
err = omnyxnet.OnDisconnectPeer(peerIDString)

// ML layer initiates peer discovery
err = omnyxnet.OnInitiateDiscovery(desiredPeerCount)

// ML layer sets target peer count
err = omnyxnet.OnSetTargetPeerCount(targetCount)
```

**Integration with Ghost Protocol:**

The zero-copy SendByAddress API is ideal for Ghost Protocol integration:

```rust
// Rust Backend Core
impl GhostBuffer {
    fn send_via_omnyxnet(&self, peer_id: &str) -> Result<()> {
        // Get raw pointer to Ghost Protocol RAM buffer
        let addr = self.data.as_ptr() as uintptr_t;
        let size = self.data.len();
        
        // Call Go networking layer via Cap'n Proto IPC
        // Pass memory address for zero-copy transmission
        ipc_client.send_by_address(peer_id, addr, size)?;
        
        Ok(())
    }
}
```

**Integration with Encryption Layer:**

```rust
// Encryption wraps Omnyxnet transmission
impl EncryptionEngine {
    fn send_encrypted(&self, peer_id: &str, plaintext: &[u8]) -> Result<()> {
        // Encrypt in Ghost Protocol buffer
        let encrypted_buffer = self.encrypt_to_ghost_buffer(plaintext)?;
        
        // Send encrypted buffer via Omnyxnet (zero-copy)
        encrypted_buffer.send_via_omnyxnet(peer_id)?;
        
        Ok(())
    }
}
```

**Receptor Metrics Integration:**

Omnyxnet_Network automatically streams connection quality metrics via Receptors:

```go
// Receptors provide real-time metrics
type ReceptorMetrics struct {
    PeerID       peer.ID
    Latency      time.Duration
    Bandwidth    uint64
    PacketLoss   float32
    LastSeen     time.Time
}

// These metrics are automatically streamed to the ML layer via Cap'n Proto
// The ML layer can use them to make intelligent peer management decisions
```

**ML-Driven Peer Management Flow:**

```
1. Omnyxnet Receptors collect connection metrics
2. Metrics streamed to Python AI Module via Cap'n Proto
3. AI Module analyzes metrics and makes decisions
4. AI Module sends control commands back via Cap'n Proto:
   - OnConnectPeer(addr) to establish new connections
   - OnDisconnectPeer(id) to drop poor connections
   - OnSetTargetPeerCount(n) to adjust network size
5. Omnyxnet executes commands and updates network topology
```

**Cap'n Proto Interfaces:**
```capnp
interface NetworkingModule {
    # Connection management
    initialize @0 (config :NetworkConfig) -> (success :Bool);
    connect @1 (ctx :Context, addr :Text) -> (success :Bool);
    disconnect @2 (ctx :Context, peerId :Text) -> (success :Bool);
    
    # Data transmission - zero-copy
    sendByAddress @3 (ctx :Context, peerId :Text, addr :UInt64, size :UInt64) -> (success :Bool);
    sendToMultiple @4 (ctx :Context, peerIds :List(Text), addr :UInt64, size :UInt64) -> (success :Bool);
    
    # Data transmission - with copy
    sendBytes @5 (ctx :Context, peerId :Text, data :Data) -> (success :Bool);
    sendBytesToMultiple @6 (ctx :Context, peerIds :List(Text), data :Data) -> (success :Bool);
    
    # Reception
    startMultiPeerReceiver @7 () -> (success :Bool);
    
    # ML control handlers
    onConnectPeer @8 (addr :Text) -> (success :Bool);
    onDisconnectPeer @9 (peerIdStr :Text) -> (success :Bool);
    onInitiateDiscovery @10 (count :Int32) -> (success :Bool);
    onSetTargetPeerCount @11 (count :Int32) -> (success :Bool);
    
    # Metrics
    getReceptorMetrics @12 (peerId :Text) -> (metrics :ReceptorMetrics);
    
    # Compression
    compressData @13 (data :Data, codec :CompressionCodec) -> (compressed :Data);
    decompressData @14 (compressed :Data, codec :CompressionCodec) -> (data :Data);
    
    enableMeshMode @15 (enable :Bool);
    getConnectionQuality @16 (peerId :Text) -> (quality :ConnectionQuality);
}

struct ReceptorMetrics {
    peerId @0 :Text;
    latency @1 :UInt32;  # milliseconds
    bandwidth @2 :UInt64;  # bytes per second
    packetLoss @3 :Float32;  # percentage
    lastSeen @4 :UInt64;  # unix timestamp
}

struct ConnectionQuality {
    latency @0 :UInt32;  # milliseconds
    bandwidth @1 :UInt64;  # bytes per second
    packetLoss @2 :Float32;  # percentage
}

enum CompressionCodec {
    zstd @0;
    opus @1;
    h265 @2;
}
```

### 4. Frontend Module

**Responsibilities:**
- User interface and interaction
- 3D visualization (Dream Map, Vibe Nebula)
- Sensor integration (camera, haptics, accelerometer)
- Audio/video capture and playback

**Key Components:**

**UIController**
- Main application UI
- Encryption mode selector
- Dimension management
- Settings and preferences

**DreamMapRenderer**
- 3D terrain generation based on conversation sentiment
- Real-time updates synchronized between peers
- Particle effects and animations

**VibeNebulaRenderer**
- 3D visualization of potential matches
- Interactive navigation
- Proximity-based clustering

**HapticFeedbackController**
- Maps vocal characteristics to haptic patterns
- Device-specific haptic API integration
- Intensity scaling

**SensorManager**
- Camera access for Bio-Signature verification
- Microphone access for entropy and voice input
- Accelerometer access for entropy

**Cap'n Proto Interfaces:**
```capnp
interface FrontendModule {
    displayMessage @0 (message :MessageData);
    updateDreamMap @1 (terrain :TerrainData);
    updateVibeNebula @2 (matches :List(VibeMatch));
    
    triggerHaptic @3 (pattern :HapticPattern);
    
    captureAudio @4 () -> (audio :Data);
    captureVideo @5 () -> (video :Data);
    
    requestBioSignature @6 () -> (signature :BioSignatureData);
}

struct HapticPattern {
    intensity @0 :Float32;
    frequency @1 :Float32;
    duration @2 :UInt32;  # milliseconds
}
```

## Multi-Language Architecture and IPC

### Language Selection Strategy

The platform uses a multi-language architecture where each subsystem is implemented in the most appropriate language:

**Rust - Backend Core**
- **Why**: Memory safety, zero-cost abstractions, excellent for systems programming
- **Responsibilities**:
  - File I/O operations (Relics, model loading)
  - RAM management and Ghost Protocol enforcement
  - Encryption/decryption (Fortress, Warrior modes)
  - Entropy collection from hardware sensors
  - Secure deletion and memory wiping

**Python - AI/ML Module**
- **Why**: Rich ML ecosystem (PyTorch, ONNX), rapid prototyping
- **Responsibilities**:
  - BitNet model training and inference
  - Translation, emotion analysis, Digital Twin
  - Vibe profile generation
  - NPU/GPU acceleration

**Go - Networking Module**
- **Why**: Already used by Omnyxnet_Network library, excellent concurrency
- **Responsibilities**:
  - P2P connection management via Omnyxnet_Network
  - Data compression/decompression
  - Mesh networking
  - ML-driven peer management

**Swift - iOS Frontend**
- **Why**: Native iOS development, SwiftUI for modern UI
- **Responsibilities**:
  - iOS-specific UI and interactions
  - 3D rendering (Dream Map, Vibe Nebula)
  - Sensor access (camera, haptics, accelerometer)

**Kotlin - Android Frontend**
- **Why**: Native Android development, Jetpack Compose for modern UI
- **Responsibilities**:
  - Android-specific UI and interactions
  - 3D rendering (Dream Map, Vibe Nebula)
  - Sensor access (camera, haptics, accelerometer)

### IPC Architecture

All cross-language communication uses Cap'n Proto for efficient, type-safe serialization:

**Communication Patterns:**

```
Frontend (Swift/Kotlin) ←Cap'n Proto→ Backend Core (Rust)
Backend Core (Rust) ←Cap'n Proto→ AI Module (Python)
Backend Core (Rust) ←Cap'n Proto→ Networking (Go)
AI Module (Python) ←Cap'n Proto→ Networking (Go) [ML peer management]
```

**Shared Memory for High-Bandwidth Data:**

For video frames and audio buffers, shared memory is used to avoid copying:

```rust
// Rust Backend Core - Shared memory manager
use shared_memory::{Shmem, ShmemConf};

struct SharedMemoryManager {
    audio_buffer: Shmem,
    video_buffer: Shmem,
}

impl SharedMemoryManager {
    fn new() -> Result<Self> {
        let audio_buffer = ShmemConf::new()
            .size(1024 * 1024)  // 1MB audio buffer
            .create()?;
        
        let video_buffer = ShmemConf::new()
            .size(10 * 1024 * 1024)  // 10MB video buffer
            .create()?;
        
        Ok(Self { audio_buffer, video_buffer })
    }
    
    fn write_audio(&mut self, data: &[u8]) -> Result<()> {
        let buf = unsafe { self.audio_buffer.as_slice_mut() };
        buf[..data.len()].copy_from_slice(data);
        Ok(())
    }
    
    fn get_audio_shmem_id(&self) -> String {
        self.audio_buffer.get_os_id().to_string()
    }
}
```

```python
# Python AI Module - Access shared memory
import mmap
import posix_ipc

class SharedMemoryClient:
    def __init__(self, shmem_id: str):
        self.shm = posix_ipc.SharedMemory(shmem_id)
        self.mapfile = mmap.mmap(self.shm.fd, self.shm.size)
    
    def read_audio(self, size: int) -> bytes:
        self.mapfile.seek(0)
        return self.mapfile.read(size)
    
    def close(self):
        self.mapfile.close()
        self.shm.close_fd()
```

### Cap'n Proto Schema Definitions

**Core IPC Schema:**

```capnp
# ipc.capnp - Core IPC definitions

@0x9eb32e19f86ee174;

# Common types
struct Context {
    requestId @0 :UInt64;
    timestamp @1 :UInt64;
}

struct Result {
    success @0 :Bool;
    errorMessage @1 :Text;
}

# Backend Core Interface
interface BackendCore {
    # Ghost Protocol
    allocateGhostBuffer @0 (size :UInt64) -> (bufferId :UInt64, result :Result);
    freeGhostBuffer @1 (bufferId :UInt64) -> (result :Result);
    purgeAllBuffers @2 () -> (result :Result);
    
    # Encryption
    encryptData @3 (data :Data, mode :EncryptionMode) -> (encrypted :Data, result :Result);
    decryptData @4 (encrypted :Data) -> (data :Data, result :Result);
    generateKey @5 (mode :EncryptionMode) -> (key :Data, result :Result);
    
    # Entropy
    collectEntropy @6 (source :EntropySource) -> (entropy :Data, result :Result);
    
    # File Operations
    storeRelic @7 (relic :RelicData) -> (result :Result);
    loadRelic @8 (relicId :Text) -> (relic :RelicData, result :Result);
    loadAIModel @9 (modelPath :Text) -> (modelData :Data, result :Result);
    
    # Shared Memory
    createSharedMemory @10 (size :UInt64, name :Text) -> (shmemId :Text, result :Result);
    getSharedMemoryId @11 (name :Text) -> (shmemId :Text, result :Result);
}

enum EncryptionMode {
    fortress @0;  # Asymmetric
    warrior @1;   # Symmetric
    berserker @2; # None
}

enum EntropySource {
    microphone @0;
    camera @1;
    accelerometer @2;
}

struct RelicData {
    id @0 :Text;
    participants @1 :List(Text);
    conversationHash @2 :Data;
    emotionSummary @3 :List(Float32);
    model3d @4 :Data;
    signatures @5 :List(Data);
    createdAt @6 :UInt64;
}

# AI Module Interface
interface AIModule {
    # Model Management
    loadModel @0 (modelType :ModelType, modelData :Data) -> (result :Result);
    unloadModel @1 (modelType :ModelType) -> (result :Result);
    
    # Translation
    translate @2 (audioShmemId :Text, audioSize :UInt64, sourceLang :Text, targetLang :Text) 
        -> (translatedShmemId :Text, translatedSize :UInt64, translatedText :Text, result :Result);
    
    # Emotion Analysis
    analyzeEmotion @3 (audioShmemId :Text, audioSize :UInt64) 
        -> (emotionVector :List(Float32), result :Result);
    
    # Digital Twin
    trainDigitalTwin @4 (conversationData :Data) -> (progress :Float32, result :Result);
    digitalTwinRespond @5 (message :Text) -> (response :Text, result :Result);
    
    # Vibe Profile
    generateVibeProfile @6 (userData :UserData) -> (profileVector :List(Float32), result :Result);
    computeVibeSimilarity @7 (profile1 :List(Float32), profile2 :List(Float32)) 
        -> (similarity :Float32, result :Result);
}

enum ModelType {
    translation @0;
    emotion @1;
    digitalTwin @2;
    vibeProfile @3;
}

struct UserData {
    userId @0 :Text;
    interests @1 :List(Text);
    conversationHistory @2 :Data;
}

# Networking Module Interface
interface NetworkingModule {
    # Connection Management
    initialize @0 (config :NetworkConfig) -> (result :Result);
    connect @1 (ctx :Context, addr :Text) -> (result :Result);
    disconnect @2 (ctx :Context, peerId :Text) -> (result :Result);
    
    # Data Transmission - Zero-Copy
    sendByAddress @3 (ctx :Context, peerId :Text, addr :UInt64, size :UInt64) -> (result :Result);
    sendToMultiple @4 (ctx :Context, peerIds :List(Text), addr :UInt64, size :UInt64) -> (result :Result);
    
    # Data Transmission - With Copy
    sendBytes @5 (ctx :Context, peerId :Text, data :Data) -> (result :Result);
    sendBytesToMultiple @6 (ctx :Context, peerIds :List(Text), data :Data) -> (result :Result);
    
    # Reception
    startMultiPeerReceiver @7 () -> (result :Result);
    
    # ML Control Handlers
    onConnectPeer @8 (addr :Text) -> (result :Result);
    onDisconnectPeer @9 (peerIdStr :Text) -> (result :Result);
    onInitiateDiscovery @10 (count :Int32) -> (result :Result);
    onSetTargetPeerCount @11 (count :Int32) -> (result :Result);
    
    # Metrics
    getReceptorMetrics @12 (peerId :Text) -> (metrics :ReceptorMetrics, result :Result);
    
    # Compression
    compressData @13 (data :Data, codec :CompressionCodec) -> (compressed :Data, result :Result);
    decompressData @14 (compressed :Data, codec :CompressionCodec) -> (data :Data, result :Result);
    
    # Mesh Networking
    enableMeshMode @15 (enable :Bool) -> (result :Result);
    getConnectionQuality @16 (peerId :Text) -> (quality :ConnectionQuality, result :Result);
}

struct NetworkConfig {
    listenPort @0 :UInt16;
    maxPeers @1 :UInt32;
    enableMesh @2 :Bool;
}

struct ReceptorMetrics {
    peerId @0 :Text;
    latency @1 :UInt32;  # milliseconds
    bandwidth @2 :UInt64;  # bytes per second
    packetLoss @3 :Float32;  # percentage
    lastSeen @4 :UInt64;  # unix timestamp
}

struct ConnectionQuality {
    latency @0 :UInt32;  # milliseconds
    bandwidth @1 :UInt64;  # bytes per second
    packetLoss @2 :Float32;  # percentage
}

enum CompressionCodec {
    zstd @0;   # Lossless for text/metadata
    opus @1;   # Lossy for audio
    h265 @2;   # Lossy for video
}

# Frontend Interface
interface FrontendModule {
    # Display
    displayMessage @0 (message :MessageData) -> (result :Result);
    updateDreamMap @1 (terrain :TerrainData) -> (result :Result);
    updateVibeNebula @2 (matches :List(VibeMatch)) -> (result :Result);
    
    # Haptics
    triggerHaptic @3 (pattern :HapticPattern) -> (result :Result);
    
    # Capture
    captureAudio @4 () -> (audioShmemId :Text, audioSize :UInt64, result :Result);
    captureVideo @5 () -> (videoShmemId :Text, videoSize :UInt64, result :Result);
    
    # Bio-Signature
    requestBioSignature @6 () -> (signature :BioSignatureData, result :Result);
}

struct MessageData {
    id @0 :Text;
    sender @1 :Text;
    content @2 :Data;
    timestamp @3 :UInt64;
}

struct TerrainData {
    vertices @0 :List(Float32);
    colors @1 :List(Float32);
    sentiment @2 :Float32;
}

struct VibeMatch {
    userId @0 :Text;
    similarity @1 :Float32;
    position @2 :Position3D;
}

struct Position3D {
    x @0 :Float32;
    y @1 :Float32;
    z @2 :Float32;
}

struct HapticPattern {
    intensity @0 :Float32;
    frequency @1 :Float32;
    duration @2 :UInt32;  # milliseconds
}

struct BioSignatureData {
    eyeMovements @0 :List(Float32);
    pupilDilation @1 :List(Float32);
    microExpressions @2 :List(Float32);
    verified @3 :Bool;
}
```

### Error Handling Across Language Boundaries

Each IPC call returns a `Result` struct that includes success status and error message:

```rust
// Rust - Calling Python AI module
async fn translate_audio(&self, audio: &[u8]) -> Result<Vec<u8>> {
    let response = self.ai_client.translate(
        audio_shmem_id,
        audio.len() as u64,
        "en",
        "es"
    ).await?;
    
    if !response.result.success {
        return Err(anyhow!("Translation failed: {}", response.result.error_message));
    }
    
    // Read translated audio from shared memory
    let translated = self.shared_mem.read(&response.translated_shmem_id)?;
    Ok(translated)
}
```

```python
# Python - Implementing AI module interface
class AIModuleImpl:
    async def translate(self, audio_shmem_id, audio_size, source_lang, target_lang):
        try:
            # Read audio from shared memory
            audio_data = self.shared_mem.read(audio_shmem_id, audio_size)
            
            # Perform translation
            translated = self.translator.translate(audio_data, source_lang, target_lang)
            
            # Write to shared memory
            translated_shmem_id = self.shared_mem.write(translated)
            
            return {
                'translated_shmem_id': translated_shmem_id,
                'translated_size': len(translated),
                'translated_text': self.transcribe(translated),
                'result': {'success': True, 'error_message': ''}
            }
        except Exception as e:
            return {
                'translated_shmem_id': '',
                'translated_size': 0,
                'translated_text': '',
                'result': {'success': False, 'error_message': str(e)}
            }
```

### Module Initialization Sequence

```
1. Backend Core (Rust) starts first
   - Initializes Ghost Protocol memory manager
   - Creates shared memory regions
   - Starts Cap'n Proto IPC server

2. Networking Module (Go) starts
   - Connects to Backend Core via Cap'n Proto
   - Initializes Omnyxnet_Network
   - Registers receive callbacks

3. AI Module (Python) starts
   - Connects to Backend Core via Cap'n Proto
   - Connects to Networking Module via Cap'n Proto
   - Loads BitNet models from files (via Backend Core)
   - Attaches to shared memory regions

4. Frontend (Swift/Kotlin) starts
   - Connects to Backend Core via Cap'n Proto
   - Initializes UI components
   - Attaches to shared memory for video/audio

5. System Ready
   - All modules connected via IPC
   - Shared memory regions established
   - Ready for user interaction
```

## Data Models

### Core Data Structures

**Message**
```rust
struct Message {
    id: Uuid,
    sender: PeerId,
    recipient: PeerId,
    content: MessageContent,
    timestamp: Timestamp,
    encryption_mode: EncryptionMode,
}

enum MessageContent {
    Text(String),
    Audio(Vec<u8>),
    Video(Vec<u8>),
    Haptic(HapticPattern),
}
```

**Dimension (Communication Session)**
```rust
struct Dimension {
    id: Uuid,
    participants: Vec<PeerId>,
    encryption_mode: EncryptionMode,
    dream_map_state: DreamMapState,
    created_at: Timestamp,
    // All stored in RAM only
}
```

**Relic (Persistent Artifact)**
```rust
struct Relic {
    id: Uuid,
    participants: Vec<PeerId>,
    conversation_hash: Hash,
    emotion_summary: EmotionVector,
    model_3d: Vec<u8>,  // 3D model data
    signatures: Vec<Signature>,
    created_at: Timestamp,
}
```

**Taste Profile**
```rust
struct TasteProfile {
    user_id: PeerId,
    embedding: Vec<f32>,  // High-dimensional vector
    interests: Vec<String>,
    communication_style: StyleMetrics,
    updated_at: Timestamp,
}
```

**Digital Twin State**
```rust
struct DigitalTwinState {
    user_id: PeerId,
    model_weights: Vec<u8>,  // BitNet model weights
    vocabulary: HashMap<String, f32>,
    response_patterns: Vec<Pattern>,
    last_trained: Timestamp,
}
```

### Data Storage Strategy

**RAM-Only (Ghost Protocol):**
- Messages
- Audio/video buffers
- Dimension state
- Encryption keys (session keys)
- Haptic patterns

**Persistent Storage:**
- Relics
- AI model files
- User identity (private keys)
- Taste profiles
- Digital Twin models
- App settings

**Storage Locations:**
- iOS: App sandbox, Keychain for keys
- Android: Internal storage, Keychain for keys


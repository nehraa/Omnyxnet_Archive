@0x9eb32e19f86ee174;

# Core IPC definitions for all modules

# Common types
struct Context {
    requestId @0 :UInt64;
    timestamp @1 :UInt64;
}

struct Result {
    success @0 :Bool;
    errorMessage @1 :Text;
}

# Backend Core Interface (Rust)
interface BackendCore {
    # Ghost Protocol - RAM-only memory management
    allocateGhostBuffer @0 (size :UInt64) -> (bufferId :UInt64, result :Result);
    freeGhostBuffer @1 (bufferId :UInt64) -> (result :Result);
    purgeAllBuffers @2 () -> (result :Result);
    getBufferAddress @3 (bufferId :UInt64) -> (address :UInt64, result :Result);
    
    # Encryption
    encryptData @4 (data :Data, mode :EncryptionMode) -> (encrypted :Data, result :Result);
    decryptData @5 (encrypted :Data, mode :EncryptionMode) -> (data :Data, result :Result);
    generateKey @6 (mode :EncryptionMode) -> (key :Data, result :Result);
    setEncryptionMode @7 (mode :EncryptionMode) -> (result :Result);
    
    # Entropy Collection
    collectEntropy @8 (source :EntropySource, size :UInt32) -> (entropy :Data, result :Result);
    
    # File Operations
    storeRelic @9 (relic :RelicData) -> (result :Result);
    loadRelic @10 (relicId :Text) -> (relic :RelicData, result :Result);
    deleteRelic @11 (relicId :Text) -> (result :Result);
    loadAIModel @12 (modelPath :Text) -> (modelData :Data, result :Result);
    
    # Shared Memory
    createSharedMemory @13 (size :UInt64, name :Text) -> (shmemId :Text, result :Result);
    getSharedMemoryId @14 (name :Text) -> (shmemId :Text, result :Result);
    writeSharedMemory @15 (shmemId :Text, data :Data) -> (result :Result);
    readSharedMemory @16 (shmemId :Text, size :UInt64) -> (data :Data, result :Result);
}

enum EncryptionMode {
    fortress @0;  # Asymmetric (RSA + AES)
    warrior @1;   # Symmetric (AES-256-GCM)
    berserker @2; # None (plaintext)
}

enum EntropySource {
    microphone @0;
    camera @1;
    accelerometer @2;
    system @3;
}

struct RelicData {
    id @0 :Text;
    participants @1 :List(Text);
    conversationHash @2 :Data;
    emotionSummary @3 :List(Float32);
    model3d @4 :Data;
    signatures @5 :List(Data);
    createdAt @6 :UInt64;
    metadata @7 :Text;
}

# AI Module Interface (Python)
interface AIModule {
    # Model Management
    loadModel @0 (modelType :ModelType, modelPath :Text) -> (result :Result);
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
    
    # Soundscape Generation
    generateSoundscape @8 (emotionVector :List(Float32), intensity :Float32)
        -> (audioShmemId :Text, audioSize :UInt64, result :Result);
}

enum ModelType {
    translation @0;
    emotion @1;
    digitalTwin @2;
    vibeProfile @3;
    soundscape @4;
}

struct UserData {
    userId @0 :Text;
    interests @1 :List(Text);
    conversationHistory @2 :Data;
    preferences @3 :Text;
}

# Networking Module Interface (Go)
interface NetworkingModule {
    # Connection Management
    initialize @0 (config :NetworkConfig) -> (result :Result);
    connect @1 (ctx :Context, addr :Text) -> (result :Result);
    disconnect @2 (ctx :Context, peerId :Text) -> (result :Result);
    getPeers @3 () -> (peers :List(PeerInfo), result :Result);
    
    # Data Transmission - Zero-Copy
    sendByAddress @4 (ctx :Context, peerId :Text, addr :UInt64, size :UInt64) -> (result :Result);
    sendToMultiple @5 (ctx :Context, peerIds :List(Text), addr :UInt64, size :UInt64) -> (result :Result);
    
    # Data Transmission - With Copy
    sendBytes @6 (ctx :Context, peerId :Text, data :Data) -> (result :Result);
    sendBytesToMultiple @7 (ctx :Context, peerIds :List(Text), data :Data) -> (result :Result);
    
    # Reception
    startMultiPeerReceiver @8 () -> (result :Result);
    
    # ML Control Handlers
    onConnectPeer @9 (addr :Text) -> (result :Result);
    onDisconnectPeer @10 (peerIdStr :Text) -> (result :Result);
    onInitiateDiscovery @11 (count :Int32) -> (result :Result);
    onSetTargetPeerCount @12 (count :Int32) -> (result :Result);
    
    # Metrics
    getReceptorMetrics @13 (peerId :Text) -> (metrics :ReceptorMetrics, result :Result);
    
    # Compression
    compressData @14 (data :Data, codec :CompressionCodec) -> (compressed :Data, result :Result);
    decompressData @15 (compressed :Data, codec :CompressionCodec) -> (data :Data, result :Result);
}

struct NetworkConfig {
    listenPort @0 :UInt16;
    maxPeers @1 :UInt32;
    enableMesh @2 :Bool;
    targetPeerCount @3 :UInt32;
}

struct PeerInfo {
    id @0 :Text;
    addrs @1 :List(Text);
    connected @2 :Bool;
    latency @3 :UInt32;
    throughput @4 :UInt64;
    packetLoss @5 :Float32;
}

struct ReceptorMetrics {
    peerId @0 :Text;
    latency @1 :UInt32;
    bandwidth @2 :UInt64;
    packetLoss @3 :Float32;
    lastSeen @4 :UInt64;
}

enum CompressionCodec {
    zstd @0;
    opus @1;
    h265 @2;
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
    
    # Send Message
    sendMessage @7 (content :Text, recipientId :Text, encryptionMode :EncryptionMode) -> (result :Result);
    
    # Get Metrics
    getNetworkMetrics @8 () -> (metrics :NetworkMetrics, result :Result);
}

struct MessageData {
    id @0 :Text;
    senderId @1 :Text;
    senderName @2 :Text;
    content @3 :Text;
    timestamp @4 :UInt64;
    expiresAt @5 :UInt64;
    encryptionLevel @6 :Text;
    avatar @7 :Avatar;
}

struct Avatar {
    color @0 :Text;
    emoji @1 :Text;
    animation @2 :Text;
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
    duration @2 :UInt32;
}

struct BioSignatureData {
    eyeMovements @0 :List(Float32);
    pupilDilation @1 :List(Float32);
    microExpressions @2 :List(Float32);
    verified @3 :Bool;
}

struct NetworkMetrics {
    activePeers @0 :UInt32;
    totalPower @1 :Float32;
    activeSessions @2 :UInt32;
    encryptionLevel @3 :Text;
    ramUsage @4 :Float32;
    throughput @5 :Float32;
}

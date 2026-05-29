# OmnyxNet Communications Platform — Cap'n Proto IPC Schemas
#
# This file defines ALL cross-language message types and service interfaces
# used by the OmnyxNet Communications Platform.  Every cross-module call
# (Frontend↔Backend, Backend↔AI, Backend↔Networking, AI↔Networking) passes
# through one of these interfaces.
#
# Language bindings are generated with:
#   capnp compile -o rust    ipc.capnp    # Rust Backend Core
#   capnp compile -o python  ipc.capnp    # Python AI/ML Module
#   capnp compile -o go      ipc.capnp    # Go Networking Module
#   capnp compile -o swift   ipc.capnp    # iOS Frontend
#   capnp compile -o kotlin  ipc.capnp    # Android Frontend (via Java bindings)

@0x9eb32e19f86ee174;

# ──────────────────────────────────────────────────────────────────────────────
# Common / Shared Types
# ──────────────────────────────────────────────────────────────────────────────

struct Context {
  # Correlation ID for tracing a single logical operation across modules.
  requestId @0 :UInt64;
  # Unix timestamp in microseconds at the point the request was created.
  timestamp @1 :UInt64;
}

struct Result {
  success      @0 :Bool;
  errorMessage @1 :Text;
  errorCode    @2 :UInt32;
}

struct Position3D {
  x @0 :Float32;
  y @1 :Float32;
  z @2 :Float32;
}

# ──────────────────────────────────────────────────────────────────────────────
# Enumerations
# ──────────────────────────────────────────────────────────────────────────────

enum EncryptionMode {
  # Fortress: asymmetric (public-key) encryption — highest security.
  fortress  @0;
  # Warrior: symmetric (shared-key) encryption — balanced security/performance.
  warrior   @1;
  # Berserker: no encryption — maximum performance.
  berserker @2;
}

enum EntropySource {
  microphone   @0;
  camera       @1;
  accelerometer @2;
}

enum ModelType {
  translation  @0;
  emotion      @1;
  digitalTwin  @2;
  vibeProfile  @3;
}

enum CompressionCodec {
  # zstd: lossless for text and metadata.
  zstd  @0;
  # opus: lossy for real-time audio.
  opus  @1;
  # h265: lossy for video frames.
  h265  @2;
}

enum BlindDatePhase {
  phase1VibeOnly  @0;   # Only Vibe_Nebula data visible
  phase2VoiceText @1;   # Voice and text unblurred
  phase3FullId    @2;   # Full profile and avatar revealed
}

enum TerrainType {
  volcanic    @0;   # Negative/conflict interactions
  wasteland   @1;   # Low-energy negative interactions
  forest      @2;   # Positive/bonding interactions
  celestial   @3;   # Peak positive/flow-state interactions
  neutral     @4;   # Baseline neutral terrain
}

# ──────────────────────────────────────────────────────────────────────────────
# Core Data Structures
# ──────────────────────────────────────────────────────────────────────────────

struct MessageData {
  id             @0 :Text;
  sender         @1 :Text;
  content        @2 :Data;
  timestamp      @3 :UInt64;
  encryptionMode @4 :EncryptionMode;
  dimensionId    @5 :Text;
}

struct RelicData {
  id               @0 :Text;
  participants     @1 :List(Text);
  conversationHash @2 :Data;       # SHA-256 hash of conversation transcript
  emotionSummary   @3 :List(Float32);
  model3d          @4 :Data;       # Binary 3D model (glTF format)
  signatures       @5 :List(Data); # Ed25519 signatures from both participants
  createdAt        @6 :UInt64;     # Unix timestamp
}

struct UserData {
  userId              @0 :Text;
  interests           @1 :List(Text);
  communicationStyle  @2 :Text;
  conversationHistory @3 :Data;   # Serialised, on-device only
}

struct ReceptorMetrics {
  peerId      @0 :Text;
  latency     @1 :UInt32;   # milliseconds
  bandwidth   @2 :UInt64;   # bytes per second
  packetLoss  @3 :Float32;  # fraction 0.0–1.0
  lastSeen    @4 :UInt64;   # unix timestamp (seconds)
}

struct ConnectionQuality {
  latency     @0 :UInt32;
  bandwidth   @1 :UInt64;
  packetLoss  @2 :Float32;
  compression @3 :Float32;  # compression ratio achieved
}

struct NetworkConfig {
  listenPort       @0 :UInt16;
  maxPeers         @1 :UInt32;
  enableMesh       @2 :Bool;
  enableMdns       @3 :Bool;
  targetPeerCount  @4 :UInt32;
}

struct HapticPattern {
  # intensity: 0.0 (silent) to 1.0 (maximum intensity).
  intensity  @0 :Float32;
  # frequency: fundamental frequency in Hz of the vibration pattern.
  frequency  @1 :Float32;
  # duration: total duration of the pattern in milliseconds.
  duration   @2 :UInt32;
}

struct TerrainData {
  vertices  @0 :List(Float32);  # XYZ triples
  colors    @1 :List(Float32);  # RGBA quads
  sentiment @2 :Float32;        # -1.0 (negative) to +1.0 (positive)
  terrain   @3 :TerrainType;
}

struct VibeMatch {
  userId     @0 :Text;
  similarity @1 :Float32;  # 0.0–1.0
  position   @2 :Position3D;
  phase      @3 :BlindDatePhase;
}

struct BioSignatureData {
  eyeMovements     @0 :List(Float32);
  pupilDilation    @1 :List(Float32);
  microExpressions @2 :List(Float32);
  verified         @3 :Bool;
  confidenceScore  @4 :Float32;
}

struct DreamMapEvent {
  eventType  @0 :Text;    # "flow_state", "boss_spawn", "territory_shift", etc.
  position   @1 :Position3D;
  intensity  @2 :Float32;
  timestamp  @3 :UInt64;
}

struct BattleResult {
  winnerId    @0 :Text;
  challengeId @1 :Text;
  rewardType  @2 :Text;   # "avatar_item", "cosmetic", "territory"
  rewardData  @3 :Data;
}

struct FlowStateData {
  usersInSync      @0 :List(Text);
  syncLevel        @1 :Float32;    # 0.0–1.0
  heartRateSync    @2 :Bool;
  cadenceSync      @3 :Bool;
  detectedAt       @4 :UInt64;
}

# ──────────────────────────────────────────────────────────────────────────────
# Backend Core Interface (Rust)
# Listens on: cfg.GoLayerAddr (Unix socket) and cfg.MLLayerAddr equivalent
# ──────────────────────────────────────────────────────────────────────────────

interface BackendCore {
  # ── Ghost Protocol ──────────────────────────────────────────────────────────

  # Allocate a RAM-only buffer of `size` bytes, locked against swapping.
  allocateGhostBuffer @0 (size :UInt64)
      -> (bufferId :UInt64, result :Result);

  # Release a Ghost Protocol buffer.  Memory is overwritten before freeing.
  freeGhostBuffer @1 (bufferId :UInt64)
      -> (result :Result);

  # Securely overwrite (3-pass) and free ALL active Ghost Protocol buffers.
  purgeAllBuffers @2 ()
      -> (result :Result);

  # Write data into an existing Ghost Protocol buffer.
  writeGhostBuffer @3 (bufferId :UInt64, data :Data)
      -> (result :Result);

  # Read data from a Ghost Protocol buffer.
  readGhostBuffer @4 (bufferId :UInt64)
      -> (data :Data, result :Result);

  # ── Encryption ──────────────────────────────────────────────────────────────

  encryptData @5 (data :Data, mode :EncryptionMode)
      -> (encrypted :Data, result :Result);

  decryptData @6 (encrypted :Data, mode :EncryptionMode)
      -> (data :Data, result :Result);

  # Generate a new key pair / symmetric key for the given mode.
  generateKey @7 (mode :EncryptionMode)
      -> (key :Data, result :Result);

  # Return the current active encryption mode for a dimension.
  getEncryptionMode @8 (dimensionId :Text)
      -> (mode :EncryptionMode, result :Result);

  # Switch the encryption mode for a dimension and re-key.
  setEncryptionMode @9 (dimensionId :Text, mode :EncryptionMode)
      -> (result :Result);

  # ── Entropy Collection ──────────────────────────────────────────────────────

  collectEntropy @10 (source :EntropySource)
      -> (entropy :Data, result :Result);

  # ── File Operations (Persistent) ────────────────────────────────────────────

  storeRelic @11 (relic :RelicData)
      -> (result :Result);

  loadRelic @12 (relicId :Text)
      -> (relic :RelicData, result :Result);

  deleteRelic @13 (relicId :Text)
      -> (result :Result);

  listRelics @14 ()
      -> (relicIds :List(Text), result :Result);

  # Load an AI model file from local persistent storage.
  loadAIModel @15 (modelPath :Text)
      -> (modelData :Data, result :Result);

  # Secure-delete a file (overwrite then unlink).
  secureDeleteFile @16 (filePath :Text)
      -> (result :Result);

  # ── Shared Memory (High-Bandwidth Paths) ────────────────────────────────────

  createSharedMemory @17 (size :UInt64, name :Text)
      -> (shmemId :Text, result :Result);

  getSharedMemoryId @18 (name :Text)
      -> (shmemId :Text, result :Result);

  destroySharedMemory @19 (name :Text)
      -> (result :Result);

  # ── Ghost Identity Deliquescence ────────────────────────────────────────────

  getLastActivityTimestamp @20 (identityId :Text)
      -> (timestamp :UInt64, result :Result);

  updateLastActivity @21 (identityId :Text)
      -> (result :Result);

  # Initiate the 30-day inactivity deliquescence sequence.
  initiateDeliquescence @22 (identityId :Text)
      -> (result :Result);

  # Permanently delete all keys and relics for the identity.
  executeDeliquescence @23 (identityId :Text)
      -> (result :Result);

  setDeliquescenceThresholdDays @24 (identityId :Text, days :UInt32)
      -> (result :Result);

  # ── Mutual Burn Command ──────────────────────────────────────────────────────

  initiateBurn @25 (dimensionId :Text, initiatorId :Text)
      -> (result :Result);

  confirmBurn @26 (dimensionId :Text, confirmerId :Text)
      -> (result :Result);

  executeBurn @27 (dimensionId :Text, deleteRelics :Bool)
      -> (result :Result);
}

# ──────────────────────────────────────────────────────────────────────────────
# AI / ML Module Interface (Python)
# ──────────────────────────────────────────────────────────────────────────────

interface AIModule {
  # ── Model Management ────────────────────────────────────────────────────────

  # Load a BitNet model from a byte blob (supplied by Backend Core via IPC).
  loadModel @0 (modelType :ModelType, modelData :Data)
      -> (result :Result);

  unloadModel @1 (modelType :ModelType)
      -> (result :Result);

  # Verify the cryptographic signature of a model before loading.
  verifyModelIntegrity @2 (modelData :Data, signature :Data)
      -> (valid :Bool, result :Result);

  # ── Real-Time Translation ────────────────────────────────────────────────────

  # Translate speech audio in shared memory.
  # Returns the translated audio in a new shared-memory region plus a text transcript.
  translate @3 (audioShmemId :Text, audioSize :UInt64,
                sourceLang :Text, targetLang :Text)
      -> (translatedShmemId :Text, translatedSize :UInt64,
          translatedText :Text, result :Result);

  # Detect the spoken language of the audio in shared memory.
  detectLanguage @4 (audioShmemId :Text, audioSize :UInt64)
      -> (language :Text, confidence :Float32, result :Result);

  # ── Emotion Analysis ─────────────────────────────────────────────────────────

  # Analyse vocal emotion from audio in shared memory.
  # Returns a normalised float32 vector: [valence, arousal, dominance, …]
  analyzeEmotion @5 (audioShmemId :Text, audioSize :UInt64)
      -> (emotionVector :List(Float32), result :Result);

  # Summarise overall conversation sentiment across a session.
  analyzeConversationSentiment @6 (dimensionId :Text)
      -> (sentimentScore :Float32, result :Result);

  # ── Digital Twin ─────────────────────────────────────────────────────────────

  # Incrementally train the Digital Twin on new conversation data.
  trainDigitalTwin @7 (conversationData :Data)
      -> (progress :Float32, result :Result);

  # Generate a response in the user's style (offline-proxy mode).
  digitalTwinRespond @8 (message :Text)
      -> (response :Text, result :Result);

  # Summarise interactions that occurred while the user was offline.
  getOfflineSummary @9 (since :UInt64)
      -> (summary :Text, interactions :UInt32, result :Result);

  # ── Vibe Profile / Semantic Matching ────────────────────────────────────────

  # Generate or update the user's Taste_Profile embedding.
  generateVibeProfile @10 (userData :UserData)
      -> (profileVector :List(Float32), result :Result);

  # Compute cosine similarity between two Taste_Profile vectors.
  # Uses a zero-knowledge proof so raw preference data is never exposed.
  computeVibeSimilarity @11 (profile1 :List(Float32), profile2 :List(Float32))
      -> (similarity :Float32, zkProof :Data, result :Result);

  # Return the set of closest matches from known profiles.
  getVibeMatches @12 (myProfileVector :List(Float32), topK :UInt32)
      -> (matches :List(VibeMatch), result :Result);

  # ── Vibe Soundscape Generation ───────────────────────────────────────────────

  # Generate or update the ambient soundscape based on emotion vector.
  generateSoundscape @13 (emotionVector :List(Float32), heatLevel :Float32)
      -> (soundscapeShmemId :Text, soundscapeSize :UInt64, result :Result);

  # ── Relic Analysis ───────────────────────────────────────────────────────────

  # Analyse a completed conversation to produce a Relic.
  analyzeConversationForRelic @14 (dimensionId :Text)
      -> (relic :RelicData, result :Result);

  # ── Flow State Detection ─────────────────────────────────────────────────────

  # Check whether both users are in physiological sync (Flow_State).
  detectFlowState @15 (physiologicalData1 :Data, physiologicalData2 :Data)
      -> (flowState :FlowStateData, result :Result);

  # ── Dream Map Sentiment ──────────────────────────────────────────────────────

  # Real-time sentiment to terrain mapping for Dream Map updates.
  mapSentimentToTerrain @16 (sentimentScore :Float32)
      -> (terrain :TerrainData, result :Result);
}

# ──────────────────────────────────────────────────────────────────────────────
# Networking Module Interface (Go)
# ──────────────────────────────────────────────────────────────────────────────

interface NetworkingModule {
  # ── Lifecycle ────────────────────────────────────────────────────────────────

  initialize @0 (config :NetworkConfig)
      -> (result :Result);

  shutdown @1 ()
      -> (result :Result);

  # ── Connection Management ────────────────────────────────────────────────────

  connect @2 (ctx :Context, addr :Text)
      -> (result :Result);

  disconnect @3 (ctx :Context, peerId :Text)
      -> (result :Result);

  getPeers @4 ()
      -> (peers :List(PeerSummary), result :Result);

  # ── Data Transmission — Zero-Copy ────────────────────────────────────────────

  sendByAddress @5 (ctx :Context, peerId :Text, addr :UInt64, size :UInt64)
      -> (result :Result);

  sendToMultiple @6 (ctx :Context, peerIds :List(Text), addr :UInt64, size :UInt64)
      -> (result :Result);

  # ── Data Transmission — With Copy ────────────────────────────────────────────

  sendBytes @7 (ctx :Context, peerId :Text, data :Data)
      -> (result :Result);

  sendBytesToMultiple @8 (ctx :Context, peerIds :List(Text), data :Data)
      -> (result :Result);

  # ── Reception ────────────────────────────────────────────────────────────────

  startMultiPeerReceiver @9 ()
      -> (result :Result);

  # ── ML Control Handlers ──────────────────────────────────────────────────────

  onConnectPeer @10 (addr :Text)
      -> (result :Result);

  onDisconnectPeer @11 (peerIdStr :Text)
      -> (result :Result);

  onInitiateDiscovery @12 (count :Int32)
      -> (result :Result);

  onSetTargetPeerCount @13 (count :Int32)
      -> (result :Result);

  # ── Metrics ──────────────────────────────────────────────────────────────────

  getReceptorMetrics @14 (peerId :Text)
      -> (metrics :ReceptorMetrics, result :Result);

  getAllReceptorMetrics @15 ()
      -> (metrics :List(ReceptorMetrics), result :Result);

  getConnectionQuality @16 (peerId :Text)
      -> (quality :ConnectionQuality, result :Result);

  # ── Compression ──────────────────────────────────────────────────────────────

  compressData @17 (data :Data, codec :CompressionCodec)
      -> (compressed :Data, ratio :Float32, result :Result);

  decompressData @18 (compressed :Data, codec :CompressionCodec)
      -> (data :Data, result :Result);

  # ── Mesh Networking ──────────────────────────────────────────────────────────

  enableMeshMode @19 (enable :Bool)
      -> (result :Result);

  getMeshTopology @20 ()
      -> (topology :MeshTopology, result :Result);
}

struct PeerSummary {
  peerId     @0 :Text;
  connected  @1 :Bool;
  latencyMs  @2 :UInt32;
}

struct MeshTopology {
  nodes   @0 :List(Text);    # peer IDs
  edges   @1 :List(MeshEdge);
}

struct MeshEdge {
  from      @0 :Text;
  to        @1 :Text;
  hops      @2 :UInt32;
  latencyMs @3 :UInt32;
}

# ──────────────────────────────────────────────────────────────────────────────
# Frontend Module Interface (Swift / Kotlin)
# ──────────────────────────────────────────────────────────────────────────────

interface FrontendModule {
  # ── Display ──────────────────────────────────────────────────────────────────

  displayMessage @0 (message :MessageData)
      -> (result :Result);

  updateDreamMap @1 (terrain :TerrainData, event :DreamMapEvent)
      -> (result :Result);

  updateVibeNebula @2 (matches :List(VibeMatch))
      -> (result :Result);

  displayRelicForged @3 (relic :RelicData)
      -> (result :Result);

  showBattleResult @4 (battle :BattleResult)
      -> (result :Result);

  notifyFlowState @5 (flow :FlowStateData)
      -> (result :Result);

  # ── Encryption Mode Display ──────────────────────────────────────────────────

  displayEncryptionMode @6 (dimensionId :Text, mode :EncryptionMode)
      -> (result :Result);

  # ── Haptics ──────────────────────────────────────────────────────────────────

  triggerHaptic @7 (pattern :HapticPattern)
      -> (result :Result);

  # ── Capture ──────────────────────────────────────────────────────────────────

  captureAudio @8 ()
      -> (audioShmemId :Text, audioSize :UInt64, result :Result);

  captureVideo @9 ()
      -> (videoShmemId :Text, videoSize :UInt64, result :Result);

  # ── Bio-Signature Verification ───────────────────────────────────────────────

  requestBioSignature @10 ()
      -> (signature :BioSignatureData, result :Result);

  # ── Blind Date Protocol ──────────────────────────────────────────────────────

  updateBlindDatePhase @11 (dimensionId :Text, phase :BlindDatePhase,
                             mutualAgreement :Bool)
      -> (result :Result);

  # ── Settings ─────────────────────────────────────────────────────────────────

  getSoundscapeEnabled @12 ()
      -> (enabled :Bool, result :Result);

  getDigitalTwinEnabled @13 ()
      -> (enabled :Bool, result :Result);

  getGamificationEnabled @14 ()
      -> (enabled :Bool, result :Result);
}

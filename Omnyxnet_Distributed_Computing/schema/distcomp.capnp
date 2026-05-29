@0xa1b2c3d4e5f60718;

# ==================== Task Management ====================

# Task submission message
struct TaskSubmission {
    taskId @0 :Data;                    # 32-byte unique task ID
    wasmModule @1 :Data;                 # WASM module bytecode
    encryptedInput @2 :Data;             # Encrypted input data
    encryptedKey @3 :Data;              # Session key encrypted with enclave pubkey
    resourceRequirements @4 :ResourceRequirements;
    issuerPubkey @5 :Data;               # Public key of task issuer
    enclavePubkeyHash @6 :Data;          # Hash of target enclave's public key
    createdAt @7 :UInt64;                # Unix timestamp
}

# Resource requirements for task execution
struct ResourceRequirements {
    maxMemoryMb @0 :UInt32;
    maxExecutionTimeMs @1 :UInt32;
    requiredTeeType @2 :TeeType;
    priority @3 :UInt8;                  # 0 = lowest, 255 = highest
}

enum TeeType {
    intelSgx @0;
    amdSevSnp @1;
    any @2;
}

# Task status
struct TaskStatus {
    taskId @0 :Data;
    status @1 :TaskStatusType;
    progress @2 :UInt8;                  # 0-100 percentage
    startedAt @3 :UInt64;                # Unix timestamp
    completedAt @4 :UInt64;              # Unix timestamp
    encryptedResult @5 :Data;             # Encrypted result (if completed)
    errorMessage @6 :Text;               # Error details (if failed)
}

enum TaskStatusType {
    pending @0;
    running @1;
    completed @2;
    failed @3;
    cancelled @4;
}

# ==================== Attestation ====================

# Attestation request
struct AttestationRequest {
    peerId @0 :Text;
    nonce @1 :Data;                      # 32-byte freshness nonce
    TeeType @2 :TeeType;
}

# Attestation response with hardware-signed quote
struct AttestationResponse {
    quote @0 :Data;                      # Hardware-signed attestation quote
    enclavePubkey @1 :Data;              # Enclave's public key
    enclaveMeasurement @2 :Data;         # MRENCLAVE measurement
    signature @3 :Data;                  # Signature over quote
    timestamp @4 :UInt64;
}

# ==================== Enclave Management ====================

# Enclave information
struct EnclaveInfo {
    id @0 :Data;                         # Enclave unique ID
    teeType @1 :TeeType;
    measurement @2 :Data;                # MRENCLAVE or equivalent
    maxMemoryMb @3 :UInt32;
    availableMemoryMb @4 :UInt32;
    cpuCount @5 :UInt8;
    status @6 :EnclaveStatus;
}

enum EnclaveStatus {
    initializing @0;
    ready @1;
    busy @2;
    error @3;
}

# Enclave creation request
struct EnclaveCreateRequest {
    taskId @0 :Data;
    wasmModuleHash @1 :Data;             # Expected hash of WASM module
    maxMemoryMb @2 :UInt32;
}

# Enclave creation response
struct EnclaveCreateResponse {
    enclaveId @0 :Data;
    status @1 :EnclaveStatus;
    errorMessage @2 :Text;
}

# ==================== Compute Node ====================

# Compute node information
struct ComputeNode {
    peerId @0 :Text;
    multiaddrs @1 :List(Text);
    capabilities @2 :NodeCapabilities;
    reputation @3 :Float32;
}

struct NodeCapabilities {
    supportedTeeTypes @0 :List(TeeType);
    maxEnclaveSizeMb @1 :UInt32;
    availableMemoryMb @2 :UInt32;
    cpuCores @3 :UInt8;
    currentLoad @4 :Float32;             # 0.0 to 1.0
    activeTaskCount @5 :UInt32;
}

# Node resource availability query
struct ResourceQuery {
    minMemoryMb @0 :UInt32;
    requiredTeeType @1 :TeeType;
    maxLoad @2 :Float32;
}

# ==================== Encrypted Tunnel ====================

# Tunnel establishment request
struct TunnelRequest {
    taskId @0 :Data;
    sourcePeerId @1 :Text;
    targetPeerId @2 :Text;
    nonce @3 :Data;
}

# Tunnel establishment response
struct TunnelResponse {
    tunnelId @0 :Data;
    sessionKey @1 :Data;                 # Encrypted session key
    status @2 :TunnelStatus;
}

enum TunnelStatus {
    established @0;
    rejected @1;
    timeout @2;
}

# ==================== Client Protocol Messages ====================

# Generic request wrapper
struct ClientRequest {
    requestId @0 :Data;                  # 32-byte unique request ID
    timestamp @1 :UInt64;
    sequence @2 :UInt64;
    union {
        submitTask @3 :TaskSubmission;
        getTaskStatus @4 :TaskStatusQuery;
        cancelTask @5 :TaskCancelRequest;
        requestAttestation @6 :AttestationRequest;
        queryPeers @7 :PeerQuery;
        getPeerStatus @8 :PeerStatusQuery;
    }
}

# Task status query
struct TaskStatusQuery {
    taskId @0 :Data;
}

# Task cancel request
struct TaskCancelRequest {
    taskId @0 :Data;
}

# Peer query
struct PeerQuery {
    resourceQuery @0 :ResourceQuery;
    limit @1 :UInt32;
}

# Peer status query
struct PeerStatusQuery {
    peerId @0 :Text;
}

# Generic response wrapper
struct ClientResponse {
    requestId @0 :Data;
    timestamp @1 :UInt64;
    success @2 :Bool;
    errorMessage @3 :Text;
    union {
        taskSubmission @4 :TaskSubmissionResponse;
        taskStatus @5 :TaskStatus;
        attestation @6 :AttestationResponse;
        peerList @7 :PeerListResponse;
        peerStatus @8 :PeerStatusResponse;
    }
}

struct TaskSubmissionResponse {
    taskId @0 :Data;
    assignedNode @1 :Text;
    estimatedCompletion @2 :UInt64;
}

struct PeerListResponse {
    nodes @0 :List(ComputeNode);
    totalCount @1 :UInt32;
}

struct PeerStatusResponse {
    node @0 :ComputeNode;
}

# ==================== Error Handling ====================

struct ErrorResponse {
    errorCode @0 :ErrorCode;
    message @1 :Text;
    details @2 :Text;
    retryAfterMs @3 :UInt32;
}

enum ErrorCode {
    networkError @0;
    attestationFailed @1;
    cryptoError @2;
    taskExecutionFailed @3;
    resourceUnavailable @4;
    invalidRequest @5;
    timeout @6;
    enclaveError @7;
    wasmError @8;
}

# ==================== Health and Monitoring ====================

# Health check request
struct HealthCheckRequest {
    includeMetrics @0 :Bool;
}

# Health check response
struct HealthCheckResponse {
    healthy @0 :Bool;
    version @1 :Text;
    uptimeSeconds @2 :UInt64;
    activeTasks @3 :UInt32;
    activeEnclaves @4 :UInt32;
    memoryUsedMb @5 :UInt32;
    cpuUsage @6 :Float32;
}

# Metrics for monitoring
struct NodeMetrics {
    timestamp @0 :UInt64;
    peerId @1 :Text;
    tasksSubmitted @2 :UInt64;
    tasksCompleted @3 :UInt64;
    tasksFailed @4 :UInt64;
    averageExecutionTimeMs @5 :Float64;
    bytesProcessed @6 :UInt64;
}

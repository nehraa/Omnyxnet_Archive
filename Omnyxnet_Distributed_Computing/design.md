# Design Document: Distributed Mist Computing Framework

## Overview

The Distributed Mist Computing Framework enables secure, decentralized task execution across edge nodes using confidential computing. The system implements a "Blind Compute" protocol where WASM modules operate on data decrypted only inside hardware-backed Trusted Execution Environments (TEEs). The framework consists of three primary components:

1. **Executor (Rust + Wasmtime + TEE)**: Manages WASM execution in Intel SGX or AMD SEV-SNP enclaves
2. **Web Client (TypeScript/React + js-libp2p)**: Browser-based interface for task submission and monitoring
3. **Native Client (Rust/Go/C++ + libp2p)**: Desktop application for task submission and programmatic integration

All client types implement a common Client Protocol interface, enabling consistent interaction with the framework regardless of the client implementation. The framework leverages the P2P Network Layer (designed separately) for all networking operations, focusing purely on secure execution and multi-platform user interaction.

## Architecture

### System Architecture

```mermaid
graph TB
    subgraph "Client Layer"
        subgraph "Web Client"
            WC[Web Client<br/>TypeScript/React]
            JSLIBP2P[js-libp2p]
            WEBCRYPTO[WebCrypto API]
            WC --> JSLIBP2P
            WC --> WEBCRYPTO
        end
        
        subgraph "Native Client"
            NC[Native Client<br/>Rust/Go/C++]
            LIBP2P[libp2p]
            NATIVECRYPTO[Native Crypto<br/>ring/OpenSSL]
            NC --> LIBP2P
            NC --> NATIVECRYPTO
        end
    end
    
    subgraph "Client Protocol Interface"
        CP[Client Protocol<br/>Task Submission<br/>Attestation<br/>Monitoring]
    end
    
    WC -.->|implements| CP
    NC -.->|implements| CP
    
    subgraph "P2P Network Layer"
        NET[Network Library<br/>Go + Python ML]
    end
    
    subgraph "Compute Node 1"
        EXEC1[Executor<br/>Rust]
        TEE1[TEE Enclave<br/>SGX/SEV-SNP]
        WT1[Wasmtime]
        WASM1[WASM Module]
        
        EXEC1 --> TEE1
        TEE1 --> WT1
        WT1 --> WASM1
    end
    
    subgraph "Compute Node 2"
        EXEC2[Executor<br/>Rust]
        TEE2[TEE Enclave<br/>SGX/SEV-SNP]
        WT2[Wasmtime]
        WASM2[WASM Module]
        
        EXEC2 --> TEE2
        TEE2 --> WT2
        WT2 --> WASM2
    end
    
    JSLIBP2P <-->|P2P| NET
    LIBP2P <-->|P2P| NET
    NET <-->|Task Routing| EXEC1
    NET <-->|Task Routing| EXEC2
    
    TEE1 <-.->|Encrypted Tunnel| TEE2
    
    style TEE1 fill:#f9f,stroke:#333,stroke-width:3px
    style TEE2 fill:#f9f,stroke:#333,stroke-width:3px
    style WASM1 fill:#ff9,stroke:#333,stroke-width:2px
    style WASM2 fill:#ff9,stroke:#333,stroke-width:2px
    style CP fill:#9ff,stroke:#333,stroke-width:2px
```

### Task Execution Flow

```mermaid
sequenceDiagram
    participant User
    participant Client as Client<br/>(Web or Native)
    participant NET as Network Layer
    participant EXEC as Executor
    participant TEE as TEE Enclave
    participant WT as Wasmtime
    
    User->>Client: Submit Task + WASM + Data
    Client->>NET: Query Available Peers
    NET-->>Client: Peer List with Resources
    
    Client->>EXEC: Request Attestation
    EXEC->>TEE: Generate Quote
    TEE-->>EXEC: Hardware-Signed Quote
    EXEC-->>Client: Attestation Quote
    
    Client->>Client: Verify Quote
    Client->>Client: Wrap Session Key with Enclave PubKey
    Client->>Client: Encrypt Task Data
    
    Client->>NET: Send Encrypted Task
    NET->>EXEC: Route Task
    
    EXEC->>TEE: Create Enclave
    EXEC->>TEE: Load WASM Module
    TEE->>TEE: Decrypt Task Data
    TEE->>WT: Initialize Wasmtime
    WT->>WT: Execute WASM
    WT-->>TEE: Result
    TEE->>TEE: Encrypt Result
    TEE-->>EXEC: Encrypted Result
    
    EXEC->>NET: Send Result
    NET->>Client: Deliver Result
    Client->>Client: Decrypt Result
    Client-->>User: Display Result
    
    EXEC->>TEE: Destroy Enclave
```


## Components and Interfaces

### Client Protocol Interface

The Client Protocol defines a standardized interface that all client implementations must follow. This abstraction enables multiple client types (web, native, mobile, etc.) to interact with the framework consistently.

#### Core Operations

```typescript
interface ClientProtocol {
  // Task Management
  submitTask(task: Task): Promise<TaskId>
  getTaskStatus(taskId: TaskId): Promise<TaskStatus>
  cancelTask(taskId: TaskId): Promise<void>
  getTaskResult(taskId: TaskId): Promise<EncryptedResult>
  
  // Network Operations
  queryPeers(): Promise<PeerInfo[]>
  getPeerStatus(peerId: PeerId): Promise<PeerStatus>
  
  // Attestation
  requestAttestation(peerId: PeerId): Promise<AttestationQuote>
  verifyAttestation(quote: AttestationQuote): Promise<EnclavePublicKey>
  
  // Cryptography
  encryptTaskData(data: Uint8Array, enclavePubKey: PublicKey): Promise<EncryptedData>
  decryptResult(encryptedResult: EncryptedResult, privateKey: PrivateKey): Promise<Uint8Array>
}
```

### Web Client Implementation

The Web Client implements the Client Protocol using browser-native technologies:

**Technology Stack:**
- React + TypeScript for UI
- js-libp2p for P2P networking in the browser
- WebCrypto API for cryptographic operations
- WebAssembly for attestation verification

**Key Components:**
- `TaskSubmissionForm`: UI for uploading WASM modules and specifying task parameters
- `NetworkMonitor`: Real-time visualization of peer network topology
- `TaskDashboard`: Display of submitted tasks with status and results
- `AttestationVerifier`: WebAssembly-based quote verification
- `P2PManager`: js-libp2p integration for browser-based P2P connectivity

**Browser Limitations:**
- Limited to WebCrypto API capabilities
- Cannot access native TEE features
- Subject to browser security policies (CORS, CSP)
- Performance constraints compared to native implementations

### Native Client Implementation

The Native Client implements the Client Protocol using native system capabilities:

**Technology Stack:**
- Rust, Go, or C++ for implementation
- Native libp2p for P2P networking
- Native crypto libraries (ring for Rust, OpenSSL for C++/Go)
- Native TEE SDKs (optional, for client-side enclaves)

**Key Components:**
- `CLI Interface`: Command-line tool for task submission and monitoring
- `Programmatic API`: Library interface for integration with other applications
- `P2PManager`: Native libp2p integration
- `AttestationVerifier`: Native implementation using crypto libraries
- `TaskManager`: Local task tracking and result caching

**Native Advantages:**
- Full access to system resources
- Better performance for cryptographic operations
- Can leverage native TEE features if available
- No browser security restrictions
- Suitable for automation and scripting

### Client Protocol Wire Format

All clients communicate with the network using a common wire format:

```rust
// Task submission message
struct TaskSubmission {
    task_id: [u8; 32],
    wasm_module: Vec<u8>,
    encrypted_data: Vec<u8>,
    resource_requirements: ResourceRequirements,
    enclave_pubkey_hash: [u8; 32],
}

// Attestation request
struct AttestationRequest {
    peer_id: PeerId,
    nonce: [u8; 32],
}

// Attestation response
struct AttestationResponse {
    quote: Vec<u8>,
    enclave_pubkey: Vec<u8>,
    signature: Vec<u8>,
}

// Task status query
struct TaskStatusQuery {
    task_id: [u8; 32],
}

// Task status response
enum TaskStatus {
    Pending,
    Running { progress: u8 },
    Completed { encrypted_result: Vec<u8> },
    Failed { error: String },
}
```

## Data Models

### Task Structure

```rust
struct Task {
    id: TaskId,
    wasm_module: Vec<u8>,
    encrypted_input: Vec<u8>,
    resource_requirements: ResourceRequirements,
    issuer_pubkey: PublicKey,
    created_at: Timestamp,
}

struct ResourceRequirements {
    max_memory_mb: u32,
    max_execution_time_ms: u32,
    required_tee_type: TeeType,
}

enum TeeType {
    IntelSGX,
    AmdSevSnp,
    Any,
}
```

### Attestation Data

```rust
struct AttestationQuote {
    quote_bytes: Vec<u8>,
    enclave_measurement: [u8; 32],
    platform_info: PlatformInfo,
    enclave_pubkey: PublicKey,
    signature: Signature,
}

struct PlatformInfo {
    tee_type: TeeType,
    cpu_svn: u16,
    platform_id: [u8; 16],
}
```

### Network Peer Information

```rust
struct PeerInfo {
    peer_id: PeerId,
    multiaddrs: Vec<Multiaddr>,
    available_resources: ResourceAvailability,
    tee_capabilities: TeeCapabilities,
    reputation_score: f32,
}

struct ResourceAvailability {
    available_memory_mb: u32,
    cpu_cores: u8,
    current_load: f32,
}

struct TeeCapabilities {
    supported_tee_types: Vec<TeeType>,
    max_enclave_size_mb: u32,
}
```

## Error Handling

### Client-Side Error Handling

All client implementations must handle these error categories:

1. **Network Errors**
   - Peer unreachable
   - Connection timeout
   - Message delivery failure
   - Network partition

2. **Attestation Errors**
   - Invalid quote signature
   - Enclave measurement mismatch
   - Expired attestation
   - Unsupported TEE type

3. **Cryptographic Errors**
   - Key generation failure
   - Encryption/decryption failure
   - Invalid signature
   - Certificate validation failure

4. **Task Execution Errors**
   - WASM validation failure
   - Resource limit exceeded
   - Task timeout
   - Enclave creation failure

### Error Response Format

```rust
struct ErrorResponse {
    error_code: ErrorCode,
    message: String,
    details: Option<ErrorDetails>,
    retry_after: Option<Duration>,
}

enum ErrorCode {
    NetworkError,
    AttestationFailed,
    CryptoError,
    TaskExecutionFailed,
    ResourceUnavailable,
    InvalidRequest,
}
```

## Testing Strategy

### Unit Testing

**Executor Tests:**
- Wasmtime instance lifecycle management
- TEE enclave creation and destruction
- WASM module validation
- Resource limit enforcement
- Cryptographic operations within enclaves

**Client Protocol Tests:**
- Message serialization/deserialization
- Protocol state machine transitions
- Error handling for all failure modes

**Web Client Tests:**
- React component rendering
- WebCrypto API integration
- js-libp2p connectivity
- Attestation verification in browser

**Native Client Tests:**
- CLI argument parsing
- Programmatic API usage
- Native libp2p connectivity
- Native crypto library integration

### Property-Based Testing

A property is a characteristic or behavior that should hold true across all valid executions of a system—essentially, a formal statement about what the system should do. Properties serve as the bridge between human-readable specifications and machine-verifiable correctness guarantees.

**Property 1: Task Submission Consistency**
*For any* valid task and any client implementation (web or native), submitting the task should result in a unique task ID being returned, and querying that task ID should return a valid status.
**Validates: Requirements 9.1, 9.2, 17.5**

**Property 2: Attestation Verification Determinism**
*For any* attestation quote, verifying it with the same known-good measurements should produce the same result (pass or fail) regardless of client type.
**Validates: Requirements 4.4, 20.3**

**Property 3: Encryption Round-Trip**
*For any* task data, encrypting with an enclave public key and then decrypting with the corresponding private key should produce the original data.
**Validates: Requirements 14.1, 14.5**

**Property 4: Client Protocol Compatibility**
*For any* message sent by a web client, a native client should be able to parse and process it correctly, and vice versa.
**Validates: Requirements 10.1, 10.2**

**Property 5: Resource Requirement Validation**
*For any* task with resource requirements, if a peer reports sufficient resources, the task should be accepted; if insufficient, it should be rejected or queued.
**Validates: Requirements 12.1, 12.2, 16.2**

**Property 6: Network Peer Discovery Consistency**
*For any* network state, querying peers from different client types should return consistent peer lists (accounting for network propagation delays).
**Validates: Requirements 18.1, 18.2**

**Property 7: Task Status Monotonicity**
*For any* task, the status should progress monotonically (pending → running → completed/failed), never regressing to earlier states.
**Validates: Requirements 9.3, 19.2**

**Property 8: Enclave Memory Isolation**
*For any* data decrypted inside an enclave, attempting to read that memory from the host should fail or return encrypted data.
**Validates: Requirements 3.2, 7.2**

**Property 9: Attestation Freshness**
*For any* attestation request with a nonce, the returned quote should include that nonce, preventing replay attacks.
**Validates: Requirements 4.3**

**Property 10: Multi-Client Task Monitoring**
*For any* task submitted by one client instance, another client instance with the same credentials should be able to query and retrieve the task status and results.
**Validates: Requirements 19.1, 19.4**

### Integration Testing

- End-to-end task submission from web client to executor
- End-to-end task submission from native client to executor
- Cross-client compatibility (task submitted by web client, monitored by native client)
- Network partition recovery
- Attestation workflow with real TEE hardware
- Multi-peer task routing and load balancing

### Performance Testing

- Task submission latency (web vs native client)
- Attestation verification time (browser vs native)
- Concurrent task throughput
- Network peer discovery time
- Memory usage under load
- WASM execution overhead in TEE

### Security Testing

- Attestation quote tampering detection
- Man-in-the-middle attack resistance
- Side-channel attack resistance
- Malicious WASM module rejection
- Resource exhaustion attack mitigation
- Enclave compromise detection

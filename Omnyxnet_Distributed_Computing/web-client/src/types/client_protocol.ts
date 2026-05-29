/**
 * Client Protocol Interface for Distributed Mist Computing Framework
 * TypeScript/React Web Client Implementation
 */

// ==================== Task Management ====================

export interface TaskSubmission {
  wasmModule: Uint8Array;
  inputData: Uint8Array;
  resourceRequirements: ResourceRequirements;
  targetPeerId?: string;
}

export interface ResourceRequirements {
  maxMemoryMb: number;
  maxExecutionTimeMs: number;
  requiredTeeType: TeeType;
  priority: number;
}

export type TeeType = 'intel_sgx' | 'amd_sev_snp' | 'any';

export interface TaskStatus {
  taskId: string;
  status: TaskStatusType;
  progress: number;
  startedAt?: number;
  completedAt?: number;
  encryptedResult?: Uint8Array;
  errorMessage?: string;
}

export type TaskStatusType = 'pending' | 'running' | 'completed' | 'failed' | 'cancelled';

export interface TaskSubmissionResult {
  taskId: string;
  assignedNode: string;
  estimatedCompletion: number;
}

// ==================== Attestation ====================

export interface AttestationRequest {
  peerId: string;
  nonce: Uint8Array;
  teeType: TeeType;
}

export interface AttestationResponse {
  quote: Uint8Array;
  enclavePubkey: Uint8Array;
  enclaveMeasurement: Uint8Array;
  signature: Uint8Array;
  timestamp: number;
}

export interface AttestationResult {
  valid: boolean;
  enclavePubkey: Uint8Array;
  error?: string;
}

// ==================== Network ====================

export interface PeerInfo {
  peerId: string;
  multiaddrs: string[];
  connected: boolean;
  capabilities: NodeCapabilities;
  reputation: number;
}

export interface NodeCapabilities {
  supportedTeeTypes: TeeType[];
  maxEnclaveSizeMb: number;
  availableMemoryMb: number;
  cpuCores: number;
  currentLoad: number;
  activeTaskCount: number;
}

export interface ResourceQuery {
  minMemoryMb: number;
  requiredTeeType: TeeType;
  maxLoad: number;
}

export interface PeerListResult {
  nodes: PeerInfo[];
  totalCount: number;
}

// ==================== Client Protocol Interface ====================

export interface ClientProtocol {
  // Task Management
  submitTask(task: TaskSubmission): Promise<string>;
  getTaskStatus(taskId: string): Promise<TaskStatus>;
  cancelTask(taskId: string): Promise<void>;
  getTaskResult(taskId: string): Promise<Uint8Array>;

  // Network Operations
  queryPeers(query?: ResourceQuery): Promise<PeerListResult>;
  getPeerStatus(peerId: string): Promise<PeerInfo>;

  // Attestation
  requestAttestation(peerId: string): Promise<AttestationResponse>;
  verifyAttestation(attestation: AttestationResponse, knownMeasurements: string[]): Promise<AttestationResult>;

  // Cryptography
  encryptTaskData(data: Uint8Array, enclavePubKey: Uint8Array): Promise<{ encryptedData: Uint8Array; encryptedKey: Uint8Array }>;
  decryptResult(encryptedResult: Uint8Array): Promise<Uint8Array>;

  // Lifecycle
  connect(): Promise<void>;
  disconnect(): Promise<void>;
  isConnected(): boolean;
}

// ==================== Error Handling ====================

export interface ErrorResponse {
  errorCode: ErrorCode;
  message: string;
  details?: string;
  retryAfterMs?: number;
}

export type ErrorCode = 
  | 'networkError'
  | 'attestationFailed'
  | 'cryptoError'
  | 'taskExecutionFailed'
  | 'resourceUnavailable'
  | 'invalidRequest'
  | 'timeout'
  | 'enclaveError'
  | 'wasmError';

// ==================== Health Monitoring ====================

export interface HealthCheckResponse {
  healthy: boolean;
  version: string;
  uptimeSeconds: number;
  activeTasks: number;
  activeEnclaves: number;
  memoryUsedMb: number;
  cpuUsage: number;
}

// ==================== Event Types ====================

export interface TaskEvent {
  taskId: string;
  status: TaskStatusType;
  progress: number;
  timestamp: number;
}

export interface PeerEvent {
  peerId: string;
  connected: boolean;
  timestamp: number;
}

// ==================== Web Client Specific ====================

export interface ClientConfig {
  bootstrapPeers: string[];
  listenAddresses: string[];
  keyPair?: CryptoKeyPair;
}

export interface NetworkTopology {
  peers: PeerInfo[];
  connections: Connection[];
  centralNode?: string;
}

export interface Connection {
  from: string;
  to: string;
  latency?: number;
}

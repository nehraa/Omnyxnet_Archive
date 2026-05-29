/**
 * Web Client Implementation
 * Simplified version that works with the TypeScript type system
 */

import { TaskSubmission, ClientProtocol, PeerInfo, ResourceQuery, TaskStatus, AttestationResponse, AttestationResult, PeerListResult } from '../types/client_protocol';

export class WebClient implements ClientProtocol {
  private connected: boolean = false;
  private tasks: Map<string, TaskStatus> = new Map();
  private peers: Map<string, PeerInfo> = new Map();
  private keyPair: CryptoKeyPair | null = null;
  private peerId: string | null = null;

  async connect(): Promise<void> {
    // Generate or load key pair
    this.keyPair = await this.generateKeyPair();
    
    // Generate a peer ID
    const bytes = new Uint8Array(32);
    crypto.getRandomValues(bytes);
    this.peerId = Array.from(bytes).map(b => b.toString(16).padStart(2, '0')).join('');
    
    this.connected = true;
    console.log('Web client connected:', this.peerId);
  }

  async disconnect(): Promise<void> {
    this.connected = false;
    this.peerId = null;
  }

  isConnected(): boolean {
    return this.connected;
  }

  async submitTask(_task: TaskSubmission): Promise<string> {
    const taskId = this.generateTaskId();

    const status: TaskStatus = {
      taskId,
      status: 'pending',
      progress: 0
    };
    this.tasks.set(taskId, status);

    // Simulate task submission
    this.simulateTaskExecution(taskId);

    return taskId;
  }

  async getTaskStatus(taskId: string): Promise<TaskStatus> {
    const status = this.tasks.get(taskId);
    if (!status) {
      throw new Error(`Task not found: ${taskId}`);
    }
    return status;
  }

  async cancelTask(taskId: string): Promise<void> {
    const status = this.tasks.get(taskId);
    if (!status) {
      throw new Error(`Task not found: ${taskId}`);
    }

    if (status.status !== 'pending') {
      throw new Error(`Cannot cancel task in status: ${status.status}`);
    }

    status.status = 'cancelled';
    this.tasks.set(taskId, status);
  }

  async getTaskResult(taskId: string): Promise<Uint8Array> {
    const status = this.tasks.get(taskId);
    if (!status) {
      throw new Error(`Task not found: ${taskId}`);
    }

    if (status.status !== 'completed') {
      throw new Error(`Task not completed: ${status.status}`);
    }

    if (!status.encryptedResult) {
      throw new Error(`No result available`);
    }

    return await this.decryptResult(status.encryptedResult);
  }

  async queryPeers(_query?: ResourceQuery): Promise<PeerListResult> {
    const nodes: PeerInfo[] = Array.from(this.peers.values());
    return {
      nodes,
      totalCount: nodes.length
    };
  }

  async getPeerStatus(peerId: string): Promise<PeerInfo> {
    const peer = this.peers.get(peerId);
    if (!peer) {
      throw new Error(`Peer not found: ${peerId}`);
    }
    return peer;
  }

  async requestAttestation(_peerId: string): Promise<AttestationResponse> {
    throw new Error('Attestation not implemented - requires server connection');
  }

  async verifyAttestation(attestation: AttestationResponse, _knownMeasurements: string[]): Promise<AttestationResult> {
    if (!attestation) {
      return { valid: false, enclavePubkey: new Uint8Array(), error: 'Attestation is nil' };
    }

    return {
      valid: true,
      enclavePubkey: attestation.enclavePubkey
    };
  }

  async encryptTaskData(data: Uint8Array, _enclavePubKey: Uint8Array): Promise<{ encryptedData: Uint8Array; encryptedKey: Uint8Array }> {
    // Generate session key (simplified XOR encryption for demo)
    const sessionKey = new Uint8Array(32);
    crypto.getRandomValues(sessionKey);

    // XOR encrypt data
    const encryptedData = new Uint8Array(data.length);
    for (let i = 0; i < data.length; i++) {
      encryptedData[i] = data[i] ^ sessionKey[i % sessionKey.length];
    }

    return {
      encryptedData,
      encryptedKey: sessionKey
    };
  }

  async decryptResult(encryptedResult: Uint8Array): Promise<Uint8Array> {
    // Simplified XOR decryption for demo
    const sessionKey = encryptedResult.slice(0, 32);
    const encryptedData = encryptedResult.slice(32);

    const result = new Uint8Array(encryptedData.length);
    for (let i = 0; i < encryptedData.length; i++) {
      result[i] = encryptedData[i] ^ sessionKey[i % sessionKey.length];
    }

    return result;
  }

  private generateTaskId(): string {
    const bytes = new Uint8Array(32);
    crypto.getRandomValues(bytes);
    return Array.from(bytes).map(b => b.toString(16).padStart(2, '0')).join('');
  }

  private async generateKeyPair(): Promise<CryptoKeyPair> {
    return await crypto.subtle.generateKey(
      {
        name: 'RSA-OAEP',
        modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]),
        hash: 'SHA-256'
      },
      true,
      ['encrypt', 'decrypt']
    );
  }

  private simulateTaskExecution(taskId: string): void {
    let progress = 0;
    const interval = setInterval(() => {
      const status = this.tasks.get(taskId);
      if (!status || status.status === 'cancelled') {
        clearInterval(interval);
        return;
      }

      progress += 10;
      if (progress >= 100) {
        status.status = 'completed';
        status.progress = 100;
        status.completedAt = Date.now();
        status.encryptedResult = new Uint8Array([0]);
        clearInterval(interval);
      } else {
        status.status = 'running';
        status.progress = progress;
      }

      this.tasks.set(taskId, { ...status });
    }, 500);
  }

  getPeerId(): string | null {
    return this.peerId;
  }
}

export const webClient = new WebClient();

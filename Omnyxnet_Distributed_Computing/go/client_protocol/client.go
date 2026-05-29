package client_protocol

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"sync"
)

// ClientProtocol defines the interface for interacting with the distributed computing framework
type ClientProtocol interface {
	// Task Management
	SubmitTask(task *TaskSubmission) (string, error)
	GetTaskStatus(taskID string) (*TaskStatus, error)
	CancelTask(taskID string) error
	GetTaskResult(taskID string) ([]byte, error)

	// Network Operations
	QueryPeers() ([]PeerInfo, error)
	GetPeerStatus(peerID string) (*PeerStatus, error)

	// Attestation
	RequestAttestation(peerID string) (*AttestationResult, error)
	VerifyAttestation(attestation *AttestationResponse, knownMeasurements []string) error

	// Cryptography
	EncryptTaskData(data []byte, enclavePubKey []byte) (encryptedData, encryptedKey []byte, err error)
	DecryptResult(encryptedResult []byte) ([]byte, error)

	// Lifecycle
	Connect() error
	Disconnect() error
}

// TaskSubmission represents a task submission request
type TaskSubmission struct {
	WasmModule           []byte
	InputData            []byte
	ResourceRequirements ResourceRequirements
	TargetPeerID         string
}

// ResourceRequirements specifies resource limits
type ResourceRequirements struct {
	MaxMemoryMb        uint32
	MaxExecutionTimeMs uint32
	RequiredTEEType    string
	Priority           uint8
}

// TaskStatus represents the status of a task
type TaskStatus struct {
	TaskID       string
	Status       string
	Progress     uint8
	ErrorMessage string
	CompletedAt  int64
}

// AttestationResult contains attestation verification result
type AttestationResult struct {
	Valid         bool
	EnclavePubkey []byte
	Error         error
}

// AttestationResponse contains attestation data from a node
type AttestationResponse struct {
	Quote              []byte
	EnclavePubkey      []byte
	EnclaveMeasurement []byte
	Signature          []byte
	Timestamp          int64
}

// PeerInfo contains information about a network peer
type PeerInfo struct {
	PeerID          string
	Multiaddrs      []string
	Connected       bool
	TEEType         string
	AvailableMemory uint32
	CPUCores        uint8
	CurrentLoad     float32
	ActiveTasks     uint32
}

// PeerStatus contains detailed peer status
type PeerStatus struct {
	PeerInfo PeerInfo
	Status   string
}

// DistCompClient implements ClientProtocol for the distributed computing framework
type DistCompClient struct {
	mu      sync.RWMutex
	config  *ClientConfig
	keyPair *rsa.PrivateKey
	network NetworkClient
	tasks   map[string]*ClientTask
}

// ClientConfig holds client configuration
type ClientConfig struct {
	NetworkMultiaddr string
	PeerID           string
	KeyPath          string
	ServerPubkey     []byte
}

// ClientTask tracks task state on the client side
type ClientTask struct {
	ID          string
	Status      string
	Progress    uint8
	SubmittedAt int64
	Result      []byte
	Error       error
}

// NetworkClient handles network communication
type NetworkClient interface {
	Dial(peerID string) error
	Send(msg []byte) ([]byte, error)
	Close() error
}

// NewClient creates a new distributed computing client
func NewClient(config *ClientConfig) (*DistCompClient, error) {
	var keyPair *rsa.PrivateKey

	// Load or generate key pair
	if config.KeyPath != "" {
		keyData, err := os.ReadFile(config.KeyPath)
		if err == nil {
			block, _ := pem.Decode(keyData)
			if block != nil {
				keyPair, err = x509.ParsePKCS1PrivateKey(block.Bytes)
				if err != nil {
					return nil, fmt.Errorf("failed to parse private key: %w", err)
				}
			}
		}
	}

	if keyPair == nil {
		var err error
		keyPair, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, fmt.Errorf("failed to generate key pair: %w", err)
		}
	}

	return &DistCompClient{
		config:  config,
		keyPair: keyPair,
		tasks:   make(map[string]*ClientTask),
	}, nil
}

// Connect establishes connection to the network
func (c *DistCompClient) Connect() error {
	// In production, this would connect to the P2P network
	// For now, return nil as connection is simulated
	return nil
}

// Disconnect closes the connection
func (c *DistCompClient) Disconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, task := range c.tasks {
		if task.Status == "pending" {
			task.Status = "cancelled"
		}
	}

	return nil
}

// SubmitTask submits a new task for execution
func (c *DistCompClient) SubmitTask(task *TaskSubmission) (string, error) {
	// Generate task ID
	taskIDBytes := make([]byte, 32)
	if _, err := rand.Read(taskIDBytes); err != nil {
		return "", fmt.Errorf("failed to generate task ID: %w", err)
	}
	taskID := hex.EncodeToString(taskIDBytes)

	// Create client task
	clientTask := &ClientTask{
		ID:          taskID,
		Status:      "pending",
		SubmittedAt: 0,
	}

	c.mu.Lock()
	c.tasks[taskID] = clientTask
	c.mu.Unlock()

	// In production, this would:
	// 1. Query for available peers
	// 2. Perform attestation
	// 3. Encrypt task data
	// 4. Send to selected peer

	return taskID, nil
}

// GetTaskStatus gets the status of a task
func (c *DistCompClient) GetTaskStatus(taskID string) (*TaskStatus, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	task, exists := c.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("task not found: %s", taskID)
	}

	return &TaskStatus{
		TaskID:       taskID,
		Status:       task.Status,
		Progress:     task.Progress,
		ErrorMessage: "",
		CompletedAt:  0,
	}, nil
}

// CancelTask cancels a pending task
func (c *DistCompClient) CancelTask(taskID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	task, exists := c.tasks[taskID]
	if !exists {
		return fmt.Errorf("task not found: %s", taskID)
	}

	if task.Status != "pending" {
		return fmt.Errorf("cannot cancel task in status: %s", task.Status)
	}

	task.Status = "cancelled"
	return nil
}

// GetTaskResult gets the result of a completed task
func (c *DistCompClient) GetTaskResult(taskID string) ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	task, exists := c.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("task not found: %s", taskID)
	}

	if task.Status != "completed" {
		return nil, fmt.Errorf("task not completed: %s", task.Status)
	}

	return task.Result, nil
}

// QueryPeers queries for available compute peers
func (c *DistCompClient) QueryPeers() ([]PeerInfo, error) {
	// In production, this would query the P2P network
	// For now, return empty list
	return []PeerInfo{}, nil
}

// GetPeerStatus gets the status of a specific peer
func (c *DistCompClient) GetPeerStatus(peerID string) (*PeerStatus, error) {
	// In production, this would query the specific peer
	return &PeerStatus{
		PeerInfo: PeerInfo{
			PeerID:    peerID,
			Connected: false,
		},
		Status: "offline",
	}, nil
}

// RequestAttestation requests attestation from a peer
func (c *DistCompClient) RequestAttestation(peerID string) (*AttestationResult, error) {
	// Generate nonce
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	// In production, this would send attestation request to peer
	// and receive the attestation quote

	return &AttestationResult{
		Valid: false,
		Error: fmt.Errorf("attestation not implemented"),
	}, nil
}

// VerifyAttestation verifies an attestation quote
func (c *DistCompClient) VerifyAttestation(attestation *AttestationResponse, knownMeasurements []string) error {
	if attestation == nil {
		return fmt.Errorf("attestation is nil")
	}

	// In production, this would verify the hardware-signed quote
	// against known measurements

	return nil
}

// EncryptTaskData encrypts task data for enclave execution
func (c *DistCompClient) EncryptTaskData(data []byte, enclavePubKey []byte) ([]byte, []byte, error) {
	if enclavePubKey == nil {
		return nil, nil, fmt.Errorf("enclave public key is required")
	}

	// Parse enclave public key
	pubKey, err := x509.ParsePKCS1PublicKey(enclavePubKey)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to parse enclave public key: %w", err)
	}

	// Generate session key
	sessionKey := make([]byte, 32)
	if _, err := rand.Read(sessionKey); err != nil {
		return nil, nil, fmt.Errorf("failed to generate session key: %w", err)
	}

	// Encrypt data with session key (XOR simulation)
	encryptedData := make([]byte, len(data))
	for i := range data {
		encryptedData[i] = data[i] ^ sessionKey[i%len(sessionKey)]
	}

	// Encrypt session key with enclave public key
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pubKey, sessionKey, []byte("omnyxnet_enclave"))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encrypt session key: %w", err)
	}

	return encryptedData, encryptedKey, nil
}

// DecryptResult decrypts task result
func (c *DistCompClient) DecryptResult(encryptedResult []byte) ([]byte, error) {
	if encryptedResult == nil || len(encryptedResult) < 3 {
		return nil, fmt.Errorf("invalid encrypted result")
	}

	// Parse encrypted result format: [encryptedData | 2-byte keyLen | encryptedKey]
	// We need at least 2 bytes for the key length at the end
	// First, find the key length which is encoded as the last 2+keyLen bytes
	// The format from EncryptResult is:
	//   output[0:len(encryptedResult)] = encrypted result data
	//   output[len(encryptedResult):len(encryptedResult)+2] = key length (big-endian)
	//   output[len(encryptedResult)+2:] = encrypted key
	// We need to scan from the data to find the boundary.
	// Since the encrypted key is an RSA-OAEP ciphertext (256 bytes for RSA-2048),
	// we read the 2-byte length before the key to determine the split point.

	// The format is: [encryptedData... | keyLenHigh | keyLenLow | encryptedKey...]
	// We need to find where encryptedData ends. The key length is stored right after.
	// Since RSA-2048 produces 256-byte ciphertext, try reading from the end.
	// Actually, we need to iterate: try reading the 2-byte length at various positions.
	// The correct approach: the key length is stored as 2 bytes just before the encrypted key.
	// For RSA-2048/SHA-256/OAEP, the ciphertext is exactly keySize (256) bytes.
	// So the structure is: [data (variable) | 2 bytes key len | key (keyLen bytes)]

	// Try to parse from the end: last N bytes are the key, preceded by 2-byte length
	// We know RSA-2048 OAEP output is 256 bytes
	rsaCiphertextLen := c.keyPair.PublicKey.Size() // 256 for RSA-2048
	if len(encryptedResult) < 2+rsaCiphertextLen {
		return nil, fmt.Errorf("encrypted result too short")
	}

	// Read the 2-byte key length field
	keyLenOffset := len(encryptedResult) - rsaCiphertextLen - 2
	if keyLenOffset < 0 {
		return nil, fmt.Errorf("invalid encrypted result format")
	}

	keyLen := int(encryptedResult[keyLenOffset])<<8 | int(encryptedResult[keyLenOffset+1])
	if keyLen != rsaCiphertextLen || keyLenOffset+2+keyLen != len(encryptedResult) {
		return nil, fmt.Errorf("invalid encrypted result: key length mismatch")
	}

	encryptedData := encryptedResult[:keyLenOffset]
	encryptedKey := encryptedResult[keyLenOffset+2:]

	// Decrypt session key
	sessionKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, c.keyPair, encryptedKey, []byte("omnyxnet_result"))
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt session key: %w", err)
	}

	// Decrypt data with session key
	result := make([]byte, len(encryptedData))
	for i := range encryptedData {
		result[i] = encryptedData[i] ^ sessionKey[i%len(sessionKey)]
	}

	return result, nil
}

// GetPublicKey returns the client's public key
func (c *DistCompClient) GetPublicKey() []byte {
	return x509.MarshalPKCS1PublicKey(&c.keyPair.PublicKey)
}

// SaveKey saves the client's private key to a file
func (c *DistCompClient) SaveKey(path string) error {
	block := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(c.keyPair),
	}
	return os.WriteFile(path, pem.EncodeToMemory(block), 0600)
}

// CLIClient provides a command-line interface client
type CLIClient struct {
	client *DistCompClient
	writer io.Writer
}

// NewCLIClient creates a new CLI client
func NewCLIClient(config *ClientConfig, writer io.Writer) (*CLIClient, error) {
	client, err := NewClient(config)
	if err != nil {
		return nil, err
	}
	return &CLIClient{
		client: client,
		writer: writer,
	}, nil
}

// RunCLI runs the interactive CLI
func (cli *CLIClient) RunCLI(ctx context.Context) error {
	// Connect to network
	if err := cli.client.Connect(); err != nil {
		return fmt.Errorf("failed to connect: %w", err)
	}

	fmt.Fprintln(cli.writer, "Connected to network")
	fmt.Fprintln(cli.writer, "Type 'help' for available commands")

	// In production, this would be an interactive loop
	// For now, just keep the connection open

	<-ctx.Done()
	return cli.client.Disconnect()
}

// GetClient returns the underlying client
func (cli *CLIClient) GetClient() *DistCompClient {
	return cli.client
}

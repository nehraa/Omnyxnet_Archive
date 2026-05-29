package node

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"distcomp/distcomp/config"
	"distcomp/distcomp/enclave"
	"distcomp/distcomp/executor"
	"distcomp/distcomp/task"
)

// NetworkHandle defines the interface for P2P network communication
type NetworkHandle interface {
	Connect(ctx context.Context, addr string) error
	Disconnect(ctx context.Context, peerID string) error
	GetPeers() interface{}
	SendByAddress(ctx context.Context, peerID interface{}, addr uintptr, size int, callback interface{}) error
}

// ComputeNode represents a compute node in the distributed computing framework
type ComputeNode struct {
	mu          sync.RWMutex
	config      *config.Config
	taskManager *task.TaskManager
	enclave     *enclave.BlindComputeEnclave
	wasmRunner  *executor.WasmRunner
	startedAt   time.Time

	// Network integration (will be set from Omnyxnet_Network)
	networkHandle NetworkHandle

	// Callbacks
	OnTaskComplete func(taskID task.TaskID, result []byte)
	OnTaskFail     func(taskID task.TaskID, err error)
}

// NewComputeNode creates a new compute node
func NewComputeNode(cfg *config.Config) (*ComputeNode, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	// Create task manager
	taskMgr := task.NewTaskManager(1000)

	// Create blind compute enclave
	encl, err := enclave.NewBlindComputeEnclave(cfg.EnclaveMaxMemoryMB, cfg.RequireAttestation)
	if err != nil {
		return nil, fmt.Errorf("failed to create enclave: %w", err)
	}

	// Create WASM runner
	wasmRunner, err := executor.NewWasmRunner(cfg.WasmtimeInstanceLimit, cfg.MaxMemoryPerTaskMB)
	if err != nil {
		return nil, fmt.Errorf("failed to create WASM runner: %w", err)
	}

	cn := &ComputeNode{
		config:      cfg,
		taskManager: taskMgr,
		enclave:     encl,
		wasmRunner:  wasmRunner,
		startedAt:   time.Now(),
	}

	return cn, nil
}

// Start starts the compute node
func (cn *ComputeNode) Start(ctx context.Context) error {
	cn.mu.Lock()
	defer cn.mu.Unlock()

	// Set up task status change callback
	cn.taskManager.OnTaskStatusChange = func(taskID task.TaskID, oldStatus, newStatus task.TaskStatus) {
		cn.handleTaskStatusChange(taskID, oldStatus, newStatus)
	}

	// Start task processing loop
	go cn.processTasks(ctx)

	return nil
}

// Stop stops the compute node gracefully
func (cn *ComputeNode) Stop(ctx context.Context) error {
	cn.mu.Lock()
	defer cn.mu.Unlock()

	// Close WASM runner
	if cn.wasmRunner != nil {
		cn.wasmRunner.Close()
	}

	return nil
}

// SubmitTask submits a new task for execution
func (cn *ComputeNode) SubmitTask(wasmModule, encryptedInput, encryptedKey []byte, req task.ResourceRequirements, issuerPubkey, enclaveHash []byte) (*task.Task, error) {
	t, err := task.NewTask(wasmModule, encryptedInput, encryptedKey, req, issuerPubkey, enclaveHash)
	if err != nil {
		return nil, err
	}

	if err := cn.taskManager.Submit(t); err != nil {
		return nil, err
	}

	return t, nil
}

// GetTaskStatus gets the status of a task
func (cn *ComputeNode) GetTaskStatus(taskID task.TaskID) (*task.Task, error) {
	return cn.taskManager.Get(taskID)
}

// CancelTask cancels a pending task
func (cn *ComputeNode) CancelTask(taskID task.TaskID) error {
	return cn.taskManager.Cancel(taskID)
}

// RequestAttestation requests attestation from this node
func (cn *ComputeNode) RequestAttestation(nonce []byte) ([]byte, []byte, []byte, error) {
	em := cn.enclave.GetEnclaveManager()

	// Generate attestation quote
	quote, err := em.GenerateAttestationQuote(nonce)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to generate quote: %w", err)
	}

	// Get public key
	pubKeyBytes, err := em.GetPublicKeyBytes()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to get public key: %w", err)
	}

	// Get measurement
	measurement := em.GetMeasurement()

	return quote, pubKeyBytes, measurement, nil
}

// VerifyAttestation verifies an attestation quote from a remote node
func (cn *ComputeNode) VerifyAttestation(quote, nonce []byte, knownMeasurements []string) (bool, error) {
	em := cn.enclave.GetEnclaveManager()
	result := em.VerifyAttestation(quote, nonce, knownMeasurements)
	return result.Valid, result.Error
}

// GetNodeInfo returns information about this compute node
func (cn *ComputeNode) GetNodeInfo() *NodeInfo {
	cn.mu.RLock()
	defer cn.mu.RUnlock()

	pending, running, completed, failed := cn.taskManager.TaskStats()
	_, maxInstances, _ := cn.wasmRunner.GetStats()

	pubKeyBytes, _ := cn.enclave.GetEnclaveManager().GetPublicKeyBytes()
	pubKeyHash := sha256.Sum256(pubKeyBytes)

	return &NodeInfo{
		PeerID:         hex.EncodeToString(pubKeyHash[:8]),
		UptimeSeconds:  uint64(time.Since(cn.startedAt).Seconds()),
		ActiveTasks:    running,
		PendingTasks:   pending,
		CompletedTasks: completed,
		FailedTasks:    failed,
		MaxConcurrent:  maxInstances,
		TEEType:        cn.config.TEEType.String(),
		PublicKeyHash:  hex.EncodeToString(pubKeyHash[:]),
	}
}

// GetPublicKey returns the node's public key
func (cn *ComputeNode) GetPublicKey() ([]byte, error) {
	return cn.enclave.GetEnclaveManager().GetPublicKeyBytes()
}

// SetNetworkHandle sets the network handle for P2P communication
func (cn *ComputeNode) SetNetworkHandle(handle NetworkHandle) {
	cn.mu.Lock()
	defer cn.mu.Unlock()
	cn.networkHandle = handle
}

func (cn *ComputeNode) processTasks(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
			// Get pending tasks
			pending := cn.taskManager.GetPending()
			if len(pending) == 0 {
				time.Sleep(100 * time.Millisecond)
				continue
			}

			// Process the first pending task
			t := pending[0]
			cn.executeTask(ctx, t)
		}
	}
}

func (cn *ComputeNode) executeTask(ctx context.Context, t *task.Task) {
	// Update status to running
	cn.taskManager.UpdateStatus(t.ID, task.TaskStatusRunning, 10, nil, "")

	// Decrypt input data inside enclave
	plaintextInput, err := cn.enclave.DecryptInEnclave(t.EncryptedInput, t.EncryptedKey)
	if err != nil {
		cn.taskManager.UpdateStatus(t.ID, task.TaskStatusFailed, 0, nil, fmt.Sprintf("decryption failed: %v", err))
		if cn.OnTaskFail != nil {
			cn.OnTaskFail(t.ID, err)
		}
		return
	}

	// Update progress
	cn.taskManager.UpdateStatus(t.ID, task.TaskStatusRunning, 30, nil, "")

	// Execute WASM module
	result, err := cn.wasmRunner.Run(ctx, t.WasmModule, plaintextInput, t.ResourceRequirements.MaxMemoryMb, t.ResourceRequirements.MaxExecutionTimeMs)
	if err != nil {
		cn.taskManager.UpdateStatus(t.ID, task.TaskStatusFailed, 0, nil, fmt.Sprintf("execution failed: %v", err))
		if cn.OnTaskFail != nil {
			cn.OnTaskFail(t.ID, err)
		}
		return
	}

	// Update progress
	cn.taskManager.UpdateStatus(t.ID, task.TaskStatusRunning, 70, nil, "")

	// Encrypt result with issuer's public key
	encryptedResult, err := cn.enclave.EncryptResult(result, t.IssuerPubkey)
	if err != nil {
		cn.taskManager.UpdateStatus(t.ID, task.TaskStatusFailed, 0, nil, fmt.Sprintf("result encryption failed: %v", err))
		if cn.OnTaskFail != nil {
			cn.OnTaskFail(t.ID, err)
		}
		return
	}

	// Update status to completed
	cn.taskManager.UpdateStatus(t.ID, task.TaskStatusCompleted, 100, encryptedResult, "")

	if cn.OnTaskComplete != nil {
		cn.OnTaskComplete(t.ID, encryptedResult)
	}
}

func (cn *ComputeNode) handleTaskStatusChange(taskID task.TaskID, oldStatus, newStatus task.TaskStatus) {
	// Log status change or trigger network notification
	fmt.Printf("Task %s status changed: %s -> %s\n", taskID, oldStatus, newStatus)
}

// NodeInfo contains information about a compute node
type NodeInfo struct {
	PeerID         string
	UptimeSeconds  uint64
	ActiveTasks    int
	PendingTasks   int
	CompletedTasks int
	FailedTasks    int
	MaxConcurrent  int
	TEEType        string
	PublicKeyHash  string
}

// TaskRouter handles task routing to appropriate compute nodes
type TaskRouter struct {
	mu            sync.RWMutex
	nodes         map[string]*ComputeNode
	networkHandle interface{}
}

// NewTaskRouter creates a new task router
func NewTaskRouter() *TaskRouter {
	return &TaskRouter{
		nodes: make(map[string]*ComputeNode),
	}
}

// AddNode adds a compute node to the router
func (tr *TaskRouter) AddNode(peerID string, node *ComputeNode) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.nodes[peerID] = node
}

// RemoveNode removes a compute node from the router
func (tr *TaskRouter) RemoveNode(peerID string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	delete(tr.nodes, peerID)
}

// GetNode gets a compute node by peer ID
func (tr *TaskRouter) GetNode(peerID string) (*ComputeNode, error) {
	tr.mu.RLock()
	defer tr.mu.RUnlock()

	node, exists := tr.nodes[peerID]
	if !exists {
		return nil, fmt.Errorf("node not found: %s", peerID)
	}
	return node, nil
}

// FindBestNode finds the best node for a task based on resources
func (tr *TaskRouter) FindBestNode(req task.ResourceRequirements) (*ComputeNode, error) {
	tr.mu.RLock()
	defer tr.mu.RUnlock()

	var bestNode *ComputeNode
	var bestScore float64

	for _, node := range tr.nodes {
		info := node.GetNodeInfo()

		// Skip if node is overloaded
		if info.ActiveTasks >= info.MaxConcurrent {
			continue
		}

		// Calculate score based on load and task count
		load := float64(info.ActiveTasks) / float64(info.MaxConcurrent)
		score := 1.0 - load

		if score > bestScore {
			bestScore = score
			bestNode = node
		}
	}

	if bestNode == nil {
		return nil, fmt.Errorf("no available nodes")
	}

	return bestNode, nil
}

// GenerateNonce generates a random nonce for attestation
func GenerateNonce(size int) ([]byte, error) {
	nonce := make([]byte, size)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}
	return nonce, nil
}

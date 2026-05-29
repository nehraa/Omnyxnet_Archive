package task

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"distcomp/distcomp/config"
)

// TaskID represents a unique task identifier
type TaskID [32]byte

// String returns hex-encoded task ID
func (t TaskID) String() string {
	return hex.EncodeToString(t[:])
}

// ParseTaskID parses hex-encoded task ID
func ParseTaskID(s string) (TaskID, error) {
	var id TaskID
	data, err := hex.DecodeString(s)
	if err != nil {
		return id, err
	}
	if len(data) != 32 {
		return id, errors.New("invalid task ID length")
	}
	copy(id[:], data)
	return id, nil
}

// NewTaskID generates a new random task ID
func NewTaskID() (TaskID, error) {
	var id TaskID
	_, err := rand.Read(id[:])
	if err != nil {
		return id, fmt.Errorf("failed to generate task ID: %w", err)
	}
	return id, nil
}

// TaskStatus represents the current status of a task
type TaskStatus int

const (
	TaskStatusPending TaskStatus = iota
	TaskStatusRunning
	TaskStatusCompleted
	TaskStatusFailed
	TaskStatusCancelled
)

// String returns string representation of task status
func (s TaskStatus) String() string {
	switch s {
	case TaskStatusPending:
		return "pending"
	case TaskStatusRunning:
		return "running"
	case TaskStatusCompleted:
		return "completed"
	case TaskStatusFailed:
		return "failed"
	case TaskStatusCancelled:
		return "cancelled"
	default:
		return "unknown"
	}
}

// ResourceRequirements specifies resource limits for task execution
type ResourceRequirements struct {
	MaxMemoryMb        uint32
	MaxExecutionTimeMs uint32
	RequiredTEEType    config.TEEType
	Priority           uint8
}

// Task represents a computational task
type Task struct {
	ID                   TaskID
	WasmModule           []byte
	EncryptedInput       []byte
	EncryptedKey         []byte
	ResourceRequirements ResourceRequirements
	IssuerPubkey         []byte
	EnclavePubkeyHash    []byte
	CreatedAt            time.Time

	// Runtime state
	Status          TaskStatus
	Progress        uint8
	StartedAt       time.Time
	CompletedAt     time.Time
	EncryptedResult []byte
	ErrorMessage    string

	// Execution context
	AssignedNodeID string
	EnclaveID      string
}

// NewTask creates a new task with generated ID
func NewTask(wasmModule, encryptedInput, encryptedKey []byte, req ResourceRequirements, issuerPubkey, enclaveHash []byte) (*Task, error) {
	id, err := NewTaskID()
	if err != nil {
		return nil, err
	}

	return &Task{
		ID:                   id,
		WasmModule:           wasmModule,
		EncryptedInput:       encryptedInput,
		EncryptedKey:         encryptedKey,
		ResourceRequirements: req,
		IssuerPubkey:         issuerPubkey,
		EnclavePubkeyHash:    enclaveHash,
		CreatedAt:            time.Now(),
		Status:               TaskStatusPending,
		Progress:             0,
	}, nil
}

// TaskManager manages tasks in the system
type TaskManager struct {
	mu           sync.RWMutex
	tasks        map[TaskID]*Task
	completed    map[TaskID]*Task
	pendingQueue []*Task
	maxCompleted int

	// Callbacks
	OnTaskStatusChange func(taskID TaskID, oldStatus, newStatus TaskStatus)
}

// NewTaskManager creates a new task manager
func NewTaskManager(maxCompleted int) *TaskManager {
	return &TaskManager{
		tasks:        make(map[TaskID]*Task),
		completed:    make(map[TaskID]*Task),
		pendingQueue: make([]*Task, 0),
		maxCompleted: maxCompleted,
	}
}

// Submit adds a new task to the manager
func (tm *TaskManager) Submit(task *Task) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	if _, exists := tm.tasks[task.ID]; exists {
		return fmt.Errorf("task %s already exists", task.ID)
	}

	tm.tasks[task.ID] = task
	tm.pendingQueue = append(tm.pendingQueue, task)

	return nil
}

// Get retrieves a task by ID
func (tm *TaskManager) Get(taskID TaskID) (*Task, error) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	if task, exists := tm.tasks[taskID]; exists {
		return task, nil
	}

	// Check completed tasks
	if task, exists := tm.completed[taskID]; exists {
		return task, nil
	}

	return nil, fmt.Errorf("task %s not found", taskID)
}

// UpdateStatus updates task status and triggers callback
func (tm *TaskManager) UpdateStatus(taskID TaskID, status TaskStatus, progress uint8, result []byte, errMsg string) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	task, exists := tm.tasks[taskID]
	if !exists {
		// Check completed
		if task, exists = tm.completed[taskID]; !exists {
			return fmt.Errorf("task %s not found", taskID)
		}
		// Can only update completed tasks to add results
		if status == TaskStatusCompleted || status == TaskStatusFailed {
			task.Status = status
			if result != nil {
				task.EncryptedResult = result
			}
			if errMsg != "" {
				task.ErrorMessage = errMsg
			}
			task.CompletedAt = time.Now()
		}
		return nil
	}

	oldStatus := task.Status

	// Enforce status monotonicity: pending -> running -> completed/failed
	// Cancelled is a terminal state reachable only from pending (handled by Cancel)
	if !isValidTransition(oldStatus, status) {
		return fmt.Errorf("invalid status transition from %s to %s for task %s", oldStatus, status, taskID)
	}

	task.Status = status
	task.Progress = progress

	if status == TaskStatusRunning && task.StartedAt.IsZero() {
		task.StartedAt = time.Now()
	}

	if status == TaskStatusCompleted || status == TaskStatusFailed {
		task.CompletedAt = time.Now()
		if result != nil {
			task.EncryptedResult = result
		}
		if errMsg != "" {
			task.ErrorMessage = errMsg
		}

		// Move to completed
		tm.completed[taskID] = task
		delete(tm.tasks, taskID)

		// Clean up old completed tasks
		if len(tm.completed) > tm.maxCompleted {
			// Remove oldest
			for k := range tm.completed {
				delete(tm.completed, k)
				break
			}
		}
	}

	// Remove from pending queue if running or completed
	if status == TaskStatusRunning || status == TaskStatusCompleted || status == TaskStatusFailed {
		for i, t := range tm.pendingQueue {
			if t.ID == taskID {
				tm.pendingQueue = append(tm.pendingQueue[:i], tm.pendingQueue[i+1:]...)
				break
			}
		}
	}

	// Trigger callback
	if tm.OnTaskStatusChange != nil && oldStatus != status {
		go tm.OnTaskStatusChange(taskID, oldStatus, status)
	}

	return nil
}

// isValidTransition checks whether a status transition is allowed
func isValidTransition(from, to TaskStatus) bool {
	switch from {
	case TaskStatusPending:
		return to == TaskStatusRunning || to == TaskStatusFailed || to == TaskStatusCancelled
	case TaskStatusRunning:
		return to == TaskStatusRunning || to == TaskStatusCompleted || to == TaskStatusFailed
	case TaskStatusCompleted, TaskStatusFailed, TaskStatusCancelled:
		return false // terminal states
	default:
		return false
	}
}

// GetPending returns all pending tasks
func (tm *TaskManager) GetPending() []*Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	result := make([]*Task, len(tm.pendingQueue))
	copy(result, tm.pendingQueue)
	return result
}

// GetRunning returns all running tasks
func (tm *TaskManager) GetRunning() []*Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	result := make([]*Task, 0)
	for _, task := range tm.tasks {
		if task.Status == TaskStatusRunning {
			result = append(result, task)
		}
	}
	return result
}

// GetAll returns all active tasks
func (tm *TaskManager) GetAll() []*Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	result := make([]*Task, 0, len(tm.tasks))
	for _, task := range tm.tasks {
		result = append(result, task)
	}
	return result
}

// Cancel cancels a pending task
func (tm *TaskManager) Cancel(taskID TaskID) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	task, exists := tm.tasks[taskID]
	if !exists {
		return fmt.Errorf("task %s not found", taskID)
	}

	if task.Status != TaskStatusPending {
		return fmt.Errorf("cannot cancel task in status %s", task.Status)
	}

	task.Status = TaskStatusCancelled

	// Remove from pending queue
	for i, t := range tm.pendingQueue {
		if t.ID == taskID {
			tm.pendingQueue = append(tm.pendingQueue[:i], tm.pendingQueue[i+1:]...)
			break
		}
	}

	// Move to completed map to avoid memory leak
	tm.completed[taskID] = task
	delete(tm.tasks, taskID)

	return nil
}

// TaskStats returns statistics about tasks
func (tm *TaskManager) TaskStats() (pending, running, completed, failed int) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	pending = len(tm.pendingQueue)
	running = 0
	for _, task := range tm.tasks {
		if task.Status == TaskStatusRunning {
			running++
		}
	}

	completed = 0
	failed = 0
	for _, task := range tm.completed {
		if task.Status == TaskStatusCompleted {
			completed++
		} else if task.Status == TaskStatusFailed {
			failed++
		}
	}

	return
}

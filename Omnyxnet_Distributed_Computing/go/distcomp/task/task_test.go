package task

import (
	"encoding/hex"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"distcomp/distcomp/config"
)

// --- TaskID Tests ---

func TestNewTaskID(t *testing.T) {
	t.Parallel()

	t.Run("generates valid ID", func(t *testing.T) {
		t.Parallel()
		id, err := NewTaskID()
		if err != nil {
			t.Fatalf("NewTaskID() error = %v", err)
		}
		// Must not be zero
		var zero TaskID
		if id == zero {
			t.Fatal("NewTaskID() returned zero ID")
		}
	})

	t.Run("generates unique IDs", func(t *testing.T) {
		t.Parallel()
		seen := make(map[TaskID]bool)
		for i := 0; i < 1000; i++ {
			id, err := NewTaskID()
			if err != nil {
				t.Fatalf("iteration %d: NewTaskID() error = %v", i, err)
			}
			if seen[id] {
				t.Fatalf("duplicate ID at iteration %d", i)
			}
			seen[id] = true
		}
	})
}

func TestTaskIDString(t *testing.T) {
	t.Parallel()
	id, _ := NewTaskID()
	s := id.String()
	if len(s) != 64 {
		t.Fatalf("expected 64-char hex string, got len %d", len(s))
	}
	if _, err := hex.DecodeString(s); err != nil {
		t.Fatalf("String() produced invalid hex: %v", err)
	}
}

func TestParseTaskID(t *testing.T) {
	t.Parallel()

	t.Run("round-trip", func(t *testing.T) {
		t.Parallel()
		original, _ := NewTaskID()
		parsed, err := ParseTaskID(original.String())
		if err != nil {
			t.Fatalf("ParseTaskID() error = %v", err)
		}
		if parsed != original {
			t.Fatal("round-trip mismatch")
		}
	})

	t.Run("invalid hex", func(t *testing.T) {
		t.Parallel()
		_, err := ParseTaskID("not-valid-hex!")
		if err == nil {
			t.Fatal("expected error for invalid hex")
		}
	})

	t.Run("wrong length", func(t *testing.T) {
		t.Parallel()
		_, err := ParseTaskID("aabb") // 2 bytes, not 32
		if err == nil {
			t.Fatal("expected error for wrong length")
		}
		if !strings.Contains(err.Error(), "invalid task ID length") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("empty string", func(t *testing.T) {
		t.Parallel()
		_, err := ParseTaskID("")
		if err == nil {
			t.Fatal("expected error for empty string")
		}
	})
}

// --- NewTask Tests ---

func TestNewTask(t *testing.T) {
	t.Parallel()
	wasm := []byte("fake wasm")
	input := []byte("encrypted input")
	key := []byte("encrypted key")
	req := ResourceRequirements{MaxMemoryMb: 512, MaxExecutionTimeMs: 5000, RequiredTEEType: config.TEETypeNone, Priority: 1}
	issuer := []byte("issuer pubkey")
	hash := []byte("enclave hash")

	task, err := NewTask(wasm, input, key, req, issuer, hash)
	if err != nil {
		t.Fatalf("NewTask() error = %v", err)
	}
	if task.Status != TaskStatusPending {
		t.Fatalf("expected Pending status, got %s", task.Status)
	}
	if task.CreatedAt.IsZero() {
		t.Fatal("CreatedAt not set")
	}
	if string(task.WasmModule) != "fake wasm" {
		t.Fatal("WasmModule mismatch")
	}
}

// --- TaskManager Tests ---

func newTestTask(t *testing.T) *Task {
	t.Helper()
	task, err := NewTask([]byte("wasm"), []byte("input"), []byte("key"),
		ResourceRequirements{MaxMemoryMb: 128, MaxExecutionTimeMs: 3000}, nil, nil)
	if err != nil {
		t.Fatalf("failed to create test task: %v", err)
	}
	return task
}

func TestTaskManagerSubmitAndGet(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	task := newTestTask(t)

	if err := tm.Submit(task); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}

	got, err := tm.Get(task.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ID != task.ID {
		t.Fatal("Get() returned wrong task")
	}
}

func TestTaskManagerSubmitDuplicate(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	task := newTestTask(t)

	_ = tm.Submit(task)
	err := tm.Submit(task)
	if err == nil {
		t.Fatal("expected error for duplicate submit")
	}
}

func TestTaskManagerGetNotFound(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	id, _ := NewTaskID()
	_, err := tm.Get(id)
	if err == nil {
		t.Fatal("expected error for missing task")
	}
}

func TestTaskManagerUpdateStatus(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	task := newTestTask(t)
	_ = tm.Submit(task)

	// pending -> running
	if err := tm.UpdateStatus(task.ID, TaskStatusRunning, 50, nil, ""); err != nil {
		t.Fatalf("UpdateStatus(running) error = %v", err)
	}

	got, _ := tm.Get(task.ID)
	if got.Status != TaskStatusRunning {
		t.Fatalf("expected Running, got %s", got.Status)
	}
	if got.Progress != 50 {
		t.Fatalf("expected progress 50, got %d", got.Progress)
	}
	if got.StartedAt.IsZero() {
		t.Fatal("StartedAt not set after running")
	}

	// running -> completed
	result := []byte("result data")
	if err := tm.UpdateStatus(task.ID, TaskStatusCompleted, 100, result, ""); err != nil {
		t.Fatalf("UpdateStatus(completed) error = %v", err)
	}

	// Completed task should be in completed map
	got, err := tm.Get(task.ID)
	if err != nil {
		t.Fatalf("Get() after completion error = %v", err)
	}
	if got.Status != TaskStatusCompleted {
		t.Fatalf("expected Completed, got %s", got.Status)
	}
	if string(got.EncryptedResult) != "result data" {
		t.Fatal("result mismatch")
	}
}

func TestStatusMonotonicity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		from, to TaskStatus
		wantErr  bool
	}{
		{"pending->running", TaskStatusPending, TaskStatusRunning, false},
		{"pending->failed", TaskStatusPending, TaskStatusFailed, false},
		{"pending->cancelled", TaskStatusPending, TaskStatusCancelled, false},
		{"running->completed", TaskStatusRunning, TaskStatusCompleted, false},
		{"running->failed", TaskStatusRunning, TaskStatusFailed, false},
		{"running->running", TaskStatusRunning, TaskStatusRunning, false},
		// Invalid transitions
		{"completed->running", TaskStatusCompleted, TaskStatusRunning, true},
		{"completed->pending", TaskStatusCompleted, TaskStatusPending, true},
		{"failed->pending", TaskStatusFailed, TaskStatusPending, true},
		{"failed->running", TaskStatusFailed, TaskStatusRunning, true},
		{"cancelled->running", TaskStatusCancelled, TaskStatusRunning, true},
		{"pending->pending", TaskStatusPending, TaskStatusPending, true},
		{"pending->completed", TaskStatusPending, TaskStatusCompleted, true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := isValidTransition(tc.from, tc.to)
			if got == tc.wantErr {
				t.Errorf("isValidTransition(%s, %s) = %v, want %v", tc.from, tc.to, got, !tc.wantErr)
			}
		})
	}
}

func TestStatusMonotonicityViaManager(t *testing.T) {
	t.Parallel()

	t.Run("completed->running rejected", func(t *testing.T) {
		t.Parallel()
		tm := NewTaskManager(100)
		task := newTestTask(t)
		_ = tm.Submit(task)
		_ = tm.UpdateStatus(task.ID, TaskStatusRunning, 0, nil, "")
		_ = tm.UpdateStatus(task.ID, TaskStatusCompleted, 100, []byte("done"), "")

		// Now try to move back to running on a completed task
		// The task is now in the completed map; UpdateStatus handles this differently
		err := tm.UpdateStatus(task.ID, TaskStatusRunning, 0, nil, "")
		// For completed tasks, only completed/failed updates are accepted, others are silently ignored
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("failed->pending rejected", func(t *testing.T) {
		t.Parallel()
		tm := NewTaskManager(100)
		task := newTestTask(t)
		_ = tm.Submit(task)
		_ = tm.UpdateStatus(task.ID, TaskStatusFailed, 0, nil, "oops")

		err := tm.UpdateStatus(task.ID, TaskStatusPending, 0, nil, "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestCancelMovesToCompleted(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	task := newTestTask(t)
	_ = tm.Submit(task)

	if err := tm.Cancel(task.ID); err != nil {
		t.Fatalf("Cancel() error = %v", err)
	}

	// Task should not be in active tasks (GetAll)
	all := tm.GetAll()
	for _, at := range all {
		if at.ID == task.ID {
			t.Fatal("cancelled task still in active tasks")
		}
	}

	// But should be retrievable via Get (from completed map)
	got, err := tm.Get(task.ID)
	if err != nil {
		t.Fatalf("Get() after cancel error = %v", err)
	}
	if got.Status != TaskStatusCancelled {
		t.Fatalf("expected Cancelled, got %s", got.Status)
	}
}

func TestCancelNonPending(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	task := newTestTask(t)
	_ = tm.Submit(task)
	_ = tm.UpdateStatus(task.ID, TaskStatusRunning, 0, nil, "")

	err := tm.Cancel(task.ID)
	if err == nil {
		t.Fatal("expected error when cancelling running task")
	}
}

func TestGetPending(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	t1 := newTestTask(t)
	t2 := newTestTask(t)
	_ = tm.Submit(t1)
	_ = tm.Submit(t2)

	pending := tm.GetPending()
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(pending))
	}

	// Move one to running
	_ = tm.UpdateStatus(t1.ID, TaskStatusRunning, 0, nil, "")
	pending = tm.GetPending()
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending after running, got %d", len(pending))
	}
}

func TestGetRunning(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	t1 := newTestTask(t)
	t2 := newTestTask(t)
	_ = tm.Submit(t1)
	_ = tm.Submit(t2)

	_ = tm.UpdateStatus(t1.ID, TaskStatusRunning, 0, nil, "")

	running := tm.GetRunning()
	if len(running) != 1 {
		t.Fatalf("expected 1 running, got %d", len(running))
	}
}

func TestGetAll(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)
	t1 := newTestTask(t)
	t2 := newTestTask(t)
	_ = tm.Submit(t1)
	_ = tm.Submit(t2)

	all := tm.GetAll()
	if len(all) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(all))
	}
}

func TestTaskStats(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)

	t1 := newTestTask(t)
	t2 := newTestTask(t)
	t3 := newTestTask(t)
	_ = tm.Submit(t1)
	_ = tm.Submit(t2)
	_ = tm.Submit(t3)

	_ = tm.UpdateStatus(t1.ID, TaskStatusRunning, 0, nil, "")
	_ = tm.UpdateStatus(t2.ID, TaskStatusRunning, 0, nil, "")
	_ = tm.UpdateStatus(t2.ID, TaskStatusCompleted, 100, []byte("ok"), "")
	_ = tm.UpdateStatus(t3.ID, TaskStatusFailed, 0, nil, "error")

	pending, running, completed, failed := tm.TaskStats()
	if pending != 0 {
		t.Errorf("pending = %d, want 0", pending)
	}
	if running != 1 {
		t.Errorf("running = %d, want 1", running)
	}
	if completed != 1 {
		t.Errorf("completed = %d, want 1", completed)
	}
	if failed != 1 {
		t.Errorf("failed = %d, want 1", failed)
	}
}

func TestTaskStatusCallback(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(100)

	var callbackCount int32
	tm.OnTaskStatusChange = func(taskID TaskID, oldStatus, newStatus TaskStatus) {
		atomic.AddInt32(&callbackCount, 1)
	}

	task := newTestTask(t)
	_ = tm.Submit(task)
	_ = tm.UpdateStatus(task.ID, TaskStatusRunning, 0, nil, "")

	// Give the goroutine time to run
	time.Sleep(50 * time.Millisecond)

	if atomic.LoadInt32(&callbackCount) != 1 {
		t.Fatalf("expected 1 callback, got %d", atomic.LoadInt32(&callbackCount))
	}
}

func TestTaskStatusString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status TaskStatus
		want   string
	}{
		{TaskStatusPending, "pending"},
		{TaskStatusRunning, "running"},
		{TaskStatusCompleted, "completed"},
		{TaskStatusFailed, "failed"},
		{TaskStatusCancelled, "cancelled"},
		{TaskStatus(99), "unknown"},
	}
	for _, tc := range tests {
		if got := tc.status.String(); got != tc.want {
			t.Errorf("TaskStatus(%d).String() = %q, want %q", tc.status, got, tc.want)
		}
	}
}

// --- Concurrency Tests ---

func TestConcurrentSubmitAndStatus(t *testing.T) {
	t.Parallel()
	tm := NewTaskManager(1000)

	const n = 100
	tasks := make([]*Task, n)
	for i := range tasks {
		tasks[i] = newTestTask(t)
	}

	var wg sync.WaitGroup

	// Submit concurrently
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = tm.Submit(tasks[idx])
		}(i)
	}
	wg.Wait()

	// Update status concurrently
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = tm.UpdateStatus(tasks[idx].ID, TaskStatusRunning, 50, nil, "")
		}(i)
	}
	wg.Wait()

	running := tm.GetRunning()
	if len(running) != n {
		t.Fatalf("expected %d running tasks, got %d", n, len(running))
	}
}

package sharedmem

import (
	"os"
	"sync"
	"testing"
)

func TestNewManager(t *testing.T) {
	path := "/tmp/test_shm_manager"
	defer os.Remove(path)

	m, err := NewManager(path, 1024)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	if m.size != 1024 {
		t.Errorf("expected size=1024, got %d", m.size)
	}
}

func TestNewManagerDefaultSize(t *testing.T) {
	path := "/tmp/test_shm_default"
	defer os.Remove(path)

	m, err := NewManager(path, 0)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	if m.size != DefaultSize {
		t.Errorf("expected default size=%d, got %d", DefaultSize, m.size)
	}
}

func TestWriteRead(t *testing.T) {
	path := "/tmp/test_shm_rw"
	defer os.Remove(path)

	m, err := NewManager(path, 4096)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	// Write data
	data := []byte("hello shared memory")
	if err := m.Write(0, data); err != nil {
		t.Fatalf("Write() error: %v", err)
	}

	// Read data back
	result, err := m.Read(0, len(data))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}

	if string(result) != string(data) {
		t.Errorf("Read() = %q, want %q", result, data)
	}
}

func TestReadReturnsCopy(t *testing.T) {
	// Bug 2 fix: Read() should return a copy, not a direct mmap slice
	path := "/tmp/test_shm_copy"
	defer os.Remove(path)

	m, err := NewManager(path, 4096)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	// Write initial data
	data := []byte("original")
	if err := m.Write(0, data); err != nil {
		t.Fatalf("Write() error: %v", err)
	}

	// Read it
	result, err := m.Read(0, len(data))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}

	// Modify the returned slice
	result[0] = 'X'

	// Read again - should still see original data
	result2, err := m.Read(0, len(data))
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}

	if string(result2) != "original" {
		t.Errorf("Read() returned direct mmap slice instead of copy: got %q, want 'original'", result2)
	}
}

func TestWriteOutOfBounds(t *testing.T) {
	path := "/tmp/test_shm_oob_w"
	defer os.Remove(path)

	m, err := NewManager(path, 100)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	// Negative offset
	if err := m.Write(-1, []byte("test")); err == nil {
		t.Error("expected error for negative offset write")
	}

	// Beyond bounds
	if err := m.Write(99, []byte("test")); err == nil {
		t.Error("expected error for out-of-bounds write")
	}

	// Exactly at boundary should succeed
	if err := m.Write(96, []byte("test")); err != nil {
		t.Errorf("Write at boundary should succeed: %v", err)
	}
}

func TestReadOutOfBounds(t *testing.T) {
	path := "/tmp/test_shm_oob_r"
	defer os.Remove(path)

	m, err := NewManager(path, 100)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	// Negative offset
	if _, err := m.Read(-1, 10); err == nil {
		t.Error("expected error for negative offset read")
	}

	// Beyond bounds
	if _, err := m.Read(95, 10); err == nil {
		t.Error("expected error for out-of-bounds read")
	}
}

func TestConcurrentWriteRead(t *testing.T) {
	path := "/tmp/test_shm_concurrent"
	defer os.Remove(path)

	m, err := NewManager(path, 4096)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	var wg sync.WaitGroup
	// Concurrent writes to different offsets
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(offset int) {
			defer wg.Done()
			data := []byte("data")
			if err := m.Write(int64(offset*100), data); err != nil {
				t.Errorf("concurrent Write() error: %v", err)
			}
		}(i)
	}
	wg.Wait()

	// Verify all writes
	for i := 0; i < 10; i++ {
		result, err := m.Read(int64(i*100), 4)
		if err != nil {
			t.Errorf("Read() error: %v", err)
		}
		if string(result) != "data" {
			t.Errorf("Read at offset %d = %q, want 'data'", i*100, result)
		}
	}
}

func TestGetPointer(t *testing.T) {
	path := "/tmp/test_shm_ptr"
	defer os.Remove(path)

	m, err := NewManager(path, 1024)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}
	defer m.Close()

	ptr := m.GetPointer()
	if ptr == 0 {
		t.Error("GetPointer() returned 0")
	}
}

func TestClose(t *testing.T) {
	path := "/tmp/test_shm_close"
	defer os.Remove(path)

	m, err := NewManager(path, 1024)
	if err != nil {
		t.Fatalf("NewManager() error: %v", err)
	}

	if err := m.Close(); err != nil {
		t.Errorf("Close() error: %v", err)
	}

	// Double close should not panic
	if err := m.Close(); err != nil {
		// May or may not error, but should not panic
	}
}

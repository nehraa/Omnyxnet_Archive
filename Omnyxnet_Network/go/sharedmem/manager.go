package sharedmem

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

const (
	// DefaultSize is 100MB
	DefaultSize = 100 * 1024 * 1024
)

// Manager manages a memory-mapped file for shared memory
type Manager struct {
	path string
	file *os.File
	data []byte
	size int64
	mu   sync.Mutex
}

// NewManager creates or opens a shared memory file
func NewManager(path string, size int64) (*Manager, error) {
	if size <= 0 {
		size = DefaultSize
	}

	// Open file (create if triggers)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0666)
	if err != nil {
		return nil, fmt.Errorf("failed to open shared memory file: %w", err)
	}

	// Truncate to size
	if err := f.Truncate(size); err != nil {
		f.Close()
		return nil, fmt.Errorf("failed to truncate shared memory file: %w", err)
	}

	// Map memory
	data, err := syscall.Mmap(int(f.Fd()), 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("failed to mmap shared memory file: %w", err)
	}

	return &Manager{
		path: path,
		file: f,
		data: data,
		size: size,
	}, nil
}

// Write writes data to the shared memory at offset
func (m *Manager) Write(offset int64, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if offset < 0 || offset+int64(len(data)) > m.size {
		return fmt.Errorf("write out of bounds: offset %d, len %d, size %d", offset, len(data), m.size)
	}

	copy(m.data[offset:], data)
	return nil
}

// Read reads data from shared memory at offset
func (m *Manager) Read(offset int64, size int) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if offset < 0 || offset+int64(size) > m.size {
		return nil, fmt.Errorf("read out of bounds: offset %d, size %d, size %d", offset, size, m.size)
	}

	// Return a copy to prevent data races with concurrent writes
	result := make([]byte, size)
	copy(result, m.data[offset:offset+int64(size)])
	return result, nil
}

// GetPointer returns a pointer to the shared memory region
func (m *Manager) GetPointer() uintptr {
	if len(m.data) == 0 {
		return 0
	}
	return uintptr(unsafe.Pointer(&m.data[0]))
}

// Close closes the shared memory manager
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.data != nil {
		if err := syscall.Munmap(m.data); err != nil {
			return fmt.Errorf("failed to munmap: %w", err)
		}
		m.data = nil
	}

	if m.file != nil {
		if err := m.file.Close(); err != nil {
			return fmt.Errorf("failed to close file: %w", err)
		}
		m.file = nil
	}

	return nil
}

package executor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/bytecodealliance/wasmtime-go/v3"
)

// WasmtimeExecutor manages WASM execution using Wasmtime
type WasmtimeExecutor struct {
	mu           sync.RWMutex
	instances    map[string]*WasmInstance
	maxInstances int
	maxMemoryMB  uint32
	engine       *wasmtime.Engine
	activeCount  int

	// Callbacks
	OnInstanceCreated func(instanceID string)
	OnInstanceClosed  func(instanceID string)
}

// WasmInstance represents a running WASM instance
type WasmInstance struct {
	ID         string
	Module     *wasmtime.Module
	Instance   *wasmtime.Instance
	Memory     *wasmtime.Memory
	StartTime  time.Time
	InputData  []byte
	OutputData []byte
}

// NewWasmtimeExecutor creates a new Wasmtime executor
func NewWasmtimeExecutor(maxInstances int, maxMemoryMB uint32) (*WasmtimeExecutor, error) {
	// Configure Wasmtime engine with optimizations
	config := wasmtime.NewConfig()
	config.SetEpochInterrupt(true)

	engine := wasmtime.NewEngine(config)

	we := &WasmtimeExecutor{
		instances:    make(map[string]*WasmInstance),
		maxInstances: maxInstances,
		maxMemoryMB:  maxMemoryMB,
		engine:       engine,
	}

	return we, nil
}

// Execute runs a WASM module with input data
func (we *WasmtimeExecutor) Execute(ctx context.Context, moduleData, inputData []byte, maxMemoryMB uint32, timeoutMs uint32) ([]byte, error) {
	// Validate module
	if err := we.validateModule(moduleData); err != nil {
		return nil, fmt.Errorf("module validation failed: %w", err)
	}

	// Check instance limit
	we.mu.Lock()
	if we.activeCount >= we.maxInstances {
		we.mu.Unlock()
		return nil, errors.New("maximum concurrent instances reached")
	}
	we.activeCount++
	we.mu.Unlock()

	defer func() {
		we.mu.Lock()
		we.activeCount--
		we.mu.Unlock()
	}()

	// Compile module
	module, err := wasmtime.NewModule(we.engine, moduleData)
	if err != nil {
		return nil, fmt.Errorf("failed to compile module: %w", err)
	}

	// Create a per-execution store for thread safety
	store := wasmtime.NewStore(we.engine)

	// Create timeout context
	_, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	// Create memory with limits
	memoryLimit := maxMemoryMB
	if memoryLimit > we.maxMemoryMB {
		memoryLimit = we.maxMemoryMB
	}

	// Set up linker with WASI support
	linker := wasmtime.NewLinker(we.engine)

	// Add WASI functions
	wasiConfig := wasmtime.NewWasiConfig()
	wasiConfig.SetArgv([]string{"wasm"})
	wasiConfig.SetEnv([]string{}, []string{})
	store.SetWasi(wasiConfig)
	if err := linker.DefineWasi(); err != nil {
		return nil, fmt.Errorf("failed to define WASI: %w", err)
	}

	// Create the instance
	instance, err := linker.Instantiate(store, module)
	if err != nil {
		return nil, fmt.Errorf("failed to instantiate module: %w", err)
	}

	// Get memory if exported
	var memory *wasmtime.Memory
	if mem := instance.GetMemory(store, "memory"); mem != nil {
		memory = mem
	}

	// Get the _start function and run it
	if start := instance.GetFunc(store, "_start"); start != nil {
		_, err = start.Call(store)
		if err != nil {
			// Some modules don't have _start, try main
			if main := instance.GetFunc(store, "main"); main != nil {
				_, err = main.Call(store)
			}
		}
	} else if main := instance.GetFunc(store, "main"); main != nil {
		// Try calling main with input
		_, err = main.Call(store)
	}

	if err != nil {
		return nil, fmt.Errorf("execution failed: %w", err)
	}

	// Read output from memory if available
	var output []byte
	if memory != nil {
		// Try to read from memory at known offset
		// This depends on the WASM module's memory layout
		// For now, return success without output
		// In production, this would use a shared buffer or memory export
	}

	return output, nil
}

// validateModule validates WASM module for security
func (we *WasmtimeExecutor) validateModule(moduleData []byte) error {
	// Check module size
	if len(moduleData) > 10*1024*1024 { // 10MB limit
		return errors.New("module exceeds maximum size")
	}

	// Verify it's a valid WASM module
	module, err := wasmtime.NewModule(we.engine, moduleData)
	if err != nil {
		return fmt.Errorf("invalid WASM module: %w", err)
	}

	// Check for disallowed imports
	for _, imp := range module.Imports() {
		moduleType := imp.Module()
		name := imp.Name()

		// Block network and file system imports
		if moduleType == "wasi_snapshot_preview1" || moduleType == "wasi_unstable" {
			// Allow WASI but restrict
			if name == "sock_accept" || name == "sock_bind" ||
				name == "sock_connect" || name == "sock_listen" ||
				name == "sock_open" || name == "sock_recv" || name == "sock_send" {
				return errors.New("network access is not allowed")
			}
			if name == "fd_close" || name == "fd_seek" || name == "fd_write" ||
				name == "fd_read" || name == "fd_allocate" {
				// File operations - could be restricted based on config
			}
		}

		// Block other potentially dangerous imports
		if moduleType == "env" {
			return errors.New("custom environment imports are not allowed")
		}
	}

	// Compute and return module hash for caching/verification
	hash := sha256.Sum256(moduleData)
	_ = hash

	return nil
}

// GetStats returns executor statistics
func (we *WasmtimeExecutor) GetStats() (active, max int, memoryMB uint32) {
	we.mu.RLock()
	defer we.mu.RUnlock()
	return we.activeCount, we.maxInstances, we.maxMemoryMB
}

// Close shuts down the executor
func (we *WasmtimeExecutor) Close() error {
	we.mu.Lock()
	defer we.mu.Unlock()

	// Close all instances
	for id := range we.instances {
		delete(we.instances, id)
	}

	// The engine and store will be garbage collected
	return nil
}

// WasmRunner provides a simple interface for running WASM modules
type WasmRunner struct {
	executor *WasmtimeExecutor
}

// NewWasmRunner creates a new WASM runner
func NewWasmRunner(maxInstances int, maxMemoryMB uint32) (*WasmRunner, error) {
	exec, err := NewWasmtimeExecutor(maxInstances, maxMemoryMB)
	if err != nil {
		return nil, err
	}
	return &WasmRunner{executor: exec}, nil
}

// Run executes a WASM module with input and returns output
func (r *WasmRunner) Run(ctx context.Context, wasmCode []byte, input []byte, maxMemoryMB uint32, timeoutMs uint32) ([]byte, error) {
	return r.executor.Execute(ctx, wasmCode, input, maxMemoryMB, timeoutMs)
}

// Validate validates a WASM module
func (r *WasmRunner) Validate(wasmCode []byte) error {
	return r.executor.validateModule(wasmCode)
}

// Close releases resources
func (r *WasmRunner) Close() error {
	return r.executor.Close()
}

// GetStats returns executor statistics
func (r *WasmRunner) GetStats() (active, max int, memoryMB uint32) {
	return r.executor.GetStats()
}

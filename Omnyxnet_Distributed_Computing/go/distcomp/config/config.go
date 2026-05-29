package config

import (
	"errors"
	"os"
	"strconv"
	"time"
)

// Config holds distributed computing configuration
type Config struct {
	// Network settings (uses Omnyxnet_Network)
	NetworkConfigPath string

	// Listen addresses for this compute node
	ListenAddrs []string

	// Task execution settings
	MaxConcurrentTasks    int
	MaxMemoryPerTaskMB    uint32
	DefaultTimeoutMs      uint32
	WasmtimeInstanceLimit int

	// TEE settings
	TEEType                 TEEType
	EnableRemoteAttestation bool
	AttestationInterval     time.Duration

	// Security settings
	EnableEncryption         bool
	RequireAttestation       bool
	AllowedWasmModulesHashes []string

	// Enclave settings
	EnclavePoolSize    int
	EnclaveMaxMemoryMB uint32

	// Storage settings
	DataDir       string
	TaskResultTTL time.Duration

	// Logging
	LogLevel string

	// Metrics
	MetricsEnabled bool
	MetricsPort    int
}

// TEEType represents the type of Trusted Execution Environment
type TEEType int

const (
	TEETypeNone TEEType = iota
	TEETypeIntelSGX
	TEETypeAMDSevSNP
	TEETypeAny
)

// DefaultConfig returns configuration with default values
func DefaultConfig() *Config {
	return &Config{
		NetworkConfigPath:        "",
		ListenAddrs:              []string{"/ip4/0.0.0.0/tcp/9000", "/ip4/0.0.0.0/udp/9000/quic"},
		MaxConcurrentTasks:       100,
		MaxMemoryPerTaskMB:       512,
		DefaultTimeoutMs:         30000,
		WasmtimeInstanceLimit:    50,
		TEEType:                  TEETypeNone,
		EnableRemoteAttestation:  false,
		AttestationInterval:      time.Hour,
		EnableEncryption:         true,
		RequireAttestation:       false,
		AllowedWasmModulesHashes: []string{},
		EnclavePoolSize:          10,
		EnclaveMaxMemoryMB:       2048,
		DataDir:                  "/tmp/omnyxnet_distcomp",
		TaskResultTTL:            24 * time.Hour,
		LogLevel:                 "info",
		MetricsEnabled:           true,
		MetricsPort:              9090,
	}
}

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() *Config {
	cfg := DefaultConfig()

	if val := os.Getenv("MAX_CONCURRENT_TASKS"); val != "" {
		if count, err := strconv.Atoi(val); err == nil && count > 0 {
			cfg.MaxConcurrentTasks = count
		}
	}

	if val := os.Getenv("MAX_MEMORY_PER_TASK_MB"); val != "" {
		if mem, err := strconv.Atoi(val); err == nil && mem > 0 {
			cfg.MaxMemoryPerTaskMB = uint32(mem)
		}
	}

	if val := os.Getenv("DEFAULT_TIMEOUT_MS"); val != "" {
		if timeout, err := strconv.Atoi(val); err == nil && timeout > 0 {
			cfg.DefaultTimeoutMs = uint32(timeout)
		}
	}

	if val := os.Getenv("TEE_TYPE"); val != "" {
		switch val {
		case "intel_sgx":
			cfg.TEEType = TEETypeIntelSGX
		case "amd_sev_snp":
			cfg.TEEType = TEETypeAMDSevSNP
		case "any":
			cfg.TEEType = TEETypeAny
		default:
			cfg.TEEType = TEETypeNone
		}
	}

	if val := os.Getenv("ENABLE_REMOTE_ATTESTATION"); val != "" {
		cfg.EnableRemoteAttestation = val == "true"
	}

	if val := os.Getenv("REQUIRE_ATTESTATION"); val != "" {
		cfg.RequireAttestation = val == "true"
	}

	if val := os.Getenv("DATA_DIR"); val != "" {
		cfg.DataDir = val
	}

	if val := os.Getenv("LOG_LEVEL"); val != "" {
		cfg.LogLevel = val
	}

	if val := os.Getenv("METRICS_ENABLED"); val != "" {
		cfg.MetricsEnabled = val == "true"
	}

	if val := os.Getenv("METRICS_PORT"); val != "" {
		if port, err := strconv.Atoi(val); err == nil && port > 0 {
			cfg.MetricsPort = port
		}
	}

	return cfg
}

// Validate checks if configuration is valid
func (c *Config) Validate() error {
	if c.MaxConcurrentTasks < 1 {
		return errors.New("max_concurrent_tasks must be >= 1")
	}

	if c.MaxMemoryPerTaskMB < 1 {
		return errors.New("max_memory_per_task_mb must be >= 1")
	}

	if c.DefaultTimeoutMs < 1000 {
		return errors.New("default_timeout_ms must be >= 1000")
	}

	if c.WasmtimeInstanceLimit < 1 {
		return errors.New("wasmtime_instance_limit must be >= 1")
	}

	if c.EnclavePoolSize < 1 {
		return errors.New("enclave_pool_size must be >= 1")
	}

	if c.EnclaveMaxMemoryMB < 64 {
		return errors.New("enclave_max_memory_mb must be >= 64")
	}

	return nil
}

// GetTEETypeString returns string representation of TEE type
func (t TEEType) String() string {
	switch t {
	case TEETypeIntelSGX:
		return "intel_sgx"
	case TEETypeAMDSevSNP:
		return "amd_sev_snp"
	case TEETypeAny:
		return "any"
	default:
		return "none"
	}
}

// ParseTEEType parses TEE type from string
func ParseTEEType(s string) TEEType {
	switch s {
	case "intel_sgx":
		return TEETypeIntelSGX
	case "amd_sev_snp":
		return TEETypeAMDSevSNP
	case "any":
		return TEETypeAny
	default:
		return TEETypeNone
	}
}

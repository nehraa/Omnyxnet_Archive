package config

import (
	"os"
	"strconv"
	"time"
)

// Config holds network configuration
type Config struct {
	// Network settings
	ListenAddrs             []string
	BootstrapPeers          []string
	TargetPeerCount         int
	EnableLegacyTCPFallback bool

	// Feature flags
	EnableMDNS        bool
	EnableRelay       bool
	EnableWebTransport bool

	// Connection gating
	EnableConnectionGating bool
	MaxConnsPerIP          int

	// Metrics and monitoring
	MetricsInterval  time.Duration
	SharedMemoryPath string

	// Performance tuning
	MaxGoroutines     int
	BufferSize        int
	ConnectionTimeout time.Duration

	// ML layer connection
	MLLayerAddr      string
	GoLayerAddr      string
	ControlAuthToken string
}

// DefaultConfig returns configuration with default values
func DefaultConfig() *Config {
	return &Config{
		ListenAddrs:             []string{"/ip4/0.0.0.0/udp/0/quic-v1"},
		BootstrapPeers:          []string{},
		TargetPeerCount:         20,
		EnableLegacyTCPFallback: false,
		EnableMDNS:              true,
		EnableRelay:             true,
		EnableWebTransport:      false,
		EnableConnectionGating:  false,
		MaxConnsPerIP:           10,
		MetricsInterval:         time.Second,
		SharedMemoryPath:        "/tmp/omnyxnet_shm",
		MaxGoroutines:           10000,
		BufferSize:              100,
		ConnectionTimeout:       5 * time.Second,
		MLLayerAddr:             "/tmp/omnyxnet_ml.sock",
		GoLayerAddr:             "/tmp/omnyxnet_go.sock",
		ControlAuthToken:        "",
	}
}

// LoadFromEnv loads configuration from environment variables
func LoadFromEnv() *Config {
	cfg := DefaultConfig()

	if val := os.Getenv("TARGET_PEER_COUNT"); val != "" {
		if count, err := strconv.Atoi(val); err == nil {
			cfg.TargetPeerCount = count
		}
	}

	if val := os.Getenv("ENABLE_MDNS"); val != "" {
		if enabled, err := strconv.ParseBool(val); err == nil {
			cfg.EnableMDNS = enabled
		}
	}

	if val := os.Getenv("ENABLE_LEGACY_TCP_FALLBACK"); val != "" {
		if enabled, err := strconv.ParseBool(val); err == nil {
			cfg.EnableLegacyTCPFallback = enabled
		}
	}

	if val := os.Getenv("ENABLE_WEB_TRANSPORT"); val != "" {
		if enabled, err := strconv.ParseBool(val); err == nil {
			cfg.EnableWebTransport = enabled
		}
	}

	if val := os.Getenv("ENABLE_CONNECTION_GATING"); val != "" {
		if enabled, err := strconv.ParseBool(val); err == nil {
			cfg.EnableConnectionGating = enabled
		}
	}

	if val := os.Getenv("MAX_CONNS_PER_IP"); val != "" {
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			cfg.MaxConnsPerIP = n
		}
	}

	if val := os.Getenv("ML_LAYER_ADDR"); val != "" {
		cfg.MLLayerAddr = val
	}

	if val := os.Getenv("GO_LAYER_ADDR"); val != "" {
		cfg.GoLayerAddr = val
	}

	if val := os.Getenv("CONTROL_AUTH_TOKEN"); val != "" {
		cfg.ControlAuthToken = val
	}

	if val := os.Getenv("SHARED_MEMORY_PATH"); val != "" {
		cfg.SharedMemoryPath = val
	}

	if val := os.Getenv("MAX_GOROUTINES"); val != "" {
		if count, err := strconv.Atoi(val); err == nil {
			cfg.MaxGoroutines = count
		}
	}

	if val := os.Getenv("BUFFER_SIZE"); val != "" {
		if count, err := strconv.Atoi(val); err == nil {
			cfg.BufferSize = count
		}
	}

	if val := os.Getenv("METRICS_INTERVAL_MS"); val != "" {
		if ms, err := strconv.Atoi(val); err == nil {
			cfg.MetricsInterval = time.Duration(ms) * time.Millisecond
		}
	}

	if val := os.Getenv("CONNECTION_TIMEOUT_SEC"); val != "" {
		if sec, err := strconv.Atoi(val); err == nil {
			cfg.ConnectionTimeout = time.Duration(sec) * time.Second
		}
	}

	return cfg
}

// Validate checks if configuration is valid
func (c *Config) Validate() error {
	if c.TargetPeerCount < 1 {
		return ErrInvalidTargetPeerCount
	}

	if c.MetricsInterval < time.Millisecond {
		return ErrInvalidMetricsInterval
	}

	if c.ConnectionTimeout < time.Second {
		return ErrInvalidConnectionTimeout
	}

	return nil
}

// Config errors
var (
	ErrInvalidTargetPeerCount   = &ConfigError{"target_peer_count must be >= 1"}
	ErrInvalidMetricsInterval   = &ConfigError{"metrics_interval must be >= 1ms"}
	ErrInvalidConnectionTimeout = &ConfigError{"connection_timeout must be >= 1s"}
)

type ConfigError struct {
	msg string
}

func (e *ConfigError) Error() string {
	return e.msg
}

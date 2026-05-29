package config

import (
	"os"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.TargetPeerCount != 20 {
		t.Errorf("expected TargetPeerCount=20, got %d", cfg.TargetPeerCount)
	}
	if cfg.EnableMDNS != true {
		t.Errorf("expected EnableMDNS=true")
	}
	if cfg.MetricsInterval != time.Second {
		t.Errorf("expected MetricsInterval=1s, got %v", cfg.MetricsInterval)
	}
	if cfg.ConnectionTimeout != 5*time.Second {
		t.Errorf("expected ConnectionTimeout=5s, got %v", cfg.ConnectionTimeout)
	}
	if cfg.MaxGoroutines != 10000 {
		t.Errorf("expected MaxGoroutines=10000, got %d", cfg.MaxGoroutines)
	}
	if cfg.BufferSize != 100 {
		t.Errorf("expected BufferSize=100, got %d", cfg.BufferSize)
	}
	if cfg.EnableLegacyTCPFallback {
		t.Errorf("expected EnableLegacyTCPFallback=false by default")
	}
	if len(cfg.ListenAddrs) != 1 || cfg.ListenAddrs[0] != "/ip4/0.0.0.0/udp/0/quic-v1" {
		t.Errorf("expected QUIC-only default listen addr, got %v", cfg.ListenAddrs)
	}
	// Bug 3 fix: socket paths should NOT have unix:// prefix
	if cfg.MLLayerAddr != "/tmp/omnyxnet_ml.sock" {
		t.Errorf("expected MLLayerAddr='/tmp/omnyxnet_ml.sock', got %s", cfg.MLLayerAddr)
	}
	if cfg.GoLayerAddr != "/tmp/omnyxnet_go.sock" {
		t.Errorf("expected GoLayerAddr='/tmp/omnyxnet_go.sock', got %s", cfg.GoLayerAddr)
	}
	if cfg.ControlAuthToken != "" {
		t.Errorf("expected ControlAuthToken to default to empty")
	}
	// New feature defaults
	if cfg.EnableWebTransport {
		t.Errorf("expected EnableWebTransport=false by default")
	}
	if cfg.EnableConnectionGating {
		t.Errorf("expected EnableConnectionGating=false by default")
	}
	if cfg.MaxConnsPerIP != 10 {
		t.Errorf("expected MaxConnsPerIP=10, got %d", cfg.MaxConnsPerIP)
	}
}

func TestLoadFromEnv(t *testing.T) {
	// Set environment variables
	os.Setenv("TARGET_PEER_COUNT", "50")
	os.Setenv("ENABLE_MDNS", "false")
	os.Setenv("ENABLE_LEGACY_TCP_FALLBACK", "true")
	os.Setenv("ML_LAYER_ADDR", "/tmp/test_ml.sock")
	os.Setenv("GO_LAYER_ADDR", "/tmp/test_go.sock")
	os.Setenv("SHARED_MEMORY_PATH", "/tmp/test_shm")
	os.Setenv("MAX_GOROUTINES", "5000")
	os.Setenv("BUFFER_SIZE", "200")
	os.Setenv("METRICS_INTERVAL_MS", "500")
	os.Setenv("CONNECTION_TIMEOUT_SEC", "10")
	os.Setenv("CONTROL_AUTH_TOKEN", "test-token")
	defer func() {
		os.Unsetenv("TARGET_PEER_COUNT")
		os.Unsetenv("ENABLE_MDNS")
		os.Unsetenv("ENABLE_LEGACY_TCP_FALLBACK")
		os.Unsetenv("ML_LAYER_ADDR")
		os.Unsetenv("GO_LAYER_ADDR")
		os.Unsetenv("SHARED_MEMORY_PATH")
		os.Unsetenv("MAX_GOROUTINES")
		os.Unsetenv("BUFFER_SIZE")
		os.Unsetenv("METRICS_INTERVAL_MS")
		os.Unsetenv("CONNECTION_TIMEOUT_SEC")
		os.Unsetenv("CONTROL_AUTH_TOKEN")
	}()

	cfg := LoadFromEnv()

	if cfg.TargetPeerCount != 50 {
		t.Errorf("expected TargetPeerCount=50, got %d", cfg.TargetPeerCount)
	}
	if cfg.EnableMDNS != false {
		t.Errorf("expected EnableMDNS=false")
	}
	if cfg.EnableLegacyTCPFallback != true {
		t.Errorf("expected EnableLegacyTCPFallback=true")
	}
	if cfg.MLLayerAddr != "/tmp/test_ml.sock" {
		t.Errorf("expected MLLayerAddr='/tmp/test_ml.sock', got %s", cfg.MLLayerAddr)
	}
	if cfg.GoLayerAddr != "/tmp/test_go.sock" {
		t.Errorf("expected GoLayerAddr='/tmp/test_go.sock', got %s", cfg.GoLayerAddr)
	}
	if cfg.SharedMemoryPath != "/tmp/test_shm" {
		t.Errorf("expected SharedMemoryPath='/tmp/test_shm', got %s", cfg.SharedMemoryPath)
	}
	if cfg.MaxGoroutines != 5000 {
		t.Errorf("expected MaxGoroutines=5000, got %d", cfg.MaxGoroutines)
	}
	if cfg.BufferSize != 200 {
		t.Errorf("expected BufferSize=200, got %d", cfg.BufferSize)
	}
	if cfg.MetricsInterval != 500*time.Millisecond {
		t.Errorf("expected MetricsInterval=500ms, got %v", cfg.MetricsInterval)
	}
	if cfg.ConnectionTimeout != 10*time.Second {
		t.Errorf("expected ConnectionTimeout=10s, got %v", cfg.ConnectionTimeout)
	}
	if cfg.ControlAuthToken != "test-token" {
		t.Errorf("expected ControlAuthToken='test-token', got %s", cfg.ControlAuthToken)
	}
}

func TestLoadFromEnvNewFeatures(t *testing.T) {
	t.Setenv("ENABLE_WEB_TRANSPORT", "true")
	t.Setenv("ENABLE_CONNECTION_GATING", "true")
	t.Setenv("MAX_CONNS_PER_IP", "5")

	cfg := LoadFromEnv()

	if !cfg.EnableWebTransport {
		t.Errorf("expected EnableWebTransport=true")
	}
	if !cfg.EnableConnectionGating {
		t.Errorf("expected EnableConnectionGating=true")
	}
	if cfg.MaxConnsPerIP != 5 {
		t.Errorf("expected MaxConnsPerIP=5, got %d", cfg.MaxConnsPerIP)
	}
}

func TestLoadFromEnvInvalidValues(t *testing.T) {
	// Test that invalid env values are silently ignored (use defaults)
	os.Setenv("TARGET_PEER_COUNT", "invalid")
	os.Setenv("ENABLE_MDNS", "notabool")
	os.Setenv("MAX_GOROUTINES", "abc")
	defer func() {
		os.Unsetenv("TARGET_PEER_COUNT")
		os.Unsetenv("ENABLE_MDNS")
		os.Unsetenv("MAX_GOROUTINES")
	}()

	cfg := LoadFromEnv()

	// Should use defaults when parsing fails
	if cfg.TargetPeerCount != 20 {
		t.Errorf("expected default TargetPeerCount=20, got %d", cfg.TargetPeerCount)
	}
	if cfg.EnableMDNS != true {
		t.Errorf("expected default EnableMDNS=true")
	}
	if cfg.MaxGoroutines != 10000 {
		t.Errorf("expected default MaxGoroutines=10000, got %d", cfg.MaxGoroutines)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		modify  func(*Config)
		wantErr bool
	}{
		{"valid default config", func(c *Config) {}, false},
		{"zero peer count", func(c *Config) { c.TargetPeerCount = 0 }, true},
		{"negative peer count", func(c *Config) { c.TargetPeerCount = -1 }, true},
		{"too small metrics interval", func(c *Config) { c.MetricsInterval = 100 * time.Microsecond }, true},
		{"too small connection timeout", func(c *Config) { c.ConnectionTimeout = 500 * time.Millisecond }, true},
		{"valid custom config", func(c *Config) {
			c.TargetPeerCount = 100
			c.MetricsInterval = 5 * time.Second
			c.ConnectionTimeout = 30 * time.Second
		}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tt.modify(cfg)
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

package config

import (
	"os"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	t.Parallel()
	cfg := DefaultConfig()

	if cfg == nil {
		t.Fatal("DefaultConfig() returned nil")
	}
	if cfg.MaxConcurrentTasks != 100 {
		t.Errorf("MaxConcurrentTasks = %d, want 100", cfg.MaxConcurrentTasks)
	}
	if cfg.MaxMemoryPerTaskMB != 512 {
		t.Errorf("MaxMemoryPerTaskMB = %d, want 512", cfg.MaxMemoryPerTaskMB)
	}
	if cfg.DefaultTimeoutMs != 30000 {
		t.Errorf("DefaultTimeoutMs = %d, want 30000", cfg.DefaultTimeoutMs)
	}
	if cfg.TEEType != TEETypeNone {
		t.Errorf("TEEType = %v, want None", cfg.TEEType)
	}
	if !cfg.EnableEncryption {
		t.Error("EnableEncryption should default to true")
	}
	if cfg.EnclavePoolSize != 10 {
		t.Errorf("EnclavePoolSize = %d, want 10", cfg.EnclavePoolSize)
	}
	if cfg.EnclaveMaxMemoryMB != 2048 {
		t.Errorf("EnclaveMaxMemoryMB = %d, want 2048", cfg.EnclaveMaxMemoryMB)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "info")
	}
	if cfg.MetricsPort != 9090 {
		t.Errorf("MetricsPort = %d, want 9090", cfg.MetricsPort)
	}
}

func TestDefaultConfigValidates(t *testing.T) {
	t.Parallel()
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig() should be valid, got error: %v", err)
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{
			name:    "valid default",
			mutate:  func(c *Config) {},
			wantErr: false,
		},
		{
			name:    "zero concurrent tasks",
			mutate:  func(c *Config) { c.MaxConcurrentTasks = 0 },
			wantErr: true,
		},
		{
			name:    "negative concurrent tasks",
			mutate:  func(c *Config) { c.MaxConcurrentTasks = -1 },
			wantErr: true,
		},
		{
			name:    "zero memory",
			mutate:  func(c *Config) { c.MaxMemoryPerTaskMB = 0 },
			wantErr: true,
		},
		{
			name:    "timeout too low",
			mutate:  func(c *Config) { c.DefaultTimeoutMs = 999 },
			wantErr: true,
		},
		{
			name:    "timeout at boundary",
			mutate:  func(c *Config) { c.DefaultTimeoutMs = 1000 },
			wantErr: false,
		},
		{
			name:    "zero wasmtime limit",
			mutate:  func(c *Config) { c.WasmtimeInstanceLimit = 0 },
			wantErr: true,
		},
		{
			name:    "zero enclave pool",
			mutate:  func(c *Config) { c.EnclavePoolSize = 0 },
			wantErr: true,
		},
		{
			name:    "enclave memory too low",
			mutate:  func(c *Config) { c.EnclaveMaxMemoryMB = 63 },
			wantErr: true,
		},
		{
			name:    "enclave memory at boundary",
			mutate:  func(c *Config) { c.EnclaveMaxMemoryMB = 64 },
			wantErr: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := DefaultConfig()
			tc.mutate(cfg)
			err := cfg.Validate()
			if (err != nil) != tc.wantErr {
				t.Errorf("Validate() error = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestLoadFromEnv(t *testing.T) {
	// Not parallel: modifies environment variables

	t.Run("all defaults without env", func(t *testing.T) {
		// Clear any relevant env vars
		envVars := []string{
			"MAX_CONCURRENT_TASKS", "MAX_MEMORY_PER_TASK_MB", "DEFAULT_TIMEOUT_MS",
			"TEE_TYPE", "ENABLE_REMOTE_ATTESTATION", "REQUIRE_ATTESTATION",
			"DATA_DIR", "LOG_LEVEL", "METRICS_ENABLED", "METRICS_PORT",
		}
		for _, e := range envVars {
			os.Unsetenv(e)
		}

		cfg := LoadFromEnv()
		if cfg.MaxConcurrentTasks != 100 {
			t.Errorf("MaxConcurrentTasks = %d, want 100", cfg.MaxConcurrentTasks)
		}
	})

	t.Run("MAX_CONCURRENT_TASKS", func(t *testing.T) {
		os.Setenv("MAX_CONCURRENT_TASKS", "42")
		defer os.Unsetenv("MAX_CONCURRENT_TASKS")

		cfg := LoadFromEnv()
		if cfg.MaxConcurrentTasks != 42 {
			t.Errorf("MaxConcurrentTasks = %d, want 42", cfg.MaxConcurrentTasks)
		}
	})

	t.Run("MAX_CONCURRENT_TASKS invalid", func(t *testing.T) {
		os.Setenv("MAX_CONCURRENT_TASKS", "not-a-number")
		defer os.Unsetenv("MAX_CONCURRENT_TASKS")

		cfg := LoadFromEnv()
		if cfg.MaxConcurrentTasks != 100 {
			t.Errorf("MaxConcurrentTasks = %d, want default 100", cfg.MaxConcurrentTasks)
		}
	})

	t.Run("MAX_MEMORY_PER_TASK_MB", func(t *testing.T) {
		os.Setenv("MAX_MEMORY_PER_TASK_MB", "1024")
		defer os.Unsetenv("MAX_MEMORY_PER_TASK_MB")

		cfg := LoadFromEnv()
		if cfg.MaxMemoryPerTaskMB != 1024 {
			t.Errorf("MaxMemoryPerTaskMB = %d, want 1024", cfg.MaxMemoryPerTaskMB)
		}
	})

	t.Run("DEFAULT_TIMEOUT_MS", func(t *testing.T) {
		os.Setenv("DEFAULT_TIMEOUT_MS", "60000")
		defer os.Unsetenv("DEFAULT_TIMEOUT_MS")

		cfg := LoadFromEnv()
		if cfg.DefaultTimeoutMs != 60000 {
			t.Errorf("DefaultTimeoutMs = %d, want 60000", cfg.DefaultTimeoutMs)
		}
	})

	t.Run("TEE_TYPE intel_sgx", func(t *testing.T) {
		os.Setenv("TEE_TYPE", "intel_sgx")
		defer os.Unsetenv("TEE_TYPE")

		cfg := LoadFromEnv()
		if cfg.TEEType != TEETypeIntelSGX {
			t.Errorf("TEEType = %v, want IntelSGX", cfg.TEEType)
		}
	})

	t.Run("TEE_TYPE amd_sev_snp", func(t *testing.T) {
		os.Setenv("TEE_TYPE", "amd_sev_snp")
		defer os.Unsetenv("TEE_TYPE")

		cfg := LoadFromEnv()
		if cfg.TEEType != TEETypeAMDSevSNP {
			t.Errorf("TEEType = %v, want AMDSevSNP", cfg.TEEType)
		}
	})

	t.Run("TEE_TYPE any", func(t *testing.T) {
		os.Setenv("TEE_TYPE", "any")
		defer os.Unsetenv("TEE_TYPE")

		cfg := LoadFromEnv()
		if cfg.TEEType != TEETypeAny {
			t.Errorf("TEEType = %v, want Any", cfg.TEEType)
		}
	})

	t.Run("TEE_TYPE unknown defaults to none", func(t *testing.T) {
		os.Setenv("TEE_TYPE", "unknown")
		defer os.Unsetenv("TEE_TYPE")

		cfg := LoadFromEnv()
		if cfg.TEEType != TEETypeNone {
			t.Errorf("TEEType = %v, want None", cfg.TEEType)
		}
	})

	t.Run("ENABLE_REMOTE_ATTESTATION true", func(t *testing.T) {
		os.Setenv("ENABLE_REMOTE_ATTESTATION", "true")
		defer os.Unsetenv("ENABLE_REMOTE_ATTESTATION")

		cfg := LoadFromEnv()
		if !cfg.EnableRemoteAttestation {
			t.Error("EnableRemoteAttestation should be true")
		}
	})

	t.Run("REQUIRE_ATTESTATION true", func(t *testing.T) {
		os.Setenv("REQUIRE_ATTESTATION", "true")
		defer os.Unsetenv("REQUIRE_ATTESTATION")

		cfg := LoadFromEnv()
		if !cfg.RequireAttestation {
			t.Error("RequireAttestation should be true")
		}
	})

	t.Run("DATA_DIR", func(t *testing.T) {
		os.Setenv("DATA_DIR", "/custom/path")
		defer os.Unsetenv("DATA_DIR")

		cfg := LoadFromEnv()
		if cfg.DataDir != "/custom/path" {
			t.Errorf("DataDir = %q, want %q", cfg.DataDir, "/custom/path")
		}
	})

	t.Run("LOG_LEVEL", func(t *testing.T) {
		os.Setenv("LOG_LEVEL", "debug")
		defer os.Unsetenv("LOG_LEVEL")

		cfg := LoadFromEnv()
		if cfg.LogLevel != "debug" {
			t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, "debug")
		}
	})

	t.Run("METRICS_ENABLED", func(t *testing.T) {
		os.Setenv("METRICS_ENABLED", "true")
		defer os.Unsetenv("METRICS_ENABLED")

		cfg := LoadFromEnv()
		if !cfg.MetricsEnabled {
			t.Error("MetricsEnabled should be true")
		}
	})

	t.Run("METRICS_PORT", func(t *testing.T) {
		os.Setenv("METRICS_PORT", "8080")
		defer os.Unsetenv("METRICS_PORT")

		cfg := LoadFromEnv()
		if cfg.MetricsPort != 8080 {
			t.Errorf("MetricsPort = %d, want 8080", cfg.MetricsPort)
		}
	})
}

func TestTEETypeString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		tee  TEEType
		want string
	}{
		{TEETypeNone, "none"},
		{TEETypeIntelSGX, "intel_sgx"},
		{TEETypeAMDSevSNP, "amd_sev_snp"},
		{TEETypeAny, "any"},
		{TEEType(99), "none"},
	}
	for _, tc := range tests {
		if got := tc.tee.String(); got != tc.want {
			t.Errorf("TEEType(%d).String() = %q, want %q", tc.tee, got, tc.want)
		}
	}
}

func TestParseTEEType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input string
		want  TEEType
	}{
		{"intel_sgx", TEETypeIntelSGX},
		{"amd_sev_snp", TEETypeAMDSevSNP},
		{"any", TEETypeAny},
		{"none", TEETypeNone},
		{"", TEETypeNone},
		{"unknown", TEETypeNone},
	}
	for _, tc := range tests {
		if got := ParseTEEType(tc.input); got != tc.want {
			t.Errorf("ParseTEEType(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestTEETypeRoundTrip(t *testing.T) {
	t.Parallel()
	types := []TEEType{TEETypeNone, TEETypeIntelSGX, TEETypeAMDSevSNP, TEETypeAny}
	for _, tee := range types {
		parsed := ParseTEEType(tee.String())
		if parsed != tee {
			t.Errorf("round-trip failed for %v: got %v", tee, parsed)
		}
	}
}

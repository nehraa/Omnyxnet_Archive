package client_protocol

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewClient(t *testing.T) {
	t.Parallel()

	t.Run("without key path", func(t *testing.T) {
		t.Parallel()
		client, err := NewClient(&ClientConfig{})
		if err != nil {
			t.Fatalf("NewClient() error = %v", err)
		}
		if client == nil {
			t.Fatal("NewClient() returned nil")
		}
		if client.keyPair == nil {
			t.Fatal("key pair not generated")
		}
	})

	t.Run("with nonexistent key path generates new key", func(t *testing.T) {
		t.Parallel()
		client, err := NewClient(&ClientConfig{KeyPath: "/nonexistent/key.pem"})
		if err != nil {
			t.Fatalf("NewClient() error = %v", err)
		}
		if client.keyPair == nil {
			t.Fatal("key pair not generated")
		}
	})

	t.Run("with valid key file", func(t *testing.T) {
		t.Parallel()
		// Create a client and save its key
		tmpDir := t.TempDir()
		keyPath := filepath.Join(tmpDir, "test.pem")

		c1, _ := NewClient(&ClientConfig{})
		if err := c1.SaveKey(keyPath); err != nil {
			t.Fatalf("SaveKey() error = %v", err)
		}

		// Create new client with saved key
		c2, err := NewClient(&ClientConfig{KeyPath: keyPath})
		if err != nil {
			t.Fatalf("NewClient() with key file error = %v", err)
		}

		// Keys should match
		pub1 := c1.GetPublicKey()
		pub2 := c2.GetPublicKey()
		if !bytes.Equal(pub1, pub2) {
			t.Fatal("loaded key should match saved key")
		}
	})

	t.Run("with invalid key file", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		keyPath := filepath.Join(tmpDir, "bad.pem")
		os.WriteFile(keyPath, []byte("-----BEGIN RSA PRIVATE KEY-----\ndGhpcyBpcyBub3QgYSB2YWxpZCBSU0Ega2V5\n-----END RSA PRIVATE KEY-----\n"), 0600)

		_, err := NewClient(&ClientConfig{KeyPath: keyPath})
		if err == nil {
			t.Fatal("expected error for invalid key file")
		}
	})
}

func TestConnectDisconnect(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	if err := client.Connect(); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	if err := client.Disconnect(); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}
}

func TestDisconnectCancelsPendingTasks(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	taskID, _ := client.SubmitTask(&TaskSubmission{
		WasmModule: []byte("wasm"),
		InputData:  []byte("data"),
	})

	_ = client.Disconnect()

	status, err := client.GetTaskStatus(taskID)
	if err != nil {
		t.Fatalf("GetTaskStatus() error = %v", err)
	}
	if status.Status != "cancelled" {
		t.Fatalf("Status = %q, want %q", status.Status, "cancelled")
	}
}

func TestSubmitTask(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	taskID, err := client.SubmitTask(&TaskSubmission{
		WasmModule: []byte("wasm module"),
		InputData:  []byte("input data"),
		ResourceRequirements: ResourceRequirements{
			MaxMemoryMb: 256,
			Priority:    1,
		},
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}
	if taskID == "" {
		t.Fatal("SubmitTask() returned empty ID")
	}
	if len(taskID) != 64 { // 32 bytes hex encoded
		t.Fatalf("taskID length = %d, want 64", len(taskID))
	}
}

func TestSubmitTaskUniqueIDs(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	ids := make(map[string]bool)
	for i := 0; i < 100; i++ {
		id, err := client.SubmitTask(&TaskSubmission{WasmModule: []byte("w"), InputData: []byte("i")})
		if err != nil {
			t.Fatalf("iteration %d: SubmitTask() error = %v", i, err)
		}
		if ids[id] {
			t.Fatalf("duplicate task ID at iteration %d", i)
		}
		ids[id] = true
	}
}

func TestGetTaskStatus(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	t.Run("found", func(t *testing.T) {
		t.Parallel()
		taskID, _ := client.SubmitTask(&TaskSubmission{WasmModule: []byte("w"), InputData: []byte("i")})

		status, err := client.GetTaskStatus(taskID)
		if err != nil {
			t.Fatalf("GetTaskStatus() error = %v", err)
		}
		if status.TaskID != taskID {
			t.Fatalf("TaskID = %q, want %q", status.TaskID, taskID)
		}
		if status.Status != "pending" {
			t.Fatalf("Status = %q, want %q", status.Status, "pending")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		_, err := client.GetTaskStatus("nonexistent-task-id")
		if err == nil {
			t.Fatal("expected error for missing task")
		}
	})
}

func TestCancelTask(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	t.Run("pending task", func(t *testing.T) {
		t.Parallel()
		taskID, _ := client.SubmitTask(&TaskSubmission{WasmModule: []byte("w"), InputData: []byte("i")})

		if err := client.CancelTask(taskID); err != nil {
			t.Fatalf("CancelTask() error = %v", err)
		}

		status, _ := client.GetTaskStatus(taskID)
		if status.Status != "cancelled" {
			t.Fatalf("Status = %q, want %q", status.Status, "cancelled")
		}
	})

	t.Run("non-pending task", func(t *testing.T) {
		t.Parallel()
		taskID, _ := client.SubmitTask(&TaskSubmission{WasmModule: []byte("w"), InputData: []byte("i")})
		// Cancel once (now it's "cancelled")
		_ = client.CancelTask(taskID)

		// Try to cancel again
		err := client.CancelTask(taskID)
		if err == nil {
			t.Fatal("expected error for non-pending cancel")
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		err := client.CancelTask("does-not-exist")
		if err == nil {
			t.Fatal("expected error for missing task")
		}
	})
}

func TestGetTaskResult(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	taskID, _ := client.SubmitTask(&TaskSubmission{WasmModule: []byte("w"), InputData: []byte("i")})

	// Not completed yet
	_, err := client.GetTaskResult(taskID)
	if err == nil {
		t.Fatal("expected error for incomplete task")
	}
}

func TestEncryptTaskData(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	// Generate an enclave key pair
	enclaveKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	enclavePubBytes := x509.MarshalPKCS1PublicKey(&enclaveKey.PublicKey)

	data := []byte("sensitive task data")
	encData, encKey, err := client.EncryptTaskData(data, enclavePubBytes)
	if err != nil {
		t.Fatalf("EncryptTaskData() error = %v", err)
	}

	if bytes.Equal(encData, data) {
		t.Fatal("encrypted data should differ from original")
	}

	if len(encKey) == 0 {
		t.Fatal("encrypted key is empty")
	}

	// Verify we can decrypt the session key with enclave private key
	sessionKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, enclaveKey, encKey, []byte("omnyxnet_enclave"))
	if err != nil {
		t.Fatalf("failed to decrypt session key: %v", err)
	}

	// Decrypt data with session key (XOR)
	decrypted := make([]byte, len(encData))
	for i := range encData {
		decrypted[i] = encData[i] ^ sessionKey[i%len(sessionKey)]
	}
	if !bytes.Equal(decrypted, data) {
		t.Fatal("decrypted data does not match original")
	}
}

func TestEncryptTaskDataNilPubKey(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	_, _, err := client.EncryptTaskData([]byte("data"), nil)
	if err == nil {
		t.Fatal("expected error for nil public key")
	}
}

func TestEncryptTaskDataInvalidPubKey(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	_, _, err := client.EncryptTaskData([]byte("data"), []byte("bad key"))
	if err == nil {
		t.Fatal("expected error for invalid public key")
	}
}

// --- End-to-end: EncryptResult → DecryptResult round-trip ---

func TestEncryptResultDecryptResultRoundTrip(t *testing.T) {
	t.Parallel()

	// Create client (acts as the issuer)
	client, _ := NewClient(&ClientConfig{})
	issuerPubKey := client.GetPublicKey()

	// Simulate enclave encrypting result for issuer
	result := []byte("computation result from enclave")

	// Generate session key
	sessionKey := make([]byte, 32)
	_, _ = rand.Read(sessionKey)

	// XOR encrypt result
	encResult := make([]byte, len(result))
	for i := range result {
		encResult[i] = result[i] ^ sessionKey[i%len(sessionKey)]
	}

	// Encrypt session key with issuer's public key
	pubKey, err := x509.ParsePKCS1PublicKey(issuerPubKey)
	if err != nil {
		t.Fatalf("failed to parse issuer pub key: %v", err)
	}
	encKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pubKey, sessionKey, []byte("omnyxnet_result"))
	if err != nil {
		t.Fatalf("failed to encrypt session key: %v", err)
	}

	// Build the combined output format: [encryptedData | 2-byte keyLen | encryptedKey]
	output := make([]byte, len(encResult)+2+len(encKey))
	copy(output, encResult)
	output[len(encResult)] = byte(len(encKey) >> 8)
	output[len(encResult)+1] = byte(len(encKey) & 0xFF)
	copy(output[len(encResult)+2:], encKey)

	// Client decrypts
	decrypted, err := client.DecryptResult(output)
	if err != nil {
		t.Fatalf("DecryptResult() error = %v", err)
	}

	if !bytes.Equal(decrypted, result) {
		t.Fatalf("round-trip mismatch: got %q, want %q", decrypted, result)
	}
}

func TestDecryptResultInvalidInput(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	tests := []struct {
		name  string
		input []byte
	}{
		{"nil", nil},
		{"empty", []byte{}},
		{"too short", []byte{0x01, 0x02}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.DecryptResult(tc.input)
			if err == nil {
				t.Fatal("expected error for invalid input")
			}
		})
	}
}

func TestGetPublicKey(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	pub := client.GetPublicKey()
	if len(pub) == 0 {
		t.Fatal("GetPublicKey() returned empty")
	}

	// Should be parseable
	_, err := x509.ParsePKCS1PublicKey(pub)
	if err != nil {
		t.Fatalf("public key not parseable: %v", err)
	}
}

func TestSaveKey(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})
	tmpDir := t.TempDir()
	keyPath := filepath.Join(tmpDir, "key.pem")

	if err := client.SaveKey(keyPath); err != nil {
		t.Fatalf("SaveKey() error = %v", err)
	}

	data, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("failed to read key file: %v", err)
	}
	if !bytes.Contains(data, []byte("RSA PRIVATE KEY")) {
		t.Fatal("saved file does not contain RSA PRIVATE KEY")
	}
}

func TestQueryPeers(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})
	peers, err := client.QueryPeers()
	if err != nil {
		t.Fatalf("QueryPeers() error = %v", err)
	}
	// Returns empty list in simulation
	if peers == nil {
		t.Fatal("QueryPeers() returned nil")
	}
}

func TestGetPeerStatus(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})
	status, err := client.GetPeerStatus("peer-123")
	if err != nil {
		t.Fatalf("GetPeerStatus() error = %v", err)
	}
	if status.PeerInfo.PeerID != "peer-123" {
		t.Fatalf("PeerID = %q, want %q", status.PeerInfo.PeerID, "peer-123")
	}
}

func TestRequestAttestation(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})
	result, err := client.RequestAttestation("peer-1")
	if err != nil {
		t.Fatalf("RequestAttestation() error = %v", err)
	}
	// Simulation returns not-implemented
	if result.Valid {
		t.Fatal("expected invalid attestation in simulation mode")
	}
}

func TestVerifyAttestation(t *testing.T) {
	t.Parallel()
	client, _ := NewClient(&ClientConfig{})

	err := client.VerifyAttestation(nil, nil)
	if err == nil {
		t.Fatal("expected error for nil attestation")
	}

	err = client.VerifyAttestation(&AttestationResponse{}, nil)
	if err != nil {
		t.Fatalf("VerifyAttestation() error = %v", err)
	}
}

// --- CLIClient ---

func TestNewCLIClient(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	cli, err := NewCLIClient(&ClientConfig{}, &buf)
	if err != nil {
		t.Fatalf("NewCLIClient() error = %v", err)
	}
	if cli == nil {
		t.Fatal("NewCLIClient() returned nil")
	}
	if cli.GetClient() == nil {
		t.Fatal("GetClient() returned nil")
	}
}

func TestCLIClientRunCLI(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	cli, _ := NewCLIClient(&ClientConfig{}, &buf)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	err := cli.RunCLI(ctx)
	if err != nil {
		t.Fatalf("RunCLI() error = %v", err)
	}

	output := buf.String()
	if !bytes.Contains([]byte(output), []byte("Connected to network")) {
		t.Error("expected 'Connected to network' in output")
	}
}

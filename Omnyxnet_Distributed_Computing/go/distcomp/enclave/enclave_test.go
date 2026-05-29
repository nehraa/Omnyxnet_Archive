package enclave

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"testing"
)

// --- EnclaveManager creation ---

func TestNewEnclaveManager(t *testing.T) {
	t.Parallel()
	em, err := NewEnclaveManager(2048, true)
	if err != nil {
		t.Fatalf("NewEnclaveManager() error = %v", err)
	}
	if em.keyPair == nil {
		t.Fatal("key pair not generated")
	}
	if len(em.measurement) == 0 {
		t.Fatal("measurement not generated")
	}
	if em.maxMemory != 2048 {
		t.Fatalf("maxMemory = %d, want 2048", em.maxMemory)
	}
}

func TestGetPublicKey(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	pub := em.GetPublicKey()
	if pub == nil {
		t.Fatal("GetPublicKey() returned nil")
	}
	if pub.N == nil {
		t.Fatal("public key has nil N")
	}
}

func TestGetPublicKeyBytes(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	b, err := em.GetPublicKeyBytes()
	if err != nil {
		t.Fatalf("GetPublicKeyBytes() error = %v", err)
	}
	if len(b) == 0 {
		t.Fatal("empty public key bytes")
	}
	// Should be parseable
	_, err = x509.ParsePKCS1PublicKey(b)
	if err != nil {
		t.Fatalf("key bytes not parseable: %v", err)
	}
}

func TestGetMeasurement(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	m := em.GetMeasurement()
	if len(m) != 32 {
		t.Fatalf("measurement len = %d, want 32", len(m))
	}
}

// --- CreateEnclave ---

func TestCreateEnclave(t *testing.T) {
	t.Parallel()

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		em, _ := NewEnclaveManager(2048, false)
		enc, err := em.CreateEnclave("enc-1", 512)
		if err != nil {
			t.Fatalf("CreateEnclave() error = %v", err)
		}
		if enc.ID != "enc-1" {
			t.Fatalf("ID = %q, want %q", enc.ID, "enc-1")
		}
		if enc.Status != EnclaveStatusReady {
			t.Fatalf("Status = %v, want Ready", enc.Status)
		}
		if enc.MaxMemoryMB != 512 {
			t.Fatalf("MaxMemoryMB = %d, want 512", enc.MaxMemoryMB)
		}
	})

	t.Run("duplicate ID", func(t *testing.T) {
		t.Parallel()
		em, _ := NewEnclaveManager(2048, false)
		_, _ = em.CreateEnclave("dup", 256)
		_, err := em.CreateEnclave("dup", 256)
		if err == nil {
			t.Fatal("expected error for duplicate ID")
		}
	})

	t.Run("insufficient memory", func(t *testing.T) {
		t.Parallel()
		em, _ := NewEnclaveManager(256, false)
		_, _ = em.CreateEnclave("a", 200)
		_, err := em.CreateEnclave("b", 100) // 200+100 > 256
		if err == nil {
			t.Fatal("expected error for insufficient memory")
		}
	})
}

// --- GetEnclave / DestroyEnclave ---

func TestGetEnclave(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	_, _ = em.CreateEnclave("test", 128)

	enc, err := em.GetEnclave("test")
	if err != nil {
		t.Fatalf("GetEnclave() error = %v", err)
	}
	if enc.ID != "test" {
		t.Fatalf("wrong enclave returned")
	}

	_, err = em.GetEnclave("nonexistent")
	if err == nil {
		t.Fatal("expected error for missing enclave")
	}
}

func TestDestroyEnclave(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	_, _ = em.CreateEnclave("destroy-me", 128)

	if err := em.DestroyEnclave("destroy-me"); err != nil {
		t.Fatalf("DestroyEnclave() error = %v", err)
	}
	_, err := em.GetEnclave("destroy-me")
	if err == nil {
		t.Fatal("enclave should be gone after destroy")
	}

	// Destroy non-existent
	if err := em.DestroyEnclave("nope"); err == nil {
		t.Fatal("expected error for missing enclave")
	}
}

func TestDestroyBusyEnclave(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	enc, _ := em.CreateEnclave("busy", 128)
	enc.Status = EnclaveStatusBusy

	err := em.DestroyEnclave("busy")
	if err == nil {
		t.Fatal("expected error for busy enclave")
	}
}

// --- EncryptData / DecryptData round-trip ---

func TestEncryptDecryptRoundTrip(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	plaintext := []byte("hello enclave world!")
	ciphertext, err := em.EncryptData(plaintext)
	if err != nil {
		t.Fatalf("EncryptData() error = %v", err)
	}

	decrypted, err := em.DecryptData(ciphertext)
	if err != nil {
		t.Fatalf("DecryptData() error = %v", err)
	}

	if !bytes.Equal(plaintext, decrypted) {
		t.Fatal("round-trip mismatch")
	}
}

func TestDecryptInvalidData(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)
	_, err := em.DecryptData([]byte("not encrypted"))
	if err == nil {
		t.Fatal("expected error for invalid ciphertext")
	}
}

// --- Attestation ---

func TestGenerateAndVerifyAttestation(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)

	quote, err := em.GenerateAttestationQuote(nonce)
	if err != nil {
		t.Fatalf("GenerateAttestationQuote() error = %v", err)
	}

	measurement := em.GetMeasurement()
	measurementHex := fmt.Sprintf("%x", measurement)

	result := em.VerifyAttestation(quote, nonce, []string{measurementHex})
	if !result.Valid {
		t.Fatalf("VerifyAttestation() not valid: %v", result.Error)
	}
	if result.EnclavePubkey == nil {
		t.Fatal("EnclavePubkey is nil in attestation result")
	}
	if !bytes.Equal(result.EnclaveMeasurement, measurement) {
		t.Fatal("measurement mismatch in attestation result")
	}
}

func TestAttestationNonceMismatch(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)

	quote, _ := em.GenerateAttestationQuote(nonce)

	wrongNonce := make([]byte, 32)
	_, _ = rand.Read(wrongNonce)

	result := em.VerifyAttestation(quote, wrongNonce, nil)
	if result.Valid {
		t.Fatal("expected invalid result for wrong nonce")
	}
	if result.Error == nil {
		t.Fatal("expected error for nonce mismatch")
	}
}

func TestAttestation2ByteLengthEncoding(t *testing.T) {
	// RSA-2048 public keys are >255 bytes, verifying 2-byte encoding works
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	pubKeyBytes, _ := em.GetPublicKeyBytes()
	if len(pubKeyBytes) <= 255 {
		t.Fatalf("expected pub key > 255 bytes for RSA-2048, got %d", len(pubKeyBytes))
	}

	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)

	quote, err := em.GenerateAttestationQuote(nonce)
	if err != nil {
		t.Fatalf("GenerateAttestationQuote() error = %v", err)
	}

	measurementHex := fmt.Sprintf("%x", em.GetMeasurement())
	result := em.VerifyAttestation(quote, nonce, []string{measurementHex})
	if !result.Valid {
		t.Fatalf("attestation failed with large key: %v", result.Error)
	}
}

func TestVerifyAttestationInvalidQuote(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	tests := []struct {
		name  string
		quote []byte
	}{
		{"too short", []byte("QUO")},
		{"wrong header", []byte("WRONG0000")},
		{"truncated after header", []byte("QUOTE")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := em.VerifyAttestation(tc.quote, []byte("nonce"), nil)
			if result.Valid {
				t.Fatal("expected invalid result")
			}
		})
	}
}

func TestVerifyAttestationUnknownMeasurement(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)

	quote, _ := em.GenerateAttestationQuote(nonce)

	result := em.VerifyAttestation(quote, nonce, []string{"deadbeef"})
	if result.Valid {
		t.Fatal("expected invalid for unknown measurement")
	}
}

// --- BlindComputeEnclave ---

func TestBlindComputeEncryptDecryptRoundTrip(t *testing.T) {
	t.Parallel()
	bce, err := NewBlindComputeEnclave(1024, false)
	if err != nil {
		t.Fatalf("NewBlindComputeEnclave() error = %v", err)
	}

	original := []byte("secret data for blind computation")
	encData, encKey, err := bce.EncryptForEnclave(original)
	if err != nil {
		t.Fatalf("EncryptForEnclave() error = %v", err)
	}

	// Verify data is actually encrypted (not the same as original)
	if bytes.Equal(encData, original) {
		t.Fatal("encrypted data should differ from original")
	}

	decrypted, err := bce.DecryptInEnclave(encData, encKey)
	if err != nil {
		t.Fatalf("DecryptInEnclave() error = %v", err)
	}

	if !bytes.Equal(original, decrypted) {
		t.Fatalf("round-trip mismatch: got %q, want %q", decrypted, original)
	}
}

func TestBlindComputeDecryptActuallyDecrypts(t *testing.T) {
	// Regression test: verify decrypted data == original, not encrypted data
	t.Parallel()
	bce, _ := NewBlindComputeEnclave(1024, false)

	original := []byte("this must be recoverable")
	encData, encKey, _ := bce.EncryptForEnclave(original)
	decrypted, _ := bce.DecryptInEnclave(encData, encKey)

	if bytes.Equal(decrypted, encData) {
		t.Fatal("DecryptInEnclave returned encrypted data unchanged")
	}
	if !bytes.Equal(decrypted, original) {
		t.Fatal("DecryptInEnclave did not return original data")
	}
}

func TestEncryptResult(t *testing.T) {
	t.Parallel()

	// Generate an "issuer" key pair
	issuerKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("failed to generate issuer key: %v", err)
	}
	issuerPubBytes := x509.MarshalPKCS1PublicKey(&issuerKey.PublicKey)

	bce, _ := NewBlindComputeEnclave(1024, false)
	result := []byte("computation result")

	encrypted, err := bce.EncryptResult(result, issuerPubBytes)
	if err != nil {
		t.Fatalf("EncryptResult() error = %v", err)
	}

	if len(encrypted) == 0 {
		t.Fatal("encrypted result is empty")
	}
	if bytes.Equal(encrypted[:len(result)], result) {
		t.Fatal("result appears unencrypted")
	}
}

func TestEncryptResultInvalidIssuerKey(t *testing.T) {
	t.Parallel()
	bce, _ := NewBlindComputeEnclave(1024, false)
	_, err := bce.EncryptResult([]byte("data"), []byte("bad key"))
	if err == nil {
		t.Fatal("expected error for invalid issuer key")
	}
}

// --- Known Measurement Verification ---

func TestKnownMeasurementVerification(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	measurement := em.GetMeasurement()
	measurementHex := fmt.Sprintf("%x", measurement)

	// Not added yet
	if em.VerifyMeasurement(measurement) {
		t.Fatal("should not verify unknown measurement")
	}

	em.AddKnownMeasurement(measurementHex)

	if !em.VerifyMeasurement(measurement) {
		t.Fatal("should verify known measurement")
	}
}

// --- Memory Tracking ---

func TestMemoryTracking(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	_, _ = em.CreateEnclave("a", 400)
	_, _ = em.CreateEnclave("b", 400)

	// Should fail: 400+400+300 > 1024
	_, err := em.CreateEnclave("c", 300)
	if err == nil {
		t.Fatal("expected error for exceeding memory limit")
	}

	// Destroy one, then create should succeed
	_ = em.DestroyEnclave("a")
	_, err = em.CreateEnclave("c", 300)
	if err != nil {
		t.Fatalf("CreateEnclave() after destroy error = %v", err)
	}
}

// --- GetAllEnclaves ---

func TestGetAllEnclaves(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(4096, false)
	_, _ = em.CreateEnclave("x", 128)
	_, _ = em.CreateEnclave("y", 128)

	all := em.GetAllEnclaves()
	if len(all) != 2 {
		t.Fatalf("expected 2 enclaves, got %d", len(all))
	}
}

// --- EnclaveStatus String ---

func TestEnclaveStatusString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status EnclaveStatus
		want   string
	}{
		{EnclaveStatusInitializing, "initializing"},
		{EnclaveStatusReady, "ready"},
		{EnclaveStatusBusy, "busy"},
		{EnclaveStatusError, "error"},
		{EnclaveStatusDestroyed, "destroyed"},
		{EnclaveStatus(99), "unknown"},
	}
	for _, tc := range tests {
		if got := tc.status.String(); got != tc.want {
			t.Errorf("EnclaveStatus(%d).String() = %q, want %q", tc.status, got, tc.want)
		}
	}
}

// --- ExportKeyAsPEM ---

func TestExportKeyAsPEM(t *testing.T) {
	t.Parallel()
	em, _ := NewEnclaveManager(1024, false)

	pemData, err := ExportKeyAsPEM(em.keyPair)
	if err != nil {
		t.Fatalf("ExportKeyAsPEM() error = %v", err)
	}
	if !bytes.Contains(pemData, []byte("RSA PRIVATE KEY")) {
		t.Fatal("PEM does not contain expected header")
	}
}

func TestExportKeyAsPEMUnsupportedType(t *testing.T) {
	t.Parallel()
	_, err := ExportKeyAsPEM("not a key")
	if err == nil {
		t.Fatal("expected error for unsupported key type")
	}
}

func TestGetEnclaveManager(t *testing.T) {
	t.Parallel()
	bce, _ := NewBlindComputeEnclave(1024, false)
	em := bce.GetEnclaveManager()
	if em == nil {
		t.Fatal("GetEnclaveManager() returned nil")
	}
}

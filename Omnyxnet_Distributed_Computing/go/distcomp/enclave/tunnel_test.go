package enclave

import (
	"bytes"
	"crypto/rand"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- TunnelManager ---

func makeSessionKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("failed to generate session key: %v", err)
	}
	return key
}

func TestEstablishTunnel(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, err := tm.EstablishTunnel("peer-a", "peer-b", key)
	if err != nil {
		t.Fatalf("EstablishTunnel() error = %v", err)
	}
	if tunnel.Status != TunnelStatusEstablished {
		t.Fatalf("Status = %d, want Established", tunnel.Status)
	}
	if tunnel.SourcePeerID != "peer-a" {
		t.Fatalf("SourcePeerID = %q, want %q", tunnel.SourcePeerID, "peer-a")
	}
}

func TestEstablishTunnelReturnsExisting(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	t1, _ := tm.EstablishTunnel("a", "b", key)
	t2, _ := tm.EstablishTunnel("a", "b", key)

	if t1.ID != t2.ID {
		t.Fatal("expected same tunnel for same peers")
	}
}

func TestGetTunnel(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, _ := tm.EstablishTunnel("a", "b", key)

	got, err := tm.GetTunnel(tunnel.ID)
	if err != nil {
		t.Fatalf("GetTunnel() error = %v", err)
	}
	if got.ID != tunnel.ID {
		t.Fatal("wrong tunnel returned")
	}

	_, err = tm.GetTunnel("nonexistent-id")
	if err == nil {
		t.Fatal("expected error for missing tunnel")
	}
}

func TestCloseTunnel(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, _ := tm.EstablishTunnel("a", "b", key)

	if err := tm.CloseTunnel(tunnel.ID); err != nil {
		t.Fatalf("CloseTunnel() error = %v", err)
	}

	_, err := tm.GetTunnel(tunnel.ID)
	if err == nil {
		t.Fatal("tunnel should be gone after close")
	}

	// Close non-existent
	if err := tm.CloseTunnel("nope"); err == nil {
		t.Fatal("expected error for missing tunnel")
	}
}

// --- Tunnel Encrypt/Decrypt round-trip ---

func TestTunnelEncryptDecryptRoundTrip(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, _ := tm.EstablishTunnel("a", "b", key)

	original := []byte("tunnel data payload")
	ciphertext, err := tunnel.Encrypt(original)
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}

	// Ciphertext should differ from plaintext
	if bytes.Equal(ciphertext, original) {
		t.Fatal("ciphertext should differ from plaintext")
	}

	plaintext, err := tunnel.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}

	if !bytes.Equal(original, plaintext) {
		t.Fatal("round-trip mismatch")
	}
}

func TestTunnelEncryptLargeData(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, _ := tm.EstablishTunnel("a", "b", key)

	original := make([]byte, 1<<16) // 64KB
	_, _ = rand.Read(original)

	ciphertext, err := tunnel.Encrypt(original)
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}

	plaintext, err := tunnel.Decrypt(ciphertext)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}

	if !bytes.Equal(original, plaintext) {
		t.Fatal("large data round-trip mismatch")
	}
}

func TestTunnelEncryptOnClosedTunnel(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	tunnel, _ := tm.EstablishTunnel("a", "b", key)
	tunnel.mu.Lock()
	tunnel.Status = TunnelStatusClosed
	tunnel.mu.Unlock()

	_, err := tunnel.Encrypt([]byte("data"))
	if err == nil {
		t.Fatal("expected error for closed tunnel")
	}
}

func TestTunnelDecryptInvalidCiphertext(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)
	tunnel, _ := tm.EstablishTunnel("a", "b", key)

	_, err := tunnel.Decrypt([]byte("short"))
	if err == nil {
		t.Fatal("expected error for short ciphertext")
	}
}

// --- Tunnel Symmetry (A→B same ID as B→A) ---

func TestTunnelSymmetry(t *testing.T) {
	t.Parallel()
	id1 := generateTunnelID("alpha", "beta")
	id2 := generateTunnelID("beta", "alpha")

	if id1 != id2 {
		t.Fatalf("tunnel IDs should be symmetric: %q != %q", id1, id2)
	}
}

func TestTunnelSymmetryWithManager(t *testing.T) {
	t.Parallel()
	tm := NewTunnelManager()
	key := makeSessionKey(t)

	t1, _ := tm.EstablishTunnel("node-1", "node-2", key)
	t2, _ := tm.EstablishTunnel("node-2", "node-1", key)

	if t1.ID != t2.ID {
		t.Fatal("establishing tunnel in reverse should return same tunnel")
	}
}

// --- EnclaveCompromiseDetector ---

func TestNewEnclaveCompromiseDetector(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)
	if d == nil {
		t.Fatal("NewEnclaveCompromiseDetector() returned nil")
	}
}

func TestRecordAttestation(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)

	measurement := []byte("stable-measurement-value-12345678")
	trusted, reason := d.RecordAttestation("enc-1", measurement)
	if !trusted {
		t.Fatalf("first attestation should be trusted: %s", reason)
	}
}

func TestIsTrusted(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)

	// Unknown enclave is trusted (default policy)
	if !d.IsTrusted("unknown") {
		t.Fatal("unknown enclave should be trusted")
	}

	measurement := []byte("measurement-data-padding-3232323")
	d.RecordAttestation("enc-1", measurement)

	if !d.IsTrusted("enc-1") {
		t.Fatal("recently attested enclave should be trusted")
	}
}

func TestCompromiseDetectionMeasurementChanges(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)

	// ChangeCount increments on each different measurement after the first.
	// Alert triggers when ChangeCount > 3 (i.e., on the 5th distinct measurement).
	d.RecordAttestation("enc-1", []byte("measurement-1-padding-xxxx-xxxx")) // creates record, count=0
	d.RecordAttestation("enc-1", []byte("measurement-2-padding-xxxx-xxxx")) // count=1
	d.RecordAttestation("enc-1", []byte("measurement-3-padding-xxxx-xxxx")) // count=2
	d.RecordAttestation("enc-1", []byte("measurement-4-padding-xxxx-xxxx")) // count=3
	trusted, _ := d.RecordAttestation("enc-1", []byte("measurement-5-padding-xxxx-xxxx")) // count=4, >3

	if trusted {
		t.Fatal("expected untrusted after multiple measurement changes")
	}
}

func TestAlertCallbackNoDeadlock(t *testing.T) {
	// Critical regression test: verify that the alert callback doesn't cause
	// a deadlock when called from within RecordAttestation (which holds the lock)
	t.Parallel()

	d := NewEnclaveCompromiseDetector(0.5)

	var alertCount int32
	d.SetAlertCallback(func(enclaveID string, reason string) {
		atomic.AddInt32(&alertCount, 1)
		// This used to deadlock because triggerAlert tried to acquire the lock
		// that RecordAttestation already held
	})

	// Need >3 changes to trigger alert (ChangeCount > 3)
	d.RecordAttestation("enc-1", []byte("m1-padding-to-ensure-len-matches"))
	d.RecordAttestation("enc-1", []byte("m2-padding-to-ensure-len-matches"))
	d.RecordAttestation("enc-1", []byte("m3-padding-to-ensure-len-matches"))
	d.RecordAttestation("enc-1", []byte("m4-padding-to-ensure-len-matches"))

	done := make(chan struct{})
	go func() {
		// This 5th attestation triggers ChangeCount=4 > 3
		d.RecordAttestation("enc-1", []byte("m5-padding-to-ensure-len-matches"))
		close(done)
	}()

	select {
	case <-done:
		// Success - no deadlock
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock detected in alert callback")
	}

	if atomic.LoadInt32(&alertCount) == 0 {
		t.Fatal("alert callback was never called")
	}
}

func TestAlertCallbackSetAfterCreation(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)

	// Record without callback - should not panic
	d.RecordAttestation("enc-1", []byte("m1-data-padding-32-byte-length!!"))

	var called int32
	d.SetAlertCallback(func(enclaveID string, reason string) {
		atomic.AddInt32(&called, 1)
	})

	// Now trigger changes that cause alert
	d.RecordAttestation("enc-1", []byte("m2-data-padding-32-byte-length!!"))
	d.RecordAttestation("enc-1", []byte("m3-data-padding-32-byte-length!!"))
	d.RecordAttestation("enc-1", []byte("m4-data-padding-32-byte-length!!"))
	d.RecordAttestation("enc-1", []byte("m5-data-padding-32-byte-length!!"))

	if atomic.LoadInt32(&called) == 0 {
		t.Fatal("alert callback was not called after being set")
	}
}

func TestConcurrentAttestationRecording(t *testing.T) {
	t.Parallel()
	d := NewEnclaveCompromiseDetector(0.5)

	var wg sync.WaitGroup
	const n = 50

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			measurement := make([]byte, 32)
			_, _ = rand.Read(measurement)
			enclaveID := "enc-concurrent"
			d.RecordAttestation(enclaveID, measurement)
		}(i)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// Success
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent attestation recording timed out (possible deadlock)")
	}
}

// --- compareBytes ---

func TestCompareBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b []byte
		want bool
	}{
		{"equal", []byte{1, 2, 3}, []byte{1, 2, 3}, true},
		{"different", []byte{1, 2, 3}, []byte{1, 2, 4}, false},
		{"different lengths", []byte{1, 2}, []byte{1, 2, 3}, false},
		{"both nil", nil, nil, true},
		{"both empty", []byte{}, []byte{}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := compareBytes(tc.a, tc.b); got != tc.want {
				t.Errorf("compareBytes() = %v, want %v", got, tc.want)
			}
		})
	}
}

package enclave

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// EncryptedTunnel represents an encrypted tunnel between two enclaves
type EncryptedTunnel struct {
	ID           string
	SourcePeerID string
	TargetPeerID string
	SessionKey   []byte
	Established  time.Time
	LastActivity time.Time
	Status       TunnelStatus
	mu           sync.RWMutex
}

// TunnelStatus represents the status of an encrypted tunnel
type TunnelStatus int

const (
	TunnelStatusPending TunnelStatus = iota
	TunnelStatusEstablished
	TunnelStatusFailed
	TunnelStatusClosed
)

// TunnelManager manages encrypted tunnels between enclaves
type TunnelManager struct {
	mu      sync.RWMutex
	tunnels map[string]*EncryptedTunnel
}

// NewTunnelManager creates a new tunnel manager
func NewTunnelManager() *TunnelManager {
	return &TunnelManager{
		tunnels: make(map[string]*EncryptedTunnel),
	}
}

// EstablishTunnel establishes an encrypted tunnel between two enclaves
func (tm *TunnelManager) EstablishTunnel(sourcePeerID, targetPeerID string, sessionKey []byte) (*EncryptedTunnel, error) {
	tunnelID := generateTunnelID(sourcePeerID, targetPeerID)

	tm.mu.Lock()
	defer tm.mu.Unlock()

	if existing, exists := tm.tunnels[tunnelID]; exists {
		if existing.Status == TunnelStatusEstablished {
			return existing, nil
		}
	}

	tunnel := &EncryptedTunnel{
		ID:           tunnelID,
		SourcePeerID: sourcePeerID,
		TargetPeerID: targetPeerID,
		SessionKey:   sessionKey,
		Established:  time.Now(),
		LastActivity: time.Now(),
		Status:       TunnelStatusEstablished,
	}

	tm.tunnels[tunnelID] = tunnel

	return tunnel, nil
}

// GetTunnel retrieves a tunnel by ID
func (tm *TunnelManager) GetTunnel(tunnelID string) (*EncryptedTunnel, error) {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	tunnel, exists := tm.tunnels[tunnelID]
	if !exists {
		return nil, fmt.Errorf("tunnel not found: %s", tunnelID)
	}

	return tunnel, nil
}

// Encrypt encrypts data using the tunnel's session key
func (t *EncryptedTunnel) Encrypt(plaintext []byte) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status != TunnelStatusEstablished {
		return nil, errors.New("tunnel not established")
	}

	// Create AES-GCM cipher
	block, err := aes.NewCipher(t.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	// Generate nonce
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	// Encrypt
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)

	// Update last activity
	t.LastActivity = time.Now()

	return ciphertext, nil
}

// Decrypt decrypts data using the tunnel's session key
func (t *EncryptedTunnel) Decrypt(ciphertext []byte) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.Status != TunnelStatusEstablished {
		return nil, errors.New("tunnel not established")
	}

	// Create AES-GCM cipher
	block, err := aes.NewCipher(t.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}

	// Decrypt
	plaintext, err := gcm.Open(nil, ciphertext[:nonceSize], ciphertext[nonceSize:], nil)
	if err != nil {
		return nil, fmt.Errorf("decryption failed: %w", err)
	}

	// Update last activity
	t.LastActivity = time.Now()

	return plaintext, nil
}

// Close closes a tunnel
func (tm *TunnelManager) CloseTunnel(tunnelID string) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()

	tunnel, exists := tm.tunnels[tunnelID]
	if !exists {
		return fmt.Errorf("tunnel not found: %s", tunnelID)
	}

	tunnel.Status = TunnelStatusClosed
	delete(tm.tunnels, tunnelID)

	return nil
}

// EnclaveCompromiseDetector detects compromised enclaves
type EnclaveCompromiseDetector struct {
	mu                 sync.RWMutex
	measurements       map[string]*EnclaveMeasurement
	attestationHistory map[string][]AttestationRecord
	maxHistorySize     int
	thresholdScore     float64
	alertCallback      func(enclaveID string, reason string)
}

// EnclaveMeasurement represents an enclave measurement
type EnclaveMeasurement struct {
	ID          string
	Value       []byte
	FirstSeen   time.Time
	LastSeen    time.Time
	ChangeCount int
}

// AttestationRecord represents a past attestation
type AttestationRecord struct {
	Timestamp   time.Time
	Measurement []byte
	Valid       bool
}

// NewEnclaveCompromiseDetector creates a new detector
func NewEnclaveCompromiseDetector(thresholdScore float64) *EnclaveCompromiseDetector {
	return &EnclaveCompromiseDetector{
		measurements:       make(map[string]*EnclaveMeasurement),
		attestationHistory: make(map[string][]AttestationRecord),
		maxHistorySize:     100,
		thresholdScore:     thresholdScore,
	}
}

// RecordAttestation records an attestation for analysis
func (d *EnclaveCompromiseDetector) RecordAttestation(enclaveID string, measurement []byte) (bool, string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Get or create measurement record
	record, exists := d.measurements[enclaveID]
	if !exists {
		record = &EnclaveMeasurement{
			ID:        enclaveID,
			Value:     measurement,
			FirstSeen: time.Now(),
			LastSeen:  time.Now(),
		}
		d.measurements[enclaveID] = record
	} else {
		// Check if measurement changed
		if !compareBytes(record.Value, measurement) {
			record.ChangeCount++
			record.Value = measurement
			record.LastSeen = time.Now()

			// Alert if measurement changed unexpectedly
			if record.ChangeCount > 3 {
				d.triggerAlert(enclaveID, "measurement_changed_multiple_times")
				return false, "enclave measurement changed unexpectedly"
			}
		}
	}

	// Add to history
	attestationRecord := AttestationRecord{
		Timestamp:   time.Now(),
		Measurement: measurement,
		Valid:       true,
	}

	history := d.attestationHistory[enclaveID]
	history = append(history, attestationRecord)

	// Keep history bounded
	if len(history) > d.maxHistorySize {
		history = history[len(history)-d.maxHistorySize:]
	}

	d.attestationHistory[enclaveID] = history

	// Check for anomalies
	return d.analyzeHistory(enclaveID)
}

// analyzeHistory analyzes attestation history for compromise indicators
func (d *EnclaveCompromiseDetector) analyzeHistory(enclaveID string) (bool, string) {
	history := d.attestationHistory[enclaveID]
	if len(history) < 5 {
		return true, ""
	}

	// Check for timing anomalies
	var totalGap time.Duration
	for i := 1; i < len(history); i++ {
		gap := history[i].Timestamp.Sub(history[i-1].Timestamp)
		totalGap += gap
	}
	avgGap := totalGap / time.Duration(len(history)-1)

	// Alert if gaps are too short (potential replay attack)
	if avgGap < time.Second {
		d.triggerAlert(enclaveID, "rapid_attestation_gaps")
		return false, "potential replay attack detected"
	}

	// Check for measurement instability
	measurementChanges := 0
	for i := 1; i < len(history); i++ {
		if !compareBytes(history[i].Measurement, history[i-1].Measurement) {
			measurementChanges++
		}
	}

	changeRatio := float64(measurementChanges) / float64(len(history))

	// Alert if too many changes
	if changeRatio > d.thresholdScore {
		d.triggerAlert(enclaveID, "measurement_instability")
		return false, "enclave measurement unstable"
	}

	return true, ""
}

// PeriodicReattestation performs periodic re-attestation
func (d *EnclaveCompromiseDetector) PeriodicReattestation(ctx context.Context, interval time.Duration, getAttestation func(enclaveID string) ([]byte, error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.mu.RLock()
			enclaveIDs := make([]string, 0, len(d.measurements))
			for id := range d.measurements {
				enclaveIDs = append(enclaveIDs, id)
			}
			d.mu.RUnlock()

			for _, enclaveID := range enclaveIDs {
				measurement, err := getAttestation(enclaveID)
				if err != nil {
					d.triggerAlert(enclaveID, "attestation_failed")
					continue
				}

				valid, reason := d.RecordAttestation(enclaveID, measurement)
				if !valid {
					d.triggerAlert(enclaveID, reason)
				}
			}
		}
	}
}

// IsTrusted checks if an enclave is trusted
func (d *EnclaveCompromiseDetector) IsTrusted(enclaveID string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()

	record, exists := d.measurements[enclaveID]
	if !exists {
		// Not seen before - can't verify but don't block
		return true
	}

	// Check if there are recent alerts
	history := d.attestationHistory[enclaveID]
	if len(history) > 0 {
		lastRecord := history[len(history)-1]
		if time.Since(lastRecord.Timestamp) > time.Hour {
			// Haven't attested in over an hour - require re-attestation
			return false
		}
	}

	return record.ChangeCount < 3
}

// SetAlertCallback sets the callback for compromise alerts
func (d *EnclaveCompromiseDetector) SetAlertCallback(callback func(enclaveID string, reason string)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.alertCallback = callback
}

func (d *EnclaveCompromiseDetector) triggerAlert(enclaveID, reason string) {
	// Read the callback without holding a lock, since this may be called
	// while the caller already holds d.mu.
	// The alertCallback field is only written under d.mu.Lock() in
	// SetAlertCallback, so we read it atomically here via the same field.
	// To avoid deadlock when called from RecordAttestation (which holds
	// the write lock), we must NOT acquire any lock here.
	callback := d.alertCallback

	if callback != nil {
		callback(enclaveID, reason)
	}
}

func generateTunnelID(source, target string) string {
	// Sort peer IDs to ensure the tunnel ID is the same regardless of direction
	if source > target {
		source, target = target, source
	}
	hash := sha256.Sum256([]byte(source + ":" + target))
	return hex.EncodeToString(hash[:])
}

func compareBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

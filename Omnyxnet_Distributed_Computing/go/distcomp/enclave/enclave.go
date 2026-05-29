package enclave

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"sync"
	"time"
)

// EnclaveStatus represents the status of an enclave
type EnclaveStatus int

const (
	EnclaveStatusInitializing EnclaveStatus = iota
	EnclaveStatusReady
	EnclaveStatusBusy
	EnclaveStatusError
	EnclaveStatusDestroyed
)

// String returns string representation of enclave status
func (s EnclaveStatus) String() string {
	switch s {
	case EnclaveStatusInitializing:
		return "initializing"
	case EnclaveStatusReady:
		return "ready"
	case EnclaveStatusBusy:
		return "busy"
	case EnclaveStatusError:
		return "error"
	case EnclaveStatusDestroyed:
		return "destroyed"
	default:
		return "unknown"
	}
}

// EnclaveInfo contains information about an enclave
type EnclaveInfo struct {
	ID                string
	Measurement       []byte // MRENCLAVE or equivalent
	PublicKey         *rsa.PublicKey
	MaxMemoryMB       uint32
	AvailableMemoryMB uint32
	CPUCount          uint8
	Status            EnclaveStatus
	CreatedAt         time.Time
}

// EnclaveManager manages TEE enclaves
type EnclaveManager struct {
	mu          sync.RWMutex
	enclaves    map[string]*EnclaveInfo
	keyPair     *rsa.PrivateKey
	measurement []byte
	maxMemory   uint32

	// Configuration
	requireAttestation bool
	knownMeasurements  map[string]bool
}

// NewEnclaveManager creates a new enclave manager
func NewEnclaveManager(maxMemoryMB uint32, requireAttestation bool) (*EnclaveManager, error) {
	// Generate RSA key pair for the enclave
	keyPair, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("failed to generate key pair: %w", err)
	}

	// Generate a mock measurement (in production, this comes from hardware)
	measurement := sha256.Sum256([]byte("enclave_measurement"))

	em := &EnclaveManager{
		enclaves:           make(map[string]*EnclaveInfo),
		keyPair:            keyPair,
		measurement:        measurement[:],
		maxMemory:          maxMemoryMB,
		requireAttestation: requireAttestation,
		knownMeasurements:  make(map[string]bool),
	}

	return em, nil
}

// CreateEnclave creates a new enclave instance
func (em *EnclaveManager) CreateEnclave(id string, maxMemoryMB uint32) (*EnclaveInfo, error) {
	em.mu.Lock()
	defer em.mu.Unlock()

	if _, exists := em.enclaves[id]; exists {
		return nil, fmt.Errorf("enclave %s already exists", id)
	}

	// Check memory capacity
	usedMemory := em.getUsedMemory()
	availableMemory := em.maxMemory - usedMemory
	if maxMemoryMB > availableMemory {
		return nil, fmt.Errorf("insufficient memory: requested %dMB, available %dMB", maxMemoryMB, availableMemory)
	}

	enclave := &EnclaveInfo{
		ID:                id,
		Measurement:       em.measurement,
		PublicKey:         &em.keyPair.PublicKey,
		MaxMemoryMB:       maxMemoryMB,
		AvailableMemoryMB: maxMemoryMB,
		CPUCount:          4, // Default
		Status:            EnclaveStatusReady,
		CreatedAt:         time.Now(),
	}

	em.enclaves[id] = enclave

	return enclave, nil
}

// GetEnclave retrieves an enclave by ID
func (em *EnclaveManager) GetEnclave(id string) (*EnclaveInfo, error) {
	em.mu.RLock()
	defer em.mu.RUnlock()

	enclave, exists := em.enclaves[id]
	if !exists {
		return nil, fmt.Errorf("enclave %s not found", id)
	}

	return enclave, nil
}

// DestroyEnclave destroys an enclave and reclaims resources
func (em *EnclaveManager) DestroyEnclave(id string) error {
	em.mu.Lock()
	defer em.mu.Unlock()

	enclave, exists := em.enclaves[id]
	if !exists {
		return fmt.Errorf("enclave %s not found", id)
	}

	if enclave.Status == EnclaveStatusBusy {
		return errors.New("cannot destroy busy enclave")
	}

	enclave.Status = EnclaveStatusDestroyed
	delete(em.enclaves, id)

	return nil
}

// EncryptData encrypts data using the enclave's public key (simulating enclave encryption)
func (em *EnclaveManager) EncryptData(data []byte) ([]byte, error) {
	em.mu.RLock()
	defer em.mu.RUnlock()

	// Use RSA-OAEP for encryption
	label := []byte("omnyxnet_enclave")
	hash := sha256.New()

	ciphertext, err := rsa.EncryptOAEP(hash, rand.Reader, &em.keyPair.PublicKey, data, label)
	if err != nil {
		return nil, fmt.Errorf("encryption failed: %w", err)
	}

	return ciphertext, nil
}

// DecryptData decrypts data using the enclave's private key
func (em *EnclaveManager) DecryptData(ciphertext []byte) ([]byte, error) {
	em.mu.Lock()
	defer em.mu.Unlock()

	// Use RSA-OAEP for decryption
	label := []byte("omnyxnet_enclave")
	hash := sha256.New()

	plaintext, err := rsa.DecryptOAEP(hash, rand.Reader, em.keyPair, ciphertext, label)
	if err != nil {
		return nil, fmt.Errorf("decryption failed: %w", err)
	}

	return plaintext, nil
}

// GetPublicKey returns the enclave's public key
func (em *EnclaveManager) GetPublicKey() *rsa.PublicKey {
	em.mu.RLock()
	defer em.mu.RUnlock()
	return &em.keyPair.PublicKey
}

// GetPublicKeyBytes returns the public key as bytes
func (em *EnclaveManager) GetPublicKeyBytes() ([]byte, error) {
	em.mu.RLock()
	defer em.mu.RUnlock()
	return x509.MarshalPKCS1PublicKey(&em.keyPair.PublicKey), nil
}

// GetMeasurement returns the enclave measurement
func (em *EnclaveManager) GetMeasurement() []byte {
	em.mu.RLock()
	defer em.mu.RUnlock()
	return em.measurement
}

// GetAllEnclaves returns all active enclaves
func (em *EnclaveManager) GetAllEnclaves() []*EnclaveInfo {
	em.mu.RLock()
	defer em.mu.RUnlock()

	enclaves := make([]*EnclaveInfo, 0, len(em.enclaves))
	for _, e := range em.enclaves {
		enclaves = append(enclaves, e)
	}
	return enclaves
}

// AddKnownMeasurement adds a known-good measurement for attestation verification
func (em *EnclaveManager) AddKnownMeasurement(measurement string) {
	em.mu.Lock()
	defer em.mu.Unlock()
	em.knownMeasurements[measurement] = true
}

// VerifyMeasurement verifies if a measurement is trusted
func (em *EnclaveManager) VerifyMeasurement(measurement []byte) bool {
	em.mu.RLock()
	defer em.mu.RUnlock()

	measurementHex := fmt.Sprintf("%x", measurement)
	return em.knownMeasurements[measurementHex]
}

func (em *EnclaveManager) getUsedMemory() uint32 {
	var total uint32
	for _, e := range em.enclaves {
		if e.Status != EnclaveStatusDestroyed {
			total += e.MaxMemoryMB
		}
	}
	return total
}

// GenerateAttestationQuote generates a mock attestation quote (in production, this comes from hardware)
func (em *EnclaveManager) GenerateAttestationQuote(nonce []byte) ([]byte, error) {
	em.mu.RLock()
	pubKeyBytes := x509.MarshalPKCS1PublicKey(&em.keyPair.PublicKey)
	measurement := make([]byte, len(em.measurement))
	copy(measurement, em.measurement)
	em.mu.RUnlock()

	// Create a mock quote with measurement, public key, and nonce
	// Use 2-byte length encoding to support keys > 255 bytes
	quote := make([]byte, 0, len(measurement)+len(pubKeyBytes)+len(nonce)+8)
	quote = append(quote, []byte("QUOTE")...)
	quote = append(quote, byte(len(measurement)>>8), byte(len(measurement)&0xFF))
	quote = append(quote, measurement...)
	quote = append(quote, byte(len(pubKeyBytes)>>8), byte(len(pubKeyBytes)&0xFF))
	quote = append(quote, pubKeyBytes...)
	quote = append(quote, nonce...)

	return quote, nil
}

// AttestationResult contains the result of attestation verification
type AttestationResult struct {
	Valid              bool
	EnclavePubkey      *rsa.PublicKey
	EnclaveMeasurement []byte
	Error              error
}

// VerifyAttestation verifies an attestation quote
func (em *EnclaveManager) VerifyAttestation(quote, nonce []byte, knownMeasurements []string) AttestationResult {
	// Parse the quote
	if len(quote) < 5 {
		return AttestationResult{Valid: false, Error: errors.New("invalid quote format")}
	}

	if string(quote[:5]) != "QUOTE" {
		return AttestationResult{Valid: false, Error: errors.New("invalid quote header")}
	}

	idx := 5
	if idx+2 > len(quote) {
		return AttestationResult{Valid: false, Error: errors.New("truncated quote")}
	}

	measurementLen := int(quote[idx])<<8 | int(quote[idx+1])
	idx += 2
	if idx+measurementLen > len(quote) {
		return AttestationResult{Valid: false, Error: errors.New("truncated quote")}
	}
	measurement := quote[idx : idx+measurementLen]
	idx += measurementLen

	if idx+2 > len(quote) {
		return AttestationResult{Valid: false, Error: errors.New("truncated quote")}
	}
	pubKeyLen := int(quote[idx])<<8 | int(quote[idx+1])
	idx += 2
	if idx+pubKeyLen > len(quote) {
		return AttestationResult{Valid: false, Error: errors.New("truncated quote")}
	}
	pubKeyBytes := quote[idx : idx+pubKeyLen]
	idx += pubKeyLen

	quoteNonce := quote[idx:]

	// Verify nonce
	if len(nonce) != len(quoteNonce) {
		return AttestationResult{Valid: false, Error: errors.New("nonce mismatch")}
	}
	for i := range nonce {
		if nonce[i] != quoteNonce[i] {
			return AttestationResult{Valid: false, Error: errors.New("nonce mismatch")}
		}
	}

	// Verify measurement against known values
	measurementHex := fmt.Sprintf("%x", measurement)
	knownFound := false
	for _, km := range knownMeasurements {
		if km == measurementHex {
			knownFound = true
			break
		}
	}

	// Parse public key
	pubKey, err := x509.ParsePKCS1PublicKey(pubKeyBytes)
	if err != nil {
		return AttestationResult{Valid: false, Error: fmt.Errorf("failed to parse public key: %w", err)}
	}

	return AttestationResult{
		Valid:              knownFound,
		EnclavePubkey:      pubKey,
		EnclaveMeasurement: measurement,
	}
}

// BlindComputeEnclave provides blind compute functionality (data decrypted only inside enclave)
type BlindComputeEnclave struct {
	enclave *EnclaveManager
}

// NewBlindComputeEnclave creates a new blind compute enclave
func NewBlindComputeEnclave(maxMemoryMB uint32, requireAttestation bool) (*BlindComputeEnclave, error) {
	em, err := NewEnclaveManager(maxMemoryMB, requireAttestation)
	if err != nil {
		return nil, err
	}
	return &BlindComputeEnclave{enclave: em}, nil
}

// EncryptForEnclave encrypts data so only the enclave can decrypt it
func (bce *BlindComputeEnclave) EncryptForEnclave(data []byte) (encryptedData, encryptedKey []byte, err error) {
	// Generate a random session key
	sessionKey := make([]byte, 32)
	if _, err := rand.Read(sessionKey); err != nil {
		return nil, nil, fmt.Errorf("failed to generate session key: %w", err)
	}

	// In production, use AES-GCM for data encryption
	// For now, XOR with session key as simulation
	encryptedData = make([]byte, len(data))
	for i := range data {
		encryptedData[i] = data[i] ^ sessionKey[i%len(sessionKey)]
	}

	// Encrypt the session key with the enclave's public key
	encryptedKey, err = bce.enclave.EncryptData(sessionKey)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to encrypt session key: %w", err)
	}

	return encryptedData, encryptedKey, nil
}

// DecryptInEnclave decrypts data inside the enclave (simulated)
func (bce *BlindComputeEnclave) DecryptInEnclave(encryptedData, encryptedKey []byte) ([]byte, error) {
	// Decrypt the session key
	sessionKey, err := bce.enclave.DecryptData(encryptedKey)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt session key: %w", err)
	}

	// Decrypt data with session key using XOR (matching EncryptForEnclave)
	plaintext := make([]byte, len(encryptedData))
	for i := range encryptedData {
		plaintext[i] = encryptedData[i] ^ sessionKey[i%len(sessionKey)]
	}

	return plaintext, nil
}

// EncryptResult encrypts result with the issuer's public key
func (bce *BlindComputeEnclave) EncryptResult(result []byte, issuerPubkey []byte) ([]byte, error) {
	pubKey, err := x509.ParsePKCS1PublicKey(issuerPubkey)
	if err != nil {
		return nil, fmt.Errorf("failed to parse issuer public key: %w", err)
	}

	// Generate session key for result encryption
	sessionKey := make([]byte, 32)
	if _, err := rand.Read(sessionKey); err != nil {
		return nil, fmt.Errorf("failed to generate session key: %w", err)
	}

	// In production, use AES-GCM for result encryption
	// For now, just XOR with session key as simulation
	encryptedResult := make([]byte, len(result))
	for i := range result {
		encryptedResult[i] = result[i] ^ sessionKey[i%len(sessionKey)]
	}

	// Encrypt session key with issuer's public key
	encryptedKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pubKey, sessionKey, []byte("omnyxnet_result"))
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt result key: %w", err)
	}

	// Combine encrypted result and encrypted key
	output := make([]byte, len(encryptedResult)+2+len(encryptedKey))
	copy(output, encryptedResult)
	output[len(encryptedResult)] = byte(len(encryptedKey) >> 8)
	output[len(encryptedResult)+1] = byte(len(encryptedKey) & 0xFF)
	copy(output[len(encryptedResult)+2:], encryptedKey)

	return output, nil
}

// GetEnclaveManager returns the underlying enclave manager
func (bce *BlindComputeEnclave) GetEnclaveManager() *EnclaveManager {
	return bce.enclave
}

// ExportKeyAsPEM exports a key as PEM format
func ExportKeyAsPEM(key crypto.PrivateKey) ([]byte, error) {
	var keyType string
	var keyBytes []byte

	switch k := key.(type) {
	case *rsa.PrivateKey:
		keyType = "RSA PRIVATE KEY"
		keyBytes = x509.MarshalPKCS1PrivateKey(k)
	default:
		return nil, errors.New("unsupported key type")
	}

	block := &pem.Block{
		Type:  keyType,
		Bytes: keyBytes,
	}

	return pem.EncodeToMemory(block), nil
}

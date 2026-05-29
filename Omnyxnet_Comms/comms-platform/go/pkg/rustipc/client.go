// Package rustipc provides a Go client for the Rust backend IPC server.
//
// The Rust IPC server listens on a Unix domain socket and uses a simple
// length-prefixed framing protocol (matching ipc/mod.rs in the Rust backend):
//
//   Request:  [4-byte msg_type LE] [4-byte payload_len LE] [payload bytes]
//   Response: [4-byte resp_len  LE] [1-byte status: 0=ok, 1=err] [payload]
//
// This package closes the Section 3.2 gap identified in COMPLIANCE_REPORT.md:
// "The Go layer does not yet call the Rust backend IPC socket directly."
//
// Requirement 23.3: Go uses Rust for file I/O, Ghost Protocol, encryption.
// Requirement 17.17: Cap'n Proto IPC (this is the compatible framing layer).
package rustipc

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// MsgType mirrors the Rust MsgType enum in ipc/mod.rs.
type MsgType uint32

const (
	MsgAllocateGhostBuffer      MsgType = 1
	MsgFreeGhostBuffer          MsgType = 2
	MsgPurgeAllBuffers          MsgType = 3
	MsgWriteGhostBuffer         MsgType = 4
	MsgReadGhostBuffer          MsgType = 5
	MsgEncryptData              MsgType = 6
	MsgDecryptData              MsgType = 7
	MsgGenerateKey              MsgType = 8
	MsgCollectEntropy           MsgType = 9
	MsgStoreRelic               MsgType = 10
	MsgLoadRelic                MsgType = 11
	MsgDeleteRelic              MsgType = 12
	MsgListRelics               MsgType = 13
	MsgLoadAIModel              MsgType = 14
	MsgSecureDeleteFile         MsgType = 15
	MsgGetLastActivity          MsgType = 16
	MsgUpdateLastActivity       MsgType = 17
	MsgInitiateDeliquescence    MsgType = 18
	MsgExecuteDeliquescence     MsgType = 19
	MsgSetDeliquescenceThreshold MsgType = 20
	MsgInitiateBurn             MsgType = 21
	MsgConfirmBurn              MsgType = 22
	MsgExecuteBurn              MsgType = 23
)

// EncryptionModeByte maps encryption mode names to their Rust byte values.
var EncryptionModeByte = map[string]byte{
	"fortress":  0,
	"warrior":   1,
	"berserker": 2,
}

// maxResponseBytes is the maximum IPC response payload size we will accept.
// 16 MiB is generous enough for any Relic list or Ghost buffer read while
// preventing a misbehaving server from exhausting process memory.
const maxResponseBytes = 16 * 1024 * 1024
//
// One shared Client is used process-wide; concurrent callers are serialised
// with a mutex so that request-response framing stays intact.
type Client struct {
	socketPath string
	dialTimeout time.Duration
	callTimeout time.Duration
	mu         sync.Mutex
	conn       net.Conn
}

// NewClient creates a new Client that will connect to the given Unix socket path.
func NewClient(socketPath string) *Client {
	return &Client{
		socketPath:  socketPath,
		dialTimeout: 5 * time.Second,
		callTimeout: 10 * time.Second,
	}
}

// Connect opens the Unix socket connection to the Rust backend.
// It is idempotent — if already connected it is a no-op.
func (c *Client) Connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		return nil
	}
	conn, err := net.DialTimeout("unix", c.socketPath, c.dialTimeout)
	if err != nil {
		return fmt.Errorf("rustipc: connect to %s: %w", c.socketPath, err)
	}
	c.conn = conn
	return nil
}

// Close shuts down the connection to the Rust backend.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}

// call sends a request frame and reads the response.  Must be called with
// c.mu held.
func (c *Client) call(msgType MsgType, payload []byte) ([]byte, error) {
	if c.conn == nil {
		return nil, fmt.Errorf("rustipc: not connected")
	}
	_ = c.conn.SetDeadline(time.Now().Add(c.callTimeout))

	// ── Write request ─────────────────────────────────────────────────────────
	header := make([]byte, 8)
	binary.LittleEndian.PutUint32(header[0:4], uint32(msgType))
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
	if _, err := c.conn.Write(header); err != nil {
		c.conn = nil
		return nil, fmt.Errorf("rustipc: write header: %w", err)
	}
	if len(payload) > 0 {
		if _, err := c.conn.Write(payload); err != nil {
			c.conn = nil
			return nil, fmt.Errorf("rustipc: write payload: %w", err)
		}
	}

	// ── Read response ─────────────────────────────────────────────────────────
	respLenBuf := make([]byte, 4)
	if _, err := io.ReadFull(c.conn, respLenBuf); err != nil {
		c.conn = nil
		return nil, fmt.Errorf("rustipc: read response length: %w", err)
	}
	respLen := binary.LittleEndian.Uint32(respLenBuf)
	if respLen > maxResponseBytes {
		c.conn = nil
		return nil, fmt.Errorf("rustipc: response too large: %d bytes", respLen)
	}

	respBuf := make([]byte, respLen)
	if respLen > 0 {
		if _, err := io.ReadFull(c.conn, respBuf); err != nil {
			c.conn = nil
			return nil, fmt.Errorf("rustipc: read response body: %w", err)
		}
	}

	if len(respBuf) < 1 {
		return nil, fmt.Errorf("rustipc: empty response")
	}
	status := respBuf[0]
	body := respBuf[1:]
	if status != 0 {
		return nil, fmt.Errorf("rustipc: backend error: %s", string(body))
	}
	return body, nil
}

// send is the public entry point: acquires the lock, reconnects if needed,
// then calls the Rust backend.
func (c *Client) send(msgType MsgType, payload []byte) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		conn, err := net.DialTimeout("unix", c.socketPath, c.dialTimeout)
		if err != nil {
			return nil, fmt.Errorf("rustipc: reconnect: %w", err)
		}
		c.conn = conn
	}
	resp, err := c.call(msgType, payload)
	if err != nil {
		// On error, close the connection so the next call attempts a fresh dial.
		if c.conn != nil {
			_ = c.conn.Close()
			c.conn = nil
		}
	}
	return resp, err
}

// ── Ghost Protocol API ────────────────────────────────────────────────────────

// AllocateGhostBuffer allocates a new mlock'd Ghost buffer of `size` bytes.
// Returns the buffer ID on success.
func (c *Client) AllocateGhostBuffer(size uint64) (uint64, error) {
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint64(payload, size)
	resp, err := c.send(MsgAllocateGhostBuffer, payload)
	if err != nil {
		return 0, err
	}
	if len(resp) < 8 {
		return 0, fmt.Errorf("rustipc: AllocateGhostBuffer: short response")
	}
	return binary.LittleEndian.Uint64(resp), nil
}

// FreeGhostBuffer frees (3-pass wipe + munlock) the buffer with `id`.
func (c *Client) FreeGhostBuffer(id uint64) error {
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint64(payload, id)
	_, err := c.send(MsgFreeGhostBuffer, payload)
	return err
}

// PurgeAllBuffers wipes and frees all Ghost Protocol buffers.
func (c *Client) PurgeAllBuffers() error {
	_, err := c.send(MsgPurgeAllBuffers, nil)
	return err
}

// WriteGhostBuffer writes `data` into the Ghost buffer with `id`.
func (c *Client) WriteGhostBuffer(id uint64, data []byte) error {
	payload := make([]byte, 8+len(data))
	binary.LittleEndian.PutUint64(payload[:8], id)
	copy(payload[8:], data)
	_, err := c.send(MsgWriteGhostBuffer, payload)
	return err
}

// ReadGhostBuffer reads the contents of the Ghost buffer with `id`.
func (c *Client) ReadGhostBuffer(id uint64) ([]byte, error) {
	payload := make([]byte, 8)
	binary.LittleEndian.PutUint64(payload, id)
	return c.send(MsgReadGhostBuffer, payload)
}

// ── Encryption API ────────────────────────────────────────────────────────────

// EncryptData encrypts `plaintext` using the specified encryption mode.
// mode: "fortress" | "warrior" | "berserker"
func (c *Client) EncryptData(mode string, plaintext []byte) ([]byte, error) {
	modeByte, ok := EncryptionModeByte[mode]
	if !ok {
		return nil, fmt.Errorf("rustipc: unknown encryption mode: %q", mode)
	}
	payload := append([]byte{modeByte}, plaintext...)
	return c.send(MsgEncryptData, payload)
}

// DecryptData decrypts `ciphertext` using the specified encryption mode.
func (c *Client) DecryptData(mode string, ciphertext []byte) ([]byte, error) {
	modeByte, ok := EncryptionModeByte[mode]
	if !ok {
		return nil, fmt.Errorf("rustipc: unknown encryption mode: %q", mode)
	}
	payload := append([]byte{modeByte}, ciphertext...)
	return c.send(MsgDecryptData, payload)
}

// GenerateKey asks the Rust backend to generate 32 bytes of mixed-entropy key
// material (microphone + camera + accelerometer + OS CSPRNG).
func (c *Client) GenerateKey() ([]byte, error) {
	return c.send(MsgGenerateKey, nil)
}

// ── Relic API ─────────────────────────────────────────────────────────────────

// RelicPayload is the canonical JSON serialisation format shared between Go,
// Rust, and Python.  This closes the "Relic serialisation format" gap.
type RelicPayload struct {
	ID           string    `json:"id"`
	DimensionID  string    `json:"dimension_id"`
	Participants []string  `json:"participants"`
	EmotionSummary []float64 `json:"emotion_summary"`
	ThemeHash    string    `json:"theme_hash"`
	Signature    string    `json:"signature"`
	CreatedAt    int64     `json:"created_at_unix"`
}

// StoreRelic persists a Relic via the Rust file operations layer.
func (c *Client) StoreRelic(relic *RelicPayload) error {
	payload, err := json.Marshal(relic)
	if err != nil {
		return fmt.Errorf("rustipc: marshal relic: %w", err)
	}
	_, err = c.send(MsgStoreRelic, payload)
	return err
}

// LoadRelic loads a Relic by ID.
func (c *Client) LoadRelic(id string) (*RelicPayload, error) {
	resp, err := c.send(MsgLoadRelic, []byte(id))
	if err != nil {
		return nil, err
	}
	var relic RelicPayload
	if err := json.Unmarshal(resp, &relic); err != nil {
		return nil, fmt.Errorf("rustipc: unmarshal relic: %w", err)
	}
	return &relic, nil
}

// DeleteRelic securely deletes a Relic (3-pass overwrite) by ID.
func (c *Client) DeleteRelic(id string) error {
	_, err := c.send(MsgDeleteRelic, []byte(id))
	return err
}

// ListRelics returns all stored Relic IDs.
func (c *Client) ListRelics() ([]string, error) {
	resp, err := c.send(MsgListRelics, nil)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(resp, &ids); err != nil {
		return nil, fmt.Errorf("rustipc: unmarshal relic list: %w", err)
	}
	return ids, nil
}

// ── Identity / Deliquescence API ──────────────────────────────────────────────

// GetLastActivity returns the last-activity Unix timestamp for the identity.
func (c *Client) GetLastActivity(identityID string) (int64, error) {
	resp, err := c.send(MsgGetLastActivity, []byte(identityID))
	if err != nil {
		return 0, err
	}
	if len(resp) < 8 {
		return 0, fmt.Errorf("rustipc: GetLastActivity: short response")
	}
	return int64(binary.LittleEndian.Uint64(resp)), nil
}

// UpdateLastActivity updates the last-activity timestamp to now.
func (c *Client) UpdateLastActivity(identityID string) error {
	_, err := c.send(MsgUpdateLastActivity, []byte(identityID))
	return err
}

// InitiateDeliquescence begins the 30-day countdown for the identity.
func (c *Client) InitiateDeliquescence(identityID string) error {
	_, err := c.send(MsgInitiateDeliquescence, []byte(identityID))
	return err
}

// ExecuteDeliquescence permanently deletes the identity and all associated keys.
func (c *Client) ExecuteDeliquescence(identityID string) error {
	_, err := c.send(MsgExecuteDeliquescence, []byte(identityID))
	return err
}

// ── Mutual Burn API ───────────────────────────────────────────────────────────

// InitiateBurn registers a burn request from `initiatorID` for `dimensionID`.
func (c *Client) InitiateBurn(dimensionID, initiatorID string) error {
	payload := []byte(dimensionID + "\x00" + initiatorID)
	_, err := c.send(MsgInitiateBurn, payload)
	return err
}

// ConfirmBurn registers a burn confirmation from `confirmerID`.
func (c *Client) ConfirmBurn(dimensionID, confirmerID string) error {
	payload := []byte(dimensionID + "\x00" + confirmerID)
	_, err := c.send(MsgConfirmBurn, payload)
	return err
}

// ExecuteBurn triggers the burn once 2 confirmations are registered.
// If deleteRelics is true, all Relics in the dimension are also purged.
func (c *Client) ExecuteBurn(dimensionID string, deleteRelics bool) error {
	delByte := byte(0)
	if deleteRelics {
		delByte = 1
	}
	payload := append([]byte{delByte}, []byte(dimensionID)...)
	_, err := c.send(MsgExecuteBurn, payload)
	return err
}

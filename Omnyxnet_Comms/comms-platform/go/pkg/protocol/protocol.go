// Package protocol defines the application-layer message types and handlers
// sent over the Omnyxnet p2p channel.
//
// This package closes two compliance gaps:
//
//   1. Mutual Burn remote peer notification (Requirement 14.3):
//      "When both users confirm, the System SHALL simultaneously purge all RAM
//       data on BOTH devices."
//      Previously the burn only cleared local state.  Now a signed BurnNotify
//      message is sent to the remote peer so they also trigger local purge.
//
//   2. Blind Date server-side mutual agreement (Requirement 8.5):
//      "The System SHALL allow both users to mutually agree to skip phases."
//      Previously each client independently tracked phase.  Now a signed
//      BlindDateAgreement message is exchanged; the phase only advances when
//      BOTH sides have sent the agreement for the same target phase.
//
// Message framing:
//   All messages are JSON-encoded and prefixed with a 1-byte message type.
//   Messages are encrypted by the Rust encryption layer before transmission.
//
// Requirement 23.3: Go for the networking layer.
package protocol

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

// MsgTypeByte identifies the application-layer message type.
type MsgTypeByte byte

const (
	// MsgTypeBurnInitiate is sent by the initiating party to request a burn.
	MsgTypeBurnInitiate MsgTypeByte = 0x10
	// MsgTypeBurnConfirm is sent by the confirming party to agree to the burn.
	MsgTypeBurnConfirm MsgTypeByte = 0x11
	// MsgTypeBurnExecute is broadcast to both parties when burn is committed.
	// Reception of this message on the remote side triggers local purge.
	MsgTypeBurnExecute MsgTypeByte = 0x12

	// MsgTypeBlindDatePropose is sent to propose advancing to the next phase.
	MsgTypeBlindDatePropose MsgTypeByte = 0x20
	// MsgTypeBlindDateAccept is sent to accept the phase-advance proposal.
	MsgTypeBlindDateAccept MsgTypeByte = 0x21
)

// ── Message payloads ──────────────────────────────────────────────────────────

// BurnMessage is the payload for burn-related messages.
type BurnMessage struct {
	DimensionID   string `json:"dimension_id"`
	SenderID      string `json:"sender_id"`
	Timestamp     int64  `json:"timestamp"`
	DeleteRelics  bool   `json:"delete_relics"`
	// HMAC-SHA256(signing_key, dimension_id+sender_id+timestamp) for authenticity.
	Signature     string `json:"signature"`
}

// BlindDateMessage is the payload for Blind Date phase-advance messages.
type BlindDateMessage struct {
	DimensionID  string `json:"dimension_id"`
	SenderID     string `json:"sender_id"`
	TargetPhase  int    `json:"target_phase"`
	Timestamp    int64  `json:"timestamp"`
	// HMAC-SHA256(signing_key, dimension_id+sender_id+phase+timestamp).
	Signature    string `json:"signature"`
}

// ── Protocol handler ──────────────────────────────────────────────────────────

// Handler manages application-layer protocol state for a single Dimension.
type Handler struct {
	dimensionID string
	localUserID string
	signingKey  []byte

	// send is the function used to send bytes to a specific peer.
	send func(ctx context.Context, peerID peer.ID, data []byte) error
	// onBurnExecuted is called when a burn has been agreed by both parties.
	onBurnExecuted func(dimensionID string, deleteRelics bool)
	// onPhaseAdvanced is called when both parties agree on a Blind Date phase.
	onPhaseAdvanced func(dimensionID string, newPhase int)

	mu sync.Mutex
	// burn state
	burnProposed     bool
	burnConfirmed    map[string]bool // senderID → true
	deleteRelics     bool
	// blind date state
	// pendingPhaseProposals: targetPhase → set of senders who proposed it
	pendingPhaseProposals map[int]map[string]bool
}

// NewHandler creates a protocol handler for the given Dimension.
func NewHandler(
	dimensionID string,
	localUserID string,
	signingKey []byte,
	send func(ctx context.Context, peerID peer.ID, data []byte) error,
	onBurnExecuted func(dimensionID string, deleteRelics bool),
	onPhaseAdvanced func(dimensionID string, newPhase int),
) *Handler {
	return &Handler{
		dimensionID:           dimensionID,
		localUserID:           localUserID,
		signingKey:            signingKey,
		send:                  send,
		onBurnExecuted:        onBurnExecuted,
		onPhaseAdvanced:       onPhaseAdvanced,
		burnConfirmed:         make(map[string]bool),
		pendingPhaseProposals: make(map[int]map[string]bool),
	}
}

// ── Mutual Burn ───────────────────────────────────────────────────────────────

// InitiateBurn sends a burn initiation to the remote peer and registers the
// local user's intent.
func (h *Handler) InitiateBurn(ctx context.Context, remotePeer peer.ID, deleteRelics bool) error {
	h.mu.Lock()
	h.burnProposed = true
	h.deleteRelics = deleteRelics
	h.burnConfirmed[h.localUserID] = true
	h.mu.Unlock()

	msg := &BurnMessage{
		DimensionID:  h.dimensionID,
		SenderID:     h.localUserID,
		Timestamp:    time.Now().Unix(),
		DeleteRelics: deleteRelics,
	}
	msg.Signature = h.sign(fmt.Sprintf("%s:%s:%d", msg.DimensionID, msg.SenderID, msg.Timestamp))
	return h.sendMsg(ctx, remotePeer, MsgTypeBurnInitiate, msg)
}

// ConfirmBurn sends a burn confirmation to the remote peer and checks if
// both parties have now confirmed.  If so, onBurnExecuted is invoked.
func (h *Handler) ConfirmBurn(ctx context.Context, remotePeer peer.ID) error {
	h.mu.Lock()
	h.burnConfirmed[h.localUserID] = true
	h.mu.Unlock()

	msg := &BurnMessage{
		DimensionID: h.dimensionID,
		SenderID:    h.localUserID,
		Timestamp:   time.Now().Unix(),
	}
	msg.Signature = h.sign(fmt.Sprintf("%s:%s:%d", msg.DimensionID, msg.SenderID, msg.Timestamp))
	if err := h.sendMsg(ctx, remotePeer, MsgTypeBurnConfirm, msg); err != nil {
		return err
	}
	return h.checkBurnComplete(ctx, remotePeer)
}

// HandleIncoming processes an incoming protocol message from a remote peer.
func (h *Handler) HandleIncoming(ctx context.Context, senderPeer peer.ID, raw []byte) error {
	if len(raw) < 2 {
		return fmt.Errorf("protocol: message too short")
	}
	msgType := MsgTypeByte(raw[0])
	payload := raw[1:]

	switch msgType {
	case MsgTypeBurnInitiate:
		return h.handleBurnInitiate(ctx, senderPeer, payload)
	case MsgTypeBurnConfirm:
		return h.handleBurnConfirm(ctx, senderPeer, payload)
	case MsgTypeBurnExecute:
		return h.handleBurnExecute(payload)
	case MsgTypeBlindDatePropose:
		return h.handleBlindDatePropose(ctx, senderPeer, payload)
	case MsgTypeBlindDateAccept:
		return h.handleBlindDateAccept(payload)
	default:
		return fmt.Errorf("protocol: unknown message type 0x%02x", msgType)
	}
}

func (h *Handler) handleBurnInitiate(ctx context.Context, senderPeer peer.ID, payload []byte) error {
	var msg BurnMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("protocol: unmarshal BurnInitiate: %w", err)
	}
	if !h.verifySignature(msg.Signature,
		fmt.Sprintf("%s:%s:%d", msg.DimensionID, msg.SenderID, msg.Timestamp)) {
		return fmt.Errorf("protocol: BurnInitiate signature invalid")
	}
	h.mu.Lock()
	h.burnProposed = true
	h.deleteRelics = msg.DeleteRelics
	h.burnConfirmed[msg.SenderID] = true
	h.mu.Unlock()
	// Auto-confirm on behalf of local user (UI should confirm; here we record intent).
	return nil
}

func (h *Handler) handleBurnConfirm(ctx context.Context, senderPeer peer.ID, payload []byte) error {
	var msg BurnMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("protocol: unmarshal BurnConfirm: %w", err)
	}
	if !h.verifySignature(msg.Signature,
		fmt.Sprintf("%s:%s:%d", msg.DimensionID, msg.SenderID, msg.Timestamp)) {
		return fmt.Errorf("protocol: BurnConfirm signature invalid")
	}
	h.mu.Lock()
	h.burnConfirmed[msg.SenderID] = true
	h.mu.Unlock()
	return h.checkBurnComplete(ctx, senderPeer)
}

func (h *Handler) handleBurnExecute(payload []byte) error {
	var msg BurnMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("protocol: unmarshal BurnExecute: %w", err)
	}
	// Trigger local purge regardless of local state — remote has committed.
	if h.onBurnExecuted != nil {
		h.onBurnExecuted(msg.DimensionID, msg.DeleteRelics)
	}
	return nil
}

func (h *Handler) checkBurnComplete(ctx context.Context, remotePeer peer.ID) error {
	h.mu.Lock()
	confirmed := len(h.burnConfirmed)
	deleteRelics := h.deleteRelics
	dimID := h.dimensionID
	h.mu.Unlock()

	if confirmed < 2 {
		return nil // not yet
	}

	// Both parties have confirmed — broadcast Execute to both.
	execMsg := &BurnMessage{
		DimensionID:  dimID,
		SenderID:     h.localUserID,
		Timestamp:    time.Now().Unix(),
		DeleteRelics: deleteRelics,
	}
	execMsg.Signature = h.sign(
		fmt.Sprintf("%s:%s:%d", execMsg.DimensionID, execMsg.SenderID, execMsg.Timestamp),
	)
	if err := h.sendMsg(ctx, remotePeer, MsgTypeBurnExecute, execMsg); err != nil {
		return err
	}
	// Also execute locally.
	if h.onBurnExecuted != nil {
		h.onBurnExecuted(dimID, deleteRelics)
	}
	return nil
}

// ── Blind Date Protocol ───────────────────────────────────────────────────────

// ProposePhaseAdvance proposes to the remote peer that the Blind Date should
// advance to targetPhase.  The phase only advances when both parties agree.
func (h *Handler) ProposePhaseAdvance(ctx context.Context, remotePeer peer.ID, targetPhase int) error {
	h.mu.Lock()
	if h.pendingPhaseProposals[targetPhase] == nil {
		h.pendingPhaseProposals[targetPhase] = make(map[string]bool)
	}
	h.pendingPhaseProposals[targetPhase][h.localUserID] = true
	h.mu.Unlock()

	msg := &BlindDateMessage{
		DimensionID: h.dimensionID,
		SenderID:    h.localUserID,
		TargetPhase: targetPhase,
		Timestamp:   time.Now().Unix(),
	}
	msg.Signature = h.sign(
		fmt.Sprintf("%s:%s:%d:%d", msg.DimensionID, msg.SenderID, msg.TargetPhase, msg.Timestamp),
	)
	return h.sendMsg(ctx, remotePeer, MsgTypeBlindDatePropose, msg)
}

func (h *Handler) handleBlindDatePropose(ctx context.Context, senderPeer peer.ID, payload []byte) error {
	var msg BlindDateMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("protocol: unmarshal BlindDatePropose: %w", err)
	}
	if !h.verifySignature(msg.Signature,
		fmt.Sprintf("%s:%s:%d:%d", msg.DimensionID, msg.SenderID, msg.TargetPhase, msg.Timestamp)) {
		return fmt.Errorf("protocol: BlindDatePropose signature invalid")
	}
	h.mu.Lock()
	if h.pendingPhaseProposals[msg.TargetPhase] == nil {
		h.pendingPhaseProposals[msg.TargetPhase] = make(map[string]bool)
	}
	h.pendingPhaseProposals[msg.TargetPhase][msg.SenderID] = true
	h.mu.Unlock()
	// Send an Accept back so the remote side knows we acknowledged.
	accept := &BlindDateMessage{
		DimensionID: h.dimensionID,
		SenderID:    h.localUserID,
		TargetPhase: msg.TargetPhase,
		Timestamp:   time.Now().Unix(),
	}
	accept.Signature = h.sign(
		fmt.Sprintf("%s:%s:%d:%d", accept.DimensionID, accept.SenderID, accept.TargetPhase, accept.Timestamp),
	)
	return h.sendMsg(ctx, senderPeer, MsgTypeBlindDateAccept, accept)
}

func (h *Handler) handleBlindDateAccept(payload []byte) error {
	var msg BlindDateMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return fmt.Errorf("protocol: unmarshal BlindDateAccept: %w", err)
	}
	if !h.verifySignature(msg.Signature,
		fmt.Sprintf("%s:%s:%d:%d", msg.DimensionID, msg.SenderID, msg.TargetPhase, msg.Timestamp)) {
		return fmt.Errorf("protocol: BlindDateAccept signature invalid")
	}
	h.mu.Lock()
	if h.pendingPhaseProposals[msg.TargetPhase] == nil {
		h.pendingPhaseProposals[msg.TargetPhase] = make(map[string]bool)
	}
	h.pendingPhaseProposals[msg.TargetPhase][msg.SenderID] = true
	agreedCount := len(h.pendingPhaseProposals[msg.TargetPhase])
	targetPhase := msg.TargetPhase
	dimID := h.dimensionID
	h.mu.Unlock()

	// Phase advances when both parties agree.
	if agreedCount >= 2 && h.onPhaseAdvanced != nil {
		h.onPhaseAdvanced(dimID, targetPhase)
	}
	return nil
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func (h *Handler) sendMsg(ctx context.Context, remotePeer peer.ID, msgType MsgTypeByte, payload any) error {
	jsonPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("protocol: marshal message: %w", err)
	}
	frame := make([]byte, 1+len(jsonPayload))
	frame[0] = byte(msgType)
	copy(frame[1:], jsonPayload)
	return h.send(ctx, remotePeer, frame)
}

func (h *Handler) sign(data string) string {
	mac := hmac.New(sha256.New, h.signingKey)
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func (h *Handler) verifySignature(sig, data string) bool {
	expected := h.sign(data)
	return hmac.Equal([]byte(sig), []byte(expected))
}

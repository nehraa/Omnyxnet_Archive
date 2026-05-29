// protocol_test.go — Unit tests for the Mutual Burn and Blind Date protocol

package protocol

import (
"context"
"crypto/rand"
"encoding/json"
"fmt"
"testing"

"github.com/libp2p/go-libp2p/core/peer"
)

func testKey(t *testing.T) []byte {
t.Helper()
k := make([]byte, 32)
if _, err := rand.Read(k); err != nil {
t.Fatal(err)
}
return k
}

// fakeRouter records all messages sent to each peer.
type fakeRouter struct {
sent map[peer.ID][][]byte
}

func newFakeRouter() *fakeRouter { return &fakeRouter{sent: make(map[peer.ID][][]byte)} }

func (r *fakeRouter) Send(_ context.Context, peerID peer.ID, data []byte) error {
cp := make([]byte, len(data))
copy(cp, data)
r.sent[peerID] = append(r.sent[peerID], cp)
return nil
}

func marshalWithType(msgType MsgTypeByte, payload any) ([]byte, error) {
body, err := json.Marshal(payload)
if err != nil {
return nil, err
}
frame := make([]byte, 1+len(body))
frame[0] = byte(msgType)
copy(frame[1:], body)
return frame, nil
}

// ── Mutual Burn Tests ─────────────────────────────────────────────────────────

func TestBurnInitiateAndConfirm(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")

var burnExecuted string
router := newFakeRouter()

handler := NewHandler(
"dim-001",
"alice",
key,
router.Send,
func(dimID string, _ bool) { burnExecuted = dimID },
nil,
)

// Alice initiates burn.
if err := handler.InitiateBurn(ctx, remotePeer, true); err != nil {
t.Fatalf("InitiateBurn: %v", err)
}
if len(router.sent[remotePeer]) != 1 {
t.Fatalf("expected 1 message sent, got %d", len(router.sent[remotePeer]))
}
if MsgTypeByte(router.sent[remotePeer][0][0]) != MsgTypeBurnInitiate {
t.Errorf("expected BurnInitiate message type")
}

// Simulate Bob's BurnConfirm arriving.
confirmMsg := BurnMessage{
DimensionID: "dim-001",
SenderID:    "bob",
Timestamp:   1234567890,
}
confirmMsg.Signature = handler.sign("dim-001:bob:1234567890")
jsonBytes, err := marshalWithType(MsgTypeBurnConfirm, confirmMsg)
if err != nil {
t.Fatal(err)
}
if err := handler.HandleIncoming(ctx, remotePeer, jsonBytes); err != nil {
t.Fatalf("HandleIncoming BurnConfirm: %v", err)
}

// After both confirmed, burn should have executed locally.
if burnExecuted != "dim-001" {
t.Errorf("expected burn executed for dim-001, got %q", burnExecuted)
}
}

func TestBurnRequiresTwoParties(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")
router := newFakeRouter()
burnCount := 0

handler := NewHandler(
"dim-002",
"alice",
key,
router.Send,
func(_ string, _ bool) { burnCount++ },
nil,
)

// Only Alice initiates — no confirmation yet.
_ = handler.InitiateBurn(ctx, remotePeer, false)
if burnCount != 0 {
t.Errorf("burn should not execute before 2 confirmations")
}
}

// ── Blind Date Tests ──────────────────────────────────────────────────────────

func TestBlindDateMutualAgreement(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")
router := newFakeRouter()
var advancedPhase int

handler := NewHandler(
"dim-003",
"alice",
key,
router.Send,
nil,
func(_ string, phase int) { advancedPhase = phase },
)

// Alice proposes phase 2.
if err := handler.ProposePhaseAdvance(ctx, remotePeer, 2); err != nil {
t.Fatalf("ProposePhaseAdvance: %v", err)
}
if len(router.sent[remotePeer]) != 1 {
t.Fatalf("expected 1 propose message")
}

// Simulate Bob's BlindDateAccept.
acceptMsg := BlindDateMessage{
DimensionID: "dim-003",
SenderID:    "bob",
TargetPhase: 2,
Timestamp:   9999,
}
acceptMsg.Signature = handler.sign("dim-003:bob:2:9999")
jsonBytes, err := marshalWithType(MsgTypeBlindDateAccept, acceptMsg)
if err != nil {
t.Fatal(err)
}
if err := handler.HandleIncoming(ctx, remotePeer, jsonBytes); err != nil {
t.Fatalf("HandleIncoming BlindDateAccept: %v", err)
}

if advancedPhase != 2 {
t.Errorf("expected phase advance to 2, got %d", advancedPhase)
}
}

func TestBlindDateSinglePartyDoesNotAdvance(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")
router := newFakeRouter()
advanced := false

handler := NewHandler(
"dim-004",
"alice",
key,
router.Send,
nil,
func(_ string, _ int) { advanced = true },
)

// Only Alice proposes — no accept yet.
_ = handler.ProposePhaseAdvance(ctx, remotePeer, 2)
if advanced {
t.Error("phase should not advance with only one party")
}
}

func TestBlindDateSignatureVerification(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")
router := newFakeRouter()

handler := NewHandler("dim-005", "alice", key, router.Send, nil, nil)

// Tamper the signature.
acceptMsg := BlindDateMessage{
DimensionID: "dim-005",
SenderID:    "eve",
TargetPhase: 3,
Timestamp:   1,
Signature:   "invalid_sig",
}
jsonBytes, err := marshalWithType(MsgTypeBlindDateAccept, acceptMsg)
if err != nil {
t.Fatal(err)
}
err = handler.HandleIncoming(ctx, remotePeer, jsonBytes)
if err == nil {
t.Error("expected signature verification to fail for tampered message")
}
}

func TestUnknownMessageType(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-peer")
router := newFakeRouter()

handler := NewHandler("dim-006", "alice", key, router.Send, nil, nil)
raw := []byte{0xFF, '{', '}'}
err := handler.HandleIncoming(ctx, remotePeer, raw)
if err == nil {
t.Error("expected error for unknown message type")
}
}

func TestBurnSignatureVerification(t *testing.T) {
key := testKey(t)
ctx := context.Background()
remotePeer := peer.ID("remote-bob")
router := newFakeRouter()

handler := NewHandler("dim-007", "alice", key, router.Send, nil, nil)

// Tampered burn confirm.
msg := BurnMessage{
DimensionID: "dim-007",
SenderID:    "mallory",
Timestamp:   42,
Signature:   "tampered",
}
jsonBytes, _ := marshalWithType(MsgTypeBurnConfirm, msg)
err := handler.HandleIncoming(ctx, remotePeer, jsonBytes)
if err == nil {
t.Error("expected signature failure for tampered BurnConfirm")
}
}

// Suppress unused import.
var _ = fmt.Sprintf

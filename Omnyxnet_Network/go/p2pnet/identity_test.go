package p2pnet

import (
	"strings"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPubKeyDIDEd25519(t *testing.T) {
	_, pub, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("failed to generate Ed25519 key: %v", err)
	}

	did, err := PubKeyDID(pub)
	if err != nil {
		t.Fatalf("PubKeyDID() error: %v", err)
	}
	if !strings.HasPrefix(did, "did:key:z") {
		t.Fatalf("expected DID with prefix 'did:key:z', got %q", did)
	}
}

func TestPubKeyDIDSecp256k1(t *testing.T) {
	_, pub, err := crypto.GenerateSecp256k1Key(nil)
	if err != nil {
		t.Fatalf("failed to generate Secp256k1 key: %v", err)
	}

	did, err := PubKeyDID(pub)
	if err != nil {
		t.Fatalf("PubKeyDID() error: %v", err)
	}
	if !strings.HasPrefix(did, "did:key:z") {
		t.Fatalf("expected DID with prefix 'did:key:z', got %q", did)
	}
}

func TestVerifyPeerDID(t *testing.T) {
	_, pub, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	peerID, err := peer.IDFromPublicKey(pub)
	if err != nil {
		t.Fatalf("failed to create peer ID: %v", err)
	}

	did, err := PubKeyDID(pub)
	if err != nil {
		t.Fatalf("PubKeyDID() error: %v", err)
	}

	ok, err := VerifyPeerDID(peerID, did)
	if err != nil {
		t.Fatalf("VerifyPeerDID() error: %v", err)
	}
	if !ok {
		t.Fatal("expected DID to verify for matching peer")
	}
}

func TestVerifyPeerDIDWrongDID(t *testing.T) {
	_, pub, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	_, pub2, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("failed to generate second key: %v", err)
	}

	peerID, err := peer.IDFromPublicKey(pub)
	if err != nil {
		t.Fatalf("failed to create peer ID: %v", err)
	}

	// DID derived from a different key
	did2, err := PubKeyDID(pub2)
	if err != nil {
		t.Fatalf("PubKeyDID() error: %v", err)
	}

	ok, err := VerifyPeerDID(peerID, did2)
	if err != nil {
		t.Fatalf("VerifyPeerDID() unexpected error: %v", err)
	}
	if ok {
		t.Fatal("expected DID verification to fail for mismatched peer")
	}
}

func TestPubKeyDIDDifferentKeysProduceDifferentDIDs(t *testing.T) {
	_, pub1, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("key gen 1: %v", err)
	}
	_, pub2, err := crypto.GenerateEd25519Key(nil)
	if err != nil {
		t.Fatalf("key gen 2: %v", err)
	}

	did1, err := PubKeyDID(pub1)
	if err != nil {
		t.Fatalf("did 1: %v", err)
	}
	did2, err := PubKeyDID(pub2)
	if err != nil {
		t.Fatalf("did 2: %v", err)
	}

	if did1 == did2 {
		t.Fatal("expected different DIDs for different keys")
	}
}

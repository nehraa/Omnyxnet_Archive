package p2pnet

import (
	"encoding/binary"
	"fmt"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/multiformats/go-multibase"
)

// Multicodec prefixes for did:key encoding (varint-encoded).
// https://w3c-ccg.github.io/did-method-key/
const (
	multicodecEd25519Pub   = 0xed   // ed25519-pub
	multicodecSecp256k1Pub = 0xe7   // secp256k1-pub
	multicodecRSAPub       = 0x1205 // rsa-pub
)

// PeerDID encodes a libp2p host's public key as a did:key DID.
// The resulting DID is self-certifying: possession of the private key
// proves ownership, so no central CA is required.
func PeerDID(h host.Host) (string, error) {
	privKey := h.Peerstore().PrivKey(h.ID())
	if privKey == nil {
		return "", fmt.Errorf("private key not available for local peer %s", h.ID())
	}
	return PubKeyDID(privKey.GetPublic())
}

// PubKeyDID encodes any libp2p public key as a did:key DID.
// Raw key bytes (via pub.Raw()) are used directly, as required by the
// did:key specification; this avoids double-encoding the key type
// that would occur with crypto.MarshalPublicKey's protobuf wrapper.
func PubKeyDID(pub crypto.PubKey) (string, error) {
	raw, err := pub.Raw()
	if err != nil {
		return "", fmt.Errorf("failed to get raw public key bytes: %w", err)
	}

	prefix, err := multicodecPrefixForKey(pub)
	if err != nil {
		return "", err
	}

	// Encode prefix as unsigned varint and prepend to raw key bytes.
	var varintBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(varintBuf[:], uint64(prefix))
	multicodecKey := append(varintBuf[:n], raw...)

	encoded, err := multibase.Encode(multibase.Base58BTC, multicodecKey)
	if err != nil {
		return "", fmt.Errorf("failed to encode DID key: %w", err)
	}

	return "did:key:" + encoded, nil
}

// VerifyPeerDID checks that the given DID matches the peer's known public key.
func VerifyPeerDID(peerID peer.ID, did string) (bool, error) {
	pubKey, err := peerID.ExtractPublicKey()
	if err != nil {
		return false, fmt.Errorf("cannot extract public key from peer ID %s: %w", peerID, err)
	}

	expectedDID, err := PubKeyDID(pubKey)
	if err != nil {
		return false, fmt.Errorf("failed to derive DID for peer %s: %w", peerID, err)
	}

	return expectedDID == did, nil
}

func multicodecPrefixForKey(pub crypto.PubKey) (uint64, error) {
	switch pub.Type() {
	case crypto.Ed25519:
		return multicodecEd25519Pub, nil
	case crypto.Secp256k1:
		return multicodecSecp256k1Pub, nil
	case crypto.RSA:
		return multicodecRSAPub, nil
	default:
		return 0, fmt.Errorf("unsupported key type for DID encoding: %s", pub.Type())
	}
}

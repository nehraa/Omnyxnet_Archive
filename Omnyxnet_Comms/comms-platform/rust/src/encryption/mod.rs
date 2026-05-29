// encryption.rs — Triple-Tier Encryption Engine
//
// Implements three encryption tiers (Requirement 2):
//   Fortress  — X25519 + AES-256-GCM (asymmetric key exchange, symmetric data encryption)
//   Warrior   — AES-256-GCM with a shared symmetric key
//   Berserker — No encryption (pass-through)
//
// Entropy for key generation is provided by the EntropyCollector (see entropy.rs).

use anyhow::{anyhow, Result};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use tracing::info;
use zeroize::{Zeroize, ZeroizeOnDrop};

use aes_gcm::{
    aead::{Aead, KeyInit},
    Aes256Gcm, Key, Nonce,
};
use sha2::Digest as _;
use x25519_dalek::{PublicKey, StaticSecret};

/// The three encryption tiers offered by the platform.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum EncryptionMode {
    /// Asymmetric: X25519 key exchange + AES-256-GCM data encryption.
    Fortress,
    /// Symmetric: AES-256-GCM with a pre-shared key.
    Warrior,
    /// No encryption.  Data is transmitted in the clear.
    Berserker,
}

impl std::fmt::Display for EncryptionMode {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Fortress => f.write_str("Fortress (Asymmetric)"),
            Self::Warrior => f.write_str("Warrior (Symmetric)"),
            Self::Berserker => f.write_str("Berserker (None)"),
        }
    }
}

/// A 32-byte AES-256 symmetric key that is zeroed on drop.
#[derive(Zeroize, ZeroizeOnDrop)]
pub struct SymmetricKey(pub [u8; 32]);

impl std::fmt::Debug for SymmetricKey {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("SymmetricKey([REDACTED])")
    }
}

impl SymmetricKey {
    /// Generate a new random symmetric key using the provided entropy bytes.
    ///
    /// `entropy` must be at least 32 bytes; only the first 32 are used.
    ///
    /// # Errors
    /// Returns an error if `entropy.len() < 32`.
    pub fn from_entropy(entropy: &[u8]) -> Result<Self> {
        if entropy.len() < 32 {
            return Err(anyhow!(
                "Insufficient entropy: need 32 bytes, got {}",
                entropy.len()
            ));
        }
        let mut key = [0u8; 32];
        key.copy_from_slice(&entropy[..32]);
        Ok(Self(key))
    }

    /// Generate a completely random symmetric key.
    pub fn random() -> Self {
        let mut key = [0u8; 32];
        rand::thread_rng().fill_bytes(&mut key);
        Self(key)
    }
}

/// An X25519 key pair used for Fortress-mode key exchange.
pub struct FortressKeyPair {
    pub static_secret: StaticSecret,
    pub public_key: PublicKey,
}

impl std::fmt::Debug for FortressKeyPair {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("FortressKeyPair")
            .field("public_key", &self.public_key)
            .field("static_secret", &"[REDACTED]")
            .finish()
    }
}

impl FortressKeyPair {
    /// Generate a new random X25519 key pair.
    pub fn generate() -> Self {
        let mut rng = rand::thread_rng();
        let secret = StaticSecret::random_from_rng(&mut rng);
        let public = PublicKey::from(&secret);
        Self {
            static_secret: secret,
            public_key: public,
        }
    }

    /// Return the public key bytes suitable for transmission to the remote peer.
    #[must_use]
    pub fn public_key_bytes(&self) -> [u8; 32] {
        self.public_key.to_bytes()
    }

    /// Derive a shared AES-256 key from this key pair and the remote peer's
    /// 32-byte public key bytes.
    ///
    /// # Errors
    /// Returns an error if `remote_pub_bytes` is not exactly 32 bytes.
    pub fn derive_shared_key(&self, remote_pub_bytes: &[u8]) -> Result<SymmetricKey> {
        if remote_pub_bytes.len() != 32 {
            return Err(anyhow!(
                "Remote public key must be 32 bytes, got {}",
                remote_pub_bytes.len()
            ));
        }
        let mut bytes = [0u8; 32];
        bytes.copy_from_slice(remote_pub_bytes);
        let remote_pub = PublicKey::from(bytes);
        // Use the static secret so both sides derive the same shared secret.
        let shared = self.static_secret.diffie_hellman(&remote_pub);
        // Hash the shared secret to produce a uniform AES key.
        let mut key_bytes = [0u8; 32];
        key_bytes.copy_from_slice(sha2::Sha256::digest(shared.as_bytes()).as_slice());
        Ok(SymmetricKey(key_bytes))
    }
}

/// Encrypt `plaintext` using AES-256-GCM.
///
/// Returns `nonce || ciphertext` where `nonce` is 12 random bytes prepended.
///
/// # Errors
/// Returns an error if AES-GCM encryption fails.
pub fn aes_gcm_encrypt(key: &SymmetricKey, plaintext: &[u8]) -> Result<Vec<u8>> {
    let cipher = Aes256Gcm::new(Key::<Aes256Gcm>::from_slice(&key.0));

    let mut nonce_bytes = [0u8; 12];
    rand::thread_rng().fill_bytes(&mut nonce_bytes);
    let nonce = Nonce::from_slice(&nonce_bytes);

    let ciphertext = cipher
        .encrypt(nonce, plaintext)
        .map_err(|e| anyhow!("AES-GCM encrypt error: {e}"))?;

    let mut output = Vec::with_capacity(12 + ciphertext.len());
    output.extend_from_slice(&nonce_bytes);
    output.extend_from_slice(&ciphertext);
    Ok(output)
}

/// Decrypt a `nonce || ciphertext` blob produced by `aes_gcm_encrypt`.
///
/// # Errors
/// Returns an error if the blob is malformed or authentication fails.
pub fn aes_gcm_decrypt(key: &SymmetricKey, nonce_and_ciphertext: &[u8]) -> Result<Vec<u8>> {
    if nonce_and_ciphertext.len() < 12 {
        return Err(anyhow!("Ciphertext too short to contain nonce"));
    }
    let (nonce_bytes, ciphertext) = nonce_and_ciphertext.split_at(12);
    let nonce = Nonce::from_slice(nonce_bytes);
    let cipher = Aes256Gcm::new(Key::<Aes256Gcm>::from_slice(&key.0));

    cipher
        .decrypt(nonce, ciphertext)
        .map_err(|e| anyhow!("AES-GCM decrypt error (authentication failed?): {e}"))
}

/// The EncryptionEngine manages per-dimension encryption state.
///
/// Each `Dimension` (communication session) has its own `EncryptionMode` and
/// associated key material.  Switching modes re-generates keys (Req 2, AC 7).
#[derive(Debug)]
pub struct EncryptionEngine {
    /// Current mode for this dimension.
    mode: EncryptionMode,
    /// Symmetric key used in Warrior and Fortress (after key exchange) modes.
    symmetric_key: Option<SymmetricKey>,
    /// Our X25519 key pair for Fortress mode.
    key_pair: Option<FortressKeyPair>,
}

impl EncryptionEngine {
    /// Construct a new engine in Warrior mode with a freshly generated key.
    pub fn new(mode: EncryptionMode) -> Self {
        let mut engine = Self {
            mode,
            symmetric_key: None,
            key_pair: None,
        };
        engine.init_for_mode();
        engine
    }

    fn init_for_mode(&mut self) {
        match self.mode {
            EncryptionMode::Warrior => {
                self.symmetric_key = Some(SymmetricKey::random());
                self.key_pair = None;
                info!("EncryptionEngine initialised in Warrior mode");
            }
            EncryptionMode::Fortress => {
                self.key_pair = Some(FortressKeyPair::generate());
                // symmetric_key is derived after key exchange; set to None until then.
                self.symmetric_key = None;
                info!("EncryptionEngine initialised in Fortress mode");
            }
            EncryptionMode::Berserker => {
                self.symmetric_key = None;
                self.key_pair = None;
                info!("EncryptionEngine initialised in Berserker mode (no encryption)");
            }
        }
    }

    /// Switch to a new encryption mode, regenerating all key material.
    pub fn switch_mode(&mut self, new_mode: EncryptionMode) {
        info!("Switching encryption mode from {} to {}", self.mode, new_mode);
        self.mode = new_mode;
        // Explicitly wipe old keys before reinitialising.
        self.symmetric_key = None;
        self.key_pair = None;
        self.init_for_mode();
    }

    /// Return the current encryption mode.
    #[must_use]
    pub fn mode(&self) -> EncryptionMode {
        self.mode
    }

    /// In Fortress mode, return our X25519 public key bytes for exchange.
    ///
    /// # Errors
    /// Returns an error if not in Fortress mode.
    pub fn fortress_public_key(&self) -> Result<Vec<u8>> {
        match &self.key_pair {
            Some(kp) => Ok(kp.public_key_bytes().to_vec()),
            None => Err(anyhow!(
                "fortress_public_key called but no key pair (mode: {})",
                self.mode
            )),
        }
    }

    /// In Fortress mode, complete the key exchange using the remote peer's
    /// public key bytes and store the derived symmetric key.
    ///
    /// # Errors
    /// Returns an error if not in Fortress mode or key derivation fails.
    pub fn fortress_complete_exchange(&mut self, remote_pub_bytes: &[u8]) -> Result<()> {
        match &self.key_pair {
            Some(kp) => {
                let shared = kp.derive_shared_key(remote_pub_bytes)?;
                self.symmetric_key = Some(shared);
                info!("Fortress key exchange complete");
                Ok(())
            }
            None => Err(anyhow!("Not in Fortress mode")),
        }
    }

    /// Set the symmetric key (used in Warrior mode when one side generates and
    /// the other imports the key via a secure out-of-band channel).
    pub fn set_warrior_key(&mut self, key: SymmetricKey) -> Result<()> {
        if self.mode != EncryptionMode::Warrior {
            return Err(anyhow!("set_warrior_key called in non-Warrior mode"));
        }
        self.symmetric_key = Some(key);
        Ok(())
    }

    /// Encrypt `plaintext` according to the current mode.
    ///
    /// - **Fortress/Warrior**: AES-256-GCM encryption.
    /// - **Berserker**: Returns `plaintext` unchanged.
    ///
    /// # Errors
    /// Returns an error if encryption fails or no key is available.
    pub fn encrypt(&self, plaintext: &[u8]) -> Result<Vec<u8>> {
        match self.mode {
            EncryptionMode::Berserker => Ok(plaintext.to_vec()),
            _ => {
                let key = self
                    .symmetric_key
                    .as_ref()
                    .ok_or_else(|| anyhow!("No symmetric key available for encryption"))?;
                aes_gcm_encrypt(key, plaintext)
            }
        }
    }

    /// Decrypt `ciphertext` according to the current mode.
    ///
    /// # Errors
    /// Returns an error if decryption fails or no key is available.
    pub fn decrypt(&self, ciphertext: &[u8]) -> Result<Vec<u8>> {
        match self.mode {
            EncryptionMode::Berserker => Ok(ciphertext.to_vec()),
            _ => {
                let key = self
                    .symmetric_key
                    .as_ref()
                    .ok_or_else(|| anyhow!("No symmetric key available for decryption"))?;
                aes_gcm_decrypt(key, ciphertext)
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_warrior_encrypt_decrypt_roundtrip() {
        let engine = EncryptionEngine::new(EncryptionMode::Warrior);
        let plaintext = b"secret warrior message";
        let ct = engine.encrypt(plaintext).unwrap();
        assert_ne!(ct, plaintext);
        let pt = engine.decrypt(&ct).unwrap();
        assert_eq!(pt, plaintext);
    }

    #[test]
    fn test_berserker_passthrough() {
        let engine = EncryptionEngine::new(EncryptionMode::Berserker);
        let data = b"unencrypted data";
        let ct = engine.encrypt(data).unwrap();
        assert_eq!(ct, data);
        let pt = engine.decrypt(&ct).unwrap();
        assert_eq!(pt, data);
    }

    #[test]
    fn test_fortress_key_exchange_roundtrip() {
        // Simulate Alice and Bob doing an X25519 key exchange.
        let mut alice = EncryptionEngine::new(EncryptionMode::Fortress);
        let mut bob = EncryptionEngine::new(EncryptionMode::Fortress);

        let alice_pub = alice.fortress_public_key().unwrap();
        let bob_pub = bob.fortress_public_key().unwrap();

        // Both sides complete the Diffie-Hellman exchange.
        alice.fortress_complete_exchange(&bob_pub).unwrap();
        bob.fortress_complete_exchange(&alice_pub).unwrap();

        // Alice and Bob now share a symmetric key (derived from the same
        // X25519 static shared secret). Verify bidirectional encryption.
        let plaintext = b"fortress secret";
        let ct = alice.encrypt(plaintext).unwrap();
        let pt = bob.decrypt(&ct).unwrap();
        assert_eq!(pt, plaintext, "Bob could not decrypt Alice's message");

        let ct2 = bob.encrypt(plaintext).unwrap();
        let pt2 = alice.decrypt(&ct2).unwrap();
        assert_eq!(pt2, plaintext, "Alice could not decrypt Bob's message");
    }

    #[test]
    fn test_mode_switch_invalidates_key() {
        let mut engine = EncryptionEngine::new(EncryptionMode::Warrior);
        let ct = engine.encrypt(b"original").unwrap();
        engine.switch_mode(EncryptionMode::Warrior); // regenerates key
        // Old ciphertext should fail to decrypt with the new key.
        assert!(engine.decrypt(&ct).is_err());
    }

    #[test]
    fn test_symmetric_key_from_entropy() {
        let entropy = [0xABu8; 64];
        let key = SymmetricKey::from_entropy(&entropy).unwrap();
        assert_eq!(key.0[..16], entropy[..16]);
    }

    #[test]
    fn test_aes_gcm_tamper_detection() {
        let key = SymmetricKey::random();
        let mut ct = aes_gcm_encrypt(&key, b"authentic data").unwrap();
        // Flip a byte in the ciphertext body (after the 12-byte nonce).
        ct[15] ^= 0xFF;
        assert!(aes_gcm_decrypt(&key, &ct).is_err());
    }
}

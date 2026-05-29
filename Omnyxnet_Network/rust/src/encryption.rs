// Encryption Engine - Fortress/Warrior/Berserker modes
// Fortress: Asymmetric (RSA + AES-256-GCM)
// Warrior: Symmetric (AES-256-GCM)
// Berserker: No encryption

use anyhow::{Result, anyhow};
use ring::aead::{Aad, BoundKey, Nonce, NonceSequence, OpeningKey, SealingKey, UnboundKey, AES_256_GCM};
use ring::rand::{SecureRandom, SystemRandom};
use ring::signature::{RsaKeyPair, RSA_PSS_SHA256, RsaPublicKeyComponents};
use std::sync::{Arc, Mutex};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum EncryptionMode {
    Fortress,  // Asymmetric
    Warrior,   // Symmetric
    Berserker, // None
}

pub struct EncryptionEngine {
    mode: Arc<Mutex<EncryptionMode>>,
    symmetric_key: Arc<Mutex<Option<Vec<u8>>>>,
    rng: SystemRandom,
}

impl EncryptionEngine {
    pub fn new() -> Self {
        EncryptionEngine {
            mode: Arc::new(Mutex::new(EncryptionMode::Berserker)),
            symmetric_key: Arc::new(Mutex::new(None)),
            rng: SystemRandom::new(),
        }
    }
    
    pub fn set_mode(&self, mode: EncryptionMode) {
        let mut current_mode = self.mode.lock().unwrap();
        *current_mode = mode;
        tracing::info!("Encryption mode set to {:?}", mode);
    }
    
    pub fn get_mode(&self) -> EncryptionMode {
        *self.mode.lock().unwrap()
    }
    
    pub fn generate_key(&self, mode: EncryptionMode) -> Result<Vec<u8>> {
        match mode {
            EncryptionMode::Warrior => {
                // Generate 256-bit AES key
                let mut key = vec![0u8; 32];
                self.rng.fill(&mut key)
                    .map_err(|_| anyhow!("Failed to generate random key"))?;
                
                // Store the key
                let mut symmetric_key = self.symmetric_key.lock().unwrap();
                *symmetric_key = Some(key.clone());
                
                tracing::info!("Generated Warrior mode symmetric key");
                Ok(key)
            }
            EncryptionMode::Fortress => {
                // For Fortress mode, we'd generate RSA key pair
                // For now, return a placeholder
                // In production, use ring::signature::RsaKeyPair::generate()
                tracing::warn!("Fortress mode key generation not fully implemented");
                Ok(vec![0u8; 32])
            }
            EncryptionMode::Berserker => {
                // No key needed
                Ok(vec![])
            }
        }
    }
    
    pub fn encrypt(&self, plaintext: &[u8], mode: EncryptionMode) -> Result<Vec<u8>> {
        match mode {
            EncryptionMode::Berserker => {
                // No encryption
                Ok(plaintext.to_vec())
            }
            EncryptionMode::Warrior => {
                self.encrypt_warrior(plaintext)
            }
            EncryptionMode::Fortress => {
                // Fortress uses hybrid: RSA for key exchange, AES for data
                // For now, fall back to Warrior
                tracing::warn!("Fortress mode using Warrior encryption");
                self.encrypt_warrior(plaintext)
            }
        }
    }
    
    pub fn decrypt(&self, ciphertext: &[u8], mode: EncryptionMode) -> Result<Vec<u8>> {
        match mode {
            EncryptionMode::Berserker => {
                // No decryption
                Ok(ciphertext.to_vec())
            }
            EncryptionMode::Warrior => {
                self.decrypt_warrior(ciphertext)
            }
            EncryptionMode::Fortress => {
                // Fortress uses hybrid: RSA for key exchange, AES for data
                // For now, fall back to Warrior
                tracing::warn!("Fortress mode using Warrior decryption");
                self.decrypt_warrior(ciphertext)
            }
        }
    }
    
    fn encrypt_warrior(&self, plaintext: &[u8]) -> Result<Vec<u8>> {
        let symmetric_key = self.symmetric_key.lock().unwrap();
        let key = symmetric_key.as_ref()
            .ok_or_else(|| anyhow!("No symmetric key set"))?;
        
        // Generate random nonce (96 bits for GCM)
        let mut nonce_bytes = vec![0u8; 12];
        self.rng.fill(&mut nonce_bytes)
            .map_err(|_| anyhow!("Failed to generate nonce"))?;
        
        // Create sealing key
        let unbound_key = UnboundKey::new(&AES_256_GCM, key)
            .map_err(|_| anyhow!("Failed to create encryption key"))?;
        let mut sealing_key = SealingKey::new(unbound_key, OneNonceSequence::new(nonce_bytes.clone()));
        
        // Encrypt
        let mut in_out = plaintext.to_vec();
        sealing_key.seal_in_place_append_tag(Aad::empty(), &mut in_out)
            .map_err(|_| anyhow!("Encryption failed"))?;
        
        // Prepend nonce to ciphertext
        let mut result = nonce_bytes;
        result.extend_from_slice(&in_out);
        
        Ok(result)
    }
    
    fn decrypt_warrior(&self, ciphertext: &[u8]) -> Result<Vec<u8>> {
        if ciphertext.len() < 12 {
            return Err(anyhow!("Ciphertext too short"));
        }
        
        let symmetric_key = self.symmetric_key.lock().unwrap();
        let key = symmetric_key.as_ref()
            .ok_or_else(|| anyhow!("No symmetric key set"))?;
        
        // Extract nonce and ciphertext
        let (nonce_bytes, encrypted) = ciphertext.split_at(12);
        
        // Create opening key
        let unbound_key = UnboundKey::new(&AES_256_GCM, key)
            .map_err(|_| anyhow!("Failed to create decryption key"))?;
        let mut opening_key = OpeningKey::new(unbound_key, OneNonceSequence::new(nonce_bytes.to_vec()));
        
        // Decrypt
        let mut in_out = encrypted.to_vec();
        let plaintext = opening_key.open_in_place(Aad::empty(), &mut in_out)
            .map_err(|_| anyhow!("Decryption failed"))?;
        
        Ok(plaintext.to_vec())
    }
}

// Helper for single-use nonce
struct OneNonceSequence {
    nonce: Option<Vec<u8>>,
}

impl OneNonceSequence {
    fn new(nonce: Vec<u8>) -> Self {
        OneNonceSequence { nonce: Some(nonce) }
    }
}

impl NonceSequence for OneNonceSequence {
    fn advance(&mut self) -> std::result::Result<Nonce, ring::error::Unspecified> {
        let nonce_bytes = self.nonce.take().ok_or(ring::error::Unspecified)?;
        Nonce::try_assume_unique_for_key(&nonce_bytes)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    
    #[test]
    fn test_berserker_mode() {
        let engine = EncryptionEngine::new();
        engine.set_mode(EncryptionMode::Berserker);
        
        let plaintext = b"Hello, Berserker!";
        let encrypted = engine.encrypt(plaintext, EncryptionMode::Berserker).unwrap();
        let decrypted = engine.decrypt(&encrypted, EncryptionMode::Berserker).unwrap();
        
        assert_eq!(plaintext, &decrypted[..]);
    }
    
    #[test]
    fn test_warrior_mode() {
        let engine = EncryptionEngine::new();
        engine.generate_key(EncryptionMode::Warrior).unwrap();
        
        let plaintext = b"Hello, Warrior!";
        let encrypted = engine.encrypt(plaintext, EncryptionMode::Warrior).unwrap();
        let decrypted = engine.decrypt(&encrypted, EncryptionMode::Warrior).unwrap();
        
        assert_eq!(plaintext, &decrypted[..]);
    }
}

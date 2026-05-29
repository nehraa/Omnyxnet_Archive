// Entropy Collector - Hardware entropy from sensors
// Collects entropy from microphone, camera, accelerometer for key generation

use anyhow::{Result, anyhow};
use ring::rand::{SecureRandom, SystemRandom};
use sha2::{Sha256, Digest};

#[derive(Debug, Clone, Copy)]
pub enum EntropySource {
    Microphone,
    Camera,
    Accelerometer,
    System,
}

pub struct EntropyCollector {
    rng: SystemRandom,
}

impl EntropyCollector {
    pub fn new() -> Self {
        EntropyCollector {
            rng: SystemRandom::new(),
        }
    }
    
    pub fn collect(&self, source: EntropySource, size: usize) -> Result<Vec<u8>> {
        match source {
            EntropySource::System => self.collect_system(size),
            EntropySource::Microphone => self.collect_microphone(size),
            EntropySource::Camera => self.collect_camera(size),
            EntropySource::Accelerometer => self.collect_accelerometer(size),
        }
    }
    
    fn collect_system(&self, size: usize) -> Result<Vec<u8>> {
        let mut entropy = vec![0u8; size];
        self.rng.fill(&mut entropy)
            .map_err(|_| anyhow!("Failed to collect system entropy"))?;
        
        tracing::debug!("Collected {} bytes of system entropy", size);
        Ok(entropy)
    }
    
    fn collect_microphone(&self, size: usize) -> Result<Vec<u8>> {
        // In production, this would:
        // 1. Capture ambient microphone noise
        // 2. Extract entropy from audio samples
        // 3. Hash and mix with system entropy
        
        // For now, use system entropy with microphone marker
        tracing::warn!("Microphone entropy collection not fully implemented, using system entropy");
        
        let mut entropy = vec![0u8; size];
        self.rng.fill(&mut entropy)
            .map_err(|_| anyhow!("Failed to collect entropy"))?;
        
        // Mix with a marker to differentiate from pure system entropy
        let mut hasher = Sha256::new();
        hasher.update(b"microphone");
        hasher.update(&entropy);
        let hash = hasher.finalize();
        
        // Use hash as entropy source
        let result = if size <= 32 {
            hash[..size].to_vec()
        } else {
            // For larger sizes, repeat hash
            let mut result = Vec::with_capacity(size);
            for i in 0..(size / 32 + 1) {
                let mut hasher = Sha256::new();
                hasher.update(&hash);
                hasher.update(&i.to_le_bytes());
                let chunk = hasher.finalize();
                result.extend_from_slice(&chunk);
            }
            result.truncate(size);
            result
        };
        
        tracing::debug!("Collected {} bytes of microphone entropy", size);
        Ok(result)
    }
    
    fn collect_camera(&self, size: usize) -> Result<Vec<u8>> {
        // In production, this would:
        // 1. Capture camera sensor noise
        // 2. Extract entropy from pixel variations
        // 3. Hash and mix with system entropy
        
        // For now, use system entropy with camera marker
        tracing::warn!("Camera entropy collection not fully implemented, using system entropy");
        
        let mut entropy = vec![0u8; size];
        self.rng.fill(&mut entropy)
            .map_err(|_| anyhow!("Failed to collect entropy"))?;
        
        // Mix with a marker
        let mut hasher = Sha256::new();
        hasher.update(b"camera");
        hasher.update(&entropy);
        let hash = hasher.finalize();
        
        let result = if size <= 32 {
            hash[..size].to_vec()
        } else {
            let mut result = Vec::with_capacity(size);
            for i in 0..(size / 32 + 1) {
                let mut hasher = Sha256::new();
                hasher.update(&hash);
                hasher.update(&i.to_le_bytes());
                let chunk = hasher.finalize();
                result.extend_from_slice(&chunk);
            }
            result.truncate(size);
            result
        };
        
        tracing::debug!("Collected {} bytes of camera entropy", size);
        Ok(result)
    }
    
    fn collect_accelerometer(&self, size: usize) -> Result<Vec<u8>> {
        // In production, this would:
        // 1. Read accelerometer jitter
        // 2. Extract entropy from micro-movements
        // 3. Hash and mix with system entropy
        
        // For now, use system entropy with accelerometer marker
        tracing::warn!("Accelerometer entropy collection not fully implemented, using system entropy");
        
        let mut entropy = vec![0u8; size];
        self.rng.fill(&mut entropy)
            .map_err(|_| anyhow!("Failed to collect entropy"))?;
        
        // Mix with a marker
        let mut hasher = Sha256::new();
        hasher.update(b"accelerometer");
        hasher.update(&entropy);
        let hash = hasher.finalize();
        
        let result = if size <= 32 {
            hash[..size].to_vec()
        } else {
            let mut result = Vec::with_capacity(size);
            for i in 0..(size / 32 + 1) {
                let mut hasher = Sha256::new();
                hasher.update(&hash);
                hasher.update(&i.to_le_bytes());
                let chunk = hasher.finalize();
                result.extend_from_slice(&chunk);
            }
            result.truncate(size);
            result
        };
        
        tracing::debug!("Collected {} bytes of accelerometer entropy", size);
        Ok(result)
    }
    
    pub fn mix_entropy(&self, sources: &[Vec<u8>]) -> Result<Vec<u8>> {
        if sources.is_empty() {
            return Err(anyhow!("No entropy sources provided"));
        }
        
        // Mix all entropy sources using SHA-256
        let mut hasher = Sha256::new();
        for source in sources {
            hasher.update(source);
        }
        let hash = hasher.finalize();
        
        tracing::debug!("Mixed {} entropy sources", sources.len());
        Ok(hash.to_vec())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    
    #[test]
    fn test_collect_system_entropy() {
        let collector = EntropyCollector::new();
        let entropy = collector.collect(EntropySource::System, 32).unwrap();
        assert_eq!(entropy.len(), 32);
    }
    
    #[test]
    fn test_collect_different_sources() {
        let collector = EntropyCollector::new();
        
        let mic = collector.collect(EntropySource::Microphone, 32).unwrap();
        let cam = collector.collect(EntropySource::Camera, 32).unwrap();
        let acc = collector.collect(EntropySource::Accelerometer, 32).unwrap();
        
        assert_eq!(mic.len(), 32);
        assert_eq!(cam.len(), 32);
        assert_eq!(acc.len(), 32);
        
        // They should be different (with very high probability)
        assert_ne!(mic, cam);
        assert_ne!(cam, acc);
    }
    
    #[test]
    fn test_mix_entropy() {
        let collector = EntropyCollector::new();
        
        let source1 = collector.collect(EntropySource::System, 32).unwrap();
        let source2 = collector.collect(EntropySource::Microphone, 32).unwrap();
        
        let mixed = collector.mix_entropy(&[source1, source2]).unwrap();
        assert_eq!(mixed.len(), 32);
    }
}

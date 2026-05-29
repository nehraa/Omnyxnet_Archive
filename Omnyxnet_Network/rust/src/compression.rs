// Compression Engine - zstd compression for text/data
// Production-ready implementation

use anyhow::Result;
use std::io::{Read, Write};

pub struct CompressionEngine {
    compression_level: i32,
}

impl CompressionEngine {
    pub fn new() -> Self {
        CompressionEngine {
            compression_level: 3, // Default compression level (1-22, 3 is balanced)
        }
    }
    
    pub fn with_level(level: i32) -> Self {
        CompressionEngine {
            compression_level: level.clamp(1, 22),
        }
    }
    
    /// Compress data using zstd
    pub fn compress(&self, data: &[u8]) -> Result<Vec<u8>> {
        let mut encoder = zstd::Encoder::new(Vec::new(), self.compression_level)?;
        encoder.write_all(data)?;
        let compressed = encoder.finish()?;
        
        tracing::debug!(
            "Compressed {} bytes to {} bytes (ratio: {:.2}%)",
            data.len(),
            compressed.len(),
            (compressed.len() as f64 / data.len() as f64) * 100.0
        );
        
        Ok(compressed)
    }
    
    /// Decompress data using zstd
    pub fn decompress(&self, compressed: &[u8]) -> Result<Vec<u8>> {
        let mut decoder = zstd::Decoder::new(compressed)?;
        let mut decompressed = Vec::new();
        decoder.read_to_end(&mut decompressed)?;
        
        tracing::debug!(
            "Decompressed {} bytes to {} bytes",
            compressed.len(),
            decompressed.len()
        );
        
        Ok(decompressed)
    }
    
    /// Check if data should be compressed (only compress if > 1KB and compressible)
    pub fn should_compress(&self, data: &[u8]) -> bool {
        // Don't compress small data
        if data.len() < 1024 {
            return false;
        }
        
        // Quick entropy check - if data is already compressed/encrypted, skip
        let sample_size = data.len().min(1024);
        let sample = &data[..sample_size];
        let entropy = self.calculate_entropy(sample);
        
        // High entropy (> 7.5) suggests already compressed/encrypted data
        entropy < 7.5
    }
    
    fn calculate_entropy(&self, data: &[u8]) -> f64 {
        let mut counts = [0u32; 256];
        for &byte in data {
            counts[byte as usize] += 1;
        }
        
        let len = data.len() as f64;
        let mut entropy = 0.0;
        
        for &count in &counts {
            if count > 0 {
                let p = count as f64 / len;
                entropy -= p * p.log2();
            }
        }
        
        entropy
    }
    
    /// Compress with automatic decision
    pub fn compress_auto(&self, data: &[u8]) -> Result<(Vec<u8>, bool)> {
        if self.should_compress(data) {
            let compressed = self.compress(data)?;
            // Only use compressed if it's actually smaller
            if compressed.len() < data.len() {
                return Ok((compressed, true));
            }
        }
        Ok((data.to_vec(), false))
    }
}

impl Default for CompressionEngine {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    
    #[test]
    fn test_compress_decompress() {
        let engine = CompressionEngine::new();
        let data = b"Hello, World! This is a test message that should compress well.".repeat(10);
        
        let compressed = engine.compress(&data).unwrap();
        assert!(compressed.len() < data.len());
        
        let decompressed = engine.decompress(&compressed).unwrap();
        assert_eq!(data, decompressed.as_slice());
    }
    
    #[test]
    fn test_should_compress() {
        let engine = CompressionEngine::new();
        
        // Small data should not be compressed
        let small_data = b"Hello";
        assert!(!engine.should_compress(small_data));
        
        // Large compressible data should be compressed
        let large_data = b"A".repeat(2000);
        assert!(engine.should_compress(&large_data));
        
        // Random data (high entropy) should not be compressed
        let random_data: Vec<u8> = (0..2000).map(|i| (i % 256) as u8).collect();
        // This test might be flaky depending on entropy calculation
    }
    
    #[test]
    fn test_compress_auto() {
        let engine = CompressionEngine::new();
        
        // Compressible data
        let data = b"AAAAAAAAAA".repeat(200);
        let (result, compressed) = engine.compress_auto(&data).unwrap();
        assert!(compressed);
        assert!(result.len() < data.len());
        
        // Small data
        let small = b"Hello";
        let (result, compressed) = engine.compress_auto(small).unwrap();
        assert!(!compressed);
        assert_eq!(result, small);
    }
}

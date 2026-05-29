// File Operations Manager - Relic storage, AI model loading, secure deletion
// Handles all persistent storage operations

use anyhow::{Result, anyhow};
use serde::{Deserialize, Serialize};
use std::fs;
use std::path::{Path, PathBuf};
use uuid::Uuid;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct RelicData {
    pub id: String,
    pub participants: Vec<String>,
    pub conversation_hash: Vec<u8>,
    pub emotion_summary: Vec<f32>,
    pub model_3d: Vec<u8>,
    pub signatures: Vec<Vec<u8>>,
    pub created_at: u64,
    pub metadata: String,
}

pub struct FileOperationsManager {
    relics_dir: PathBuf,
    models_dir: PathBuf,
}

impl FileOperationsManager {
    pub fn new(base_dir: &Path) -> Result<Self> {
        let relics_dir = base_dir.join("relics");
        let models_dir = base_dir.join("models");
        
        // Create directories if they don't exist
        fs::create_dir_all(&relics_dir)?;
        fs::create_dir_all(&models_dir)?;
        
        tracing::info!("FileOperationsManager initialized");
        tracing::info!("  Relics dir: {:?}", relics_dir);
        tracing::info!("  Models dir: {:?}", models_dir);
        
        Ok(FileOperationsManager {
            relics_dir,
            models_dir,
        })
    }
    
    pub fn store_relic(&self, relic: &RelicData) -> Result<()> {
        let relic_path = self.relics_dir.join(format!("{}.relic", relic.id));
        
        // Serialize relic to JSON
        let json = serde_json::to_string_pretty(relic)?;
        
        // Write to file
        fs::write(&relic_path, json)?;
        
        tracing::info!("Stored relic: {}", relic.id);
        Ok(())
    }
    
    pub fn load_relic(&self, relic_id: &str) -> Result<RelicData> {
        let relic_path = self.relics_dir.join(format!("{}.relic", relic_id));
        
        if !relic_path.exists() {
            return Err(anyhow!("Relic not found: {}", relic_id));
        }
        
        // Read file
        let json = fs::read_to_string(&relic_path)?;
        
        // Deserialize
        let relic: RelicData = serde_json::from_str(&json)?;
        
        tracing::info!("Loaded relic: {}", relic_id);
        Ok(relic)
    }
    
    pub fn delete_relic(&self, relic_id: &str) -> Result<()> {
        let relic_path = self.relics_dir.join(format!("{}.relic", relic_id));
        
        if !relic_path.exists() {
            return Err(anyhow!("Relic not found: {}", relic_id));
        }
        
        // Secure deletion: overwrite with random data before deleting
        self.secure_delete(&relic_path)?;
        
        tracing::info!("Deleted relic: {}", relic_id);
        Ok(())
    }
    
    pub fn list_relics(&self) -> Result<Vec<String>> {
        let mut relics = Vec::new();
        
        for entry in fs::read_dir(&self.relics_dir)? {
            let entry = entry?;
            let path = entry.path();
            
            if path.extension().and_then(|s| s.to_str()) == Some("relic") {
                if let Some(stem) = path.file_stem().and_then(|s| s.to_str()) {
                    relics.push(stem.to_string());
                }
            }
        }
        
        Ok(relics)
    }
    
    pub fn load_ai_model(&self, model_name: &str) -> Result<Vec<u8>> {
        let model_path = self.models_dir.join(model_name);
        
        if !model_path.exists() {
            return Err(anyhow!("Model not found: {}", model_name));
        }
        
        // Read model file
        let model_data = fs::read(&model_path)?;
        
        tracing::info!("Loaded AI model: {} ({} bytes)", model_name, model_data.len());
        Ok(model_data)
    }
    
    pub fn store_ai_model(&self, model_name: &str, model_data: &[u8]) -> Result<()> {
        let model_path = self.models_dir.join(model_name);
        
        // Write model file
        fs::write(&model_path, model_data)?;
        
        tracing::info!("Stored AI model: {} ({} bytes)", model_name, model_data.len());
        Ok(())
    }
    
    fn secure_delete(&self, path: &Path) -> Result<()> {
        // Get file size
        let metadata = fs::metadata(path)?;
        let size = metadata.len() as usize;
        
        // Overwrite with random data (3 passes)
        use rand::RngCore;
        let mut rng = rand::thread_rng();
        
        for pass in 0..3 {
            let mut random_data = vec![0u8; size];
            rng.fill_bytes(&mut random_data);
            fs::write(path, &random_data)?;
            tracing::debug!("Secure delete pass {}/3", pass + 1);
        }
        
        // Final zero pass
        let zero_data = vec![0u8; size];
        fs::write(path, &zero_data)?;
        
        // Delete file
        fs::remove_file(path)?;
        
        Ok(())
    }
    
    pub fn purge_all_relics(&self) -> Result<()> {
        let relics = self.list_relics()?;
        
        for relic_id in relics {
            self.delete_relic(&relic_id)?;
        }
        
        tracing::info!("Purged all relics");
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::TempDir;
    
    #[test]
    fn test_store_and_load_relic() {
        let temp_dir = TempDir::new().unwrap();
        let manager = FileOperationsManager::new(temp_dir.path()).unwrap();
        
        let relic = RelicData {
            id: Uuid::new_v4().to_string(),
            participants: vec!["alice".to_string(), "bob".to_string()],
            conversation_hash: vec![1, 2, 3, 4],
            emotion_summary: vec![0.5, 0.3, 0.2],
            model_3d: vec![5, 6, 7, 8],
            signatures: vec![vec![9, 10]],
            created_at: 1234567890,
            metadata: "test relic".to_string(),
        };
        
        manager.store_relic(&relic).unwrap();
        let loaded = manager.load_relic(&relic.id).unwrap();
        
        assert_eq!(relic.id, loaded.id);
        assert_eq!(relic.participants, loaded.participants);
    }
    
    #[test]
    fn test_delete_relic() {
        let temp_dir = TempDir::new().unwrap();
        let manager = FileOperationsManager::new(temp_dir.path()).unwrap();
        
        let relic = RelicData {
            id: Uuid::new_v4().to_string(),
            participants: vec!["alice".to_string()],
            conversation_hash: vec![],
            emotion_summary: vec![],
            model_3d: vec![],
            signatures: vec![],
            created_at: 0,
            metadata: String::new(),
        };
        
        manager.store_relic(&relic).unwrap();
        manager.delete_relic(&relic.id).unwrap();
        
        assert!(manager.load_relic(&relic.id).is_err());
    }
}

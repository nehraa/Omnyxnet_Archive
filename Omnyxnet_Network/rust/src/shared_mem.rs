// Shared Memory Manager - Memory-mapped files for high-bandwidth IPC
// Used for video frames, audio buffers between Rust, Go, Python, Frontend

use anyhow::{Result, anyhow};
use memmap2::{MmapMut, MmapOptions};
use std::collections::HashMap;
use std::fs::{File, OpenOptions};
use std::path::PathBuf;
use std::sync::{Arc, Mutex};

pub struct SharedMemoryRegion {
    id: String,
    size: usize,
    mmap: MmapMut,
    _file: File,
}

impl SharedMemoryRegion {
    pub fn new(id: String, size: usize, file: File, mmap: MmapMut) -> Self {
        SharedMemoryRegion {
            id,
            size,
            mmap,
            _file: file,
        }
    }
    
    pub fn id(&self) -> &str {
        &self.id
    }
    
    pub fn size(&self) -> usize {
        self.size
    }
    
    pub fn write(&mut self, data: &[u8]) -> Result<()> {
        if data.len() > self.size {
            return Err(anyhow!("Data too large for shared memory region"));
        }
        
        self.mmap[..data.len()].copy_from_slice(data);
        self.mmap.flush()?;
        
        Ok(())
    }
    
    pub fn read(&self, size: usize) -> Result<Vec<u8>> {
        if size > self.size {
            return Err(anyhow!("Read size exceeds shared memory region size"));
        }
        
        Ok(self.mmap[..size].to_vec())
    }
    
    pub fn read_all(&self) -> &[u8] {
        &self.mmap[..]
    }
}

pub struct SharedMemoryManager {
    regions: Arc<Mutex<HashMap<String, SharedMemoryRegion>>>,
    base_path: PathBuf,
}

impl SharedMemoryManager {
    pub fn new(base_path: PathBuf) -> Result<Self> {
        // Create base directory if it doesn't exist
        std::fs::create_dir_all(&base_path)?;
        
        tracing::info!("SharedMemoryManager initialized at {:?}", base_path);
        
        Ok(SharedMemoryManager {
            regions: Arc::new(Mutex::new(HashMap::new())),
            base_path,
        })
    }
    
    pub fn create(&self, name: &str, size: usize) -> Result<String> {
        let id = format!("{}_{}", name, uuid::Uuid::new_v4());
        let file_path = self.base_path.join(&id);
        
        // Create file
        let file = OpenOptions::new()
            .read(true)
            .write(true)
            .create(true)
            .open(&file_path)?;
        
        // Set file size
        file.set_len(size as u64)?;
        
        // Create memory map
        let mmap = unsafe { MmapOptions::new().len(size).map_mut(&file)? };
        
        // Create region
        let region = SharedMemoryRegion::new(id.clone(), size, file, mmap);
        
        // Store region
        let mut regions = self.regions.lock().unwrap();
        regions.insert(id.clone(), region);
        
        tracing::info!("Created shared memory region: {} ({} bytes)", id, size);
        Ok(id)
    }
    
    pub fn get_id(&self, name: &str) -> Result<String> {
        let regions = self.regions.lock().unwrap();
        
        for (id, _) in regions.iter() {
            if id.starts_with(name) {
                return Ok(id.clone());
            }
        }
        
        Err(anyhow!("Shared memory region not found: {}", name))
    }
    
    pub fn write(&self, id: &str, data: &[u8]) -> Result<()> {
        let mut regions = self.regions.lock().unwrap();
        
        if let Some(region) = regions.get_mut(id) {
            region.write(data)?;
            tracing::debug!("Wrote {} bytes to shared memory: {}", data.len(), id);
            Ok(())
        } else {
            Err(anyhow!("Shared memory region not found: {}", id))
        }
    }
    
    pub fn read(&self, id: &str, size: usize) -> Result<Vec<u8>> {
        let regions = self.regions.lock().unwrap();
        
        if let Some(region) = regions.get(id) {
            let data = region.read(size)?;
            tracing::debug!("Read {} bytes from shared memory: {}", size, id);
            Ok(data)
        } else {
            Err(anyhow!("Shared memory region not found: {}", id))
        }
    }
    
    pub fn delete(&self, id: &str) -> Result<()> {
        let mut regions = self.regions.lock().unwrap();
        
        if regions.remove(id).is_some() {
            // Delete file
            let file_path = self.base_path.join(id);
            if file_path.exists() {
                std::fs::remove_file(file_path)?;
            }
            
            tracing::info!("Deleted shared memory region: {}", id);
            Ok(())
        } else {
            Err(anyhow!("Shared memory region not found: {}", id))
        }
    }
    
    pub fn list(&self) -> Vec<String> {
        let regions = self.regions.lock().unwrap();
        regions.keys().cloned().collect()
    }
    
    pub fn cleanup_all(&self) -> Result<()> {
        let mut regions = self.regions.lock().unwrap();
        let ids: Vec<String> = regions.keys().cloned().collect();
        
        for id in ids {
            regions.remove(&id);
            
            let file_path = self.base_path.join(&id);
            if file_path.exists() {
                std::fs::remove_file(file_path)?;
            }
        }
        
        tracing::info!("Cleaned up all shared memory regions");
        Ok(())
    }
}

impl Drop for SharedMemoryManager {
    fn drop(&mut self) {
        if let Err(e) = self.cleanup_all() {
            tracing::error!("Failed to cleanup shared memory: {}", e);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::TempDir;
    
    #[test]
    fn test_create_and_write() {
        let temp_dir = TempDir::new().unwrap();
        let manager = SharedMemoryManager::new(temp_dir.path().to_path_buf()).unwrap();
        
        let id = manager.create("test", 1024).unwrap();
        let data = b"Hello, shared memory!";
        
        manager.write(&id, data).unwrap();
        let read_data = manager.read(&id, data.len()).unwrap();
        
        assert_eq!(data, &read_data[..]);
    }
    
    #[test]
    fn test_delete() {
        let temp_dir = TempDir::new().unwrap();
        let manager = SharedMemoryManager::new(temp_dir.path().to_path_buf()).unwrap();
        
        let id = manager.create("test", 1024).unwrap();
        manager.delete(&id).unwrap();
        
        assert!(manager.read(&id, 10).is_err());
    }
    
    #[test]
    fn test_cleanup_all() {
        let temp_dir = TempDir::new().unwrap();
        let manager = SharedMemoryManager::new(temp_dir.path().to_path_buf()).unwrap();
        
        manager.create("test1", 1024).unwrap();
        manager.create("test2", 2048).unwrap();
        
        manager.cleanup_all().unwrap();
        
        assert_eq!(manager.list().len(), 0);
    }
}

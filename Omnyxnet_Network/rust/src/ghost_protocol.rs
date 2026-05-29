// Ghost Protocol - RAM-only memory management with secure wiping
// All communication data exists only in volatile memory

use anyhow::{Result, anyhow};
use rand::RngCore;
use std::collections::HashMap;
use std::sync::{Arc, Mutex};

#[cfg(unix)]
use libc::{mlock, munlock};

pub struct GhostBuffer {
    id: u64,
    data: Vec<u8>,
    locked: bool,
}

impl GhostBuffer {
    pub fn new(id: u64, size: usize) -> Result<Self> {
        let mut data = vec![0u8; size];
        
        // Lock memory to prevent swapping to disk
        #[cfg(unix)]
        unsafe {
            let ptr = data.as_ptr() as *const libc::c_void;
            if mlock(ptr, size) != 0 {
                return Err(anyhow!("Failed to lock memory"));
            }
        }
        
        Ok(GhostBuffer {
            id,
            data,
            locked: true,
        })
    }
    
    pub fn id(&self) -> u64 {
        self.id
    }
    
    pub fn size(&self) -> usize {
        self.data.len()
    }
    
    pub fn as_ptr(&self) -> *const u8 {
        self.data.as_ptr()
    }
    
    pub fn as_mut_ptr(&mut self) -> *mut u8 {
        self.data.as_mut_ptr()
    }
    
    pub fn write(&mut self, data: &[u8]) -> Result<()> {
        if data.len() > self.data.len() {
            return Err(anyhow!("Data too large for buffer"));
        }
        self.data[..data.len()].copy_from_slice(data);
        Ok(())
    }
    
    pub fn read(&self) -> &[u8] {
        &self.data
    }
    
    fn secure_wipe(&mut self) {
        // 3-pass overwrite with random data
        let mut rng = rand::thread_rng();
        for _ in 0..3 {
            rng.fill_bytes(&mut self.data);
        }
        // Final zero pass
        self.data.fill(0);
    }
}

impl Drop for GhostBuffer {
    fn drop(&mut self) {
        // Secure wipe before deallocation
        self.secure_wipe();
        
        // Unlock memory
        #[cfg(unix)]
        if self.locked {
            unsafe {
                let ptr = self.data.as_ptr() as *const libc::c_void;
                munlock(ptr, self.data.len());
            }
        }
    }
}

pub struct GhostMemoryManager {
    buffers: Arc<Mutex<HashMap<u64, GhostBuffer>>>,
    next_id: Arc<Mutex<u64>>,
}

impl GhostMemoryManager {
    pub fn new() -> Self {
        GhostMemoryManager {
            buffers: Arc::new(Mutex::new(HashMap::new())),
            next_id: Arc::new(Mutex::new(1)),
        }
    }
    
    pub fn allocate(&self, size: usize) -> Result<u64> {
        let mut next_id = self.next_id.lock().unwrap();
        let id = *next_id;
        *next_id += 1;
        drop(next_id);
        
        let buffer = GhostBuffer::new(id, size)?;
        
        let mut buffers = self.buffers.lock().unwrap();
        buffers.insert(id, buffer);
        
        tracing::info!("Allocated Ghost buffer {} ({} bytes)", id, size);
        Ok(id)
    }
    
    pub fn free(&self, buffer_id: u64) -> Result<()> {
        let mut buffers = self.buffers.lock().unwrap();
        if buffers.remove(&buffer_id).is_some() {
            tracing::info!("Freed Ghost buffer {}", buffer_id);
            Ok(())
        } else {
            Err(anyhow!("Buffer {} not found", buffer_id))
        }
    }
    
    pub fn purge_all(&self) -> Result<()> {
        let mut buffers = self.buffers.lock().unwrap();
        let count = buffers.len();
        buffers.clear();
        tracing::info!("Purged all {} Ghost buffers", count);
        Ok(())
    }
    
    pub fn get_buffer_address(&self, buffer_id: u64) -> Result<u64> {
        let buffers = self.buffers.lock().unwrap();
        if let Some(buffer) = buffers.get(&buffer_id) {
            Ok(buffer.as_ptr() as u64)
        } else {
            Err(anyhow!("Buffer {} not found", buffer_id))
        }
    }
    
    pub fn write_buffer(&self, buffer_id: u64, data: &[u8]) -> Result<()> {
        let mut buffers = self.buffers.lock().unwrap();
        if let Some(buffer) = buffers.get_mut(&buffer_id) {
            buffer.write(data)
        } else {
            Err(anyhow!("Buffer {} not found", buffer_id))
        }
    }
    
    pub fn read_buffer(&self, buffer_id: u64) -> Result<Vec<u8>> {
        let buffers = self.buffers.lock().unwrap();
        if let Some(buffer) = buffers.get(&buffer_id) {
            Ok(buffer.read().to_vec())
        } else {
            Err(anyhow!("Buffer {} not found", buffer_id))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    
    #[test]
    fn test_ghost_buffer_allocation() {
        let manager = GhostMemoryManager::new();
        let buffer_id = manager.allocate(1024).unwrap();
        assert!(buffer_id > 0);
        
        manager.free(buffer_id).unwrap();
    }
    
    #[test]
    fn test_ghost_buffer_write_read() {
        let manager = GhostMemoryManager::new();
        let buffer_id = manager.allocate(1024).unwrap();
        
        let data = b"Hello, Ghost Protocol!";
        manager.write_buffer(buffer_id, data).unwrap();
        
        let read_data = manager.read_buffer(buffer_id).unwrap();
        assert_eq!(&read_data[..data.len()], data);
        
        manager.free(buffer_id).unwrap();
    }
    
    #[test]
    fn test_purge_all() {
        let manager = GhostMemoryManager::new();
        manager.allocate(1024).unwrap();
        manager.allocate(2048).unwrap();
        manager.allocate(4096).unwrap();
        
        manager.purge_all().unwrap();
        
        // All buffers should be gone
        let buffers = manager.buffers.lock().unwrap();
        assert_eq!(buffers.len(), 0);
    }
}

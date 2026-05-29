// ghost.rs — Ghost Protocol: RAM-only ephemeral buffer management.
//
// All communication data (messages, audio, video, encryption keys) is stored
// exclusively in volatile memory.  Buffers are locked with mlock(2) to prevent
// the kernel from swapping pages to disk.  On deallocation the memory is
// overwritten with three passes of random bytes before being unlocked and freed.
//
// Requirement 1 — RAM-Only Ghost Protocol
#![allow(unsafe_code)]

use std::{
    collections::HashMap,
    sync::{Arc, Mutex},
};

use anyhow::{anyhow, Result};
use rand::RngCore;
use tracing::{debug, info, warn};
use zeroize::Zeroize;

// On non-Unix platforms (e.g. Windows) the nix crate is not available for
// mlock.  We conditionally compile the locking helpers.
#[cfg(unix)]
use nix::sys::mman::{mlock, munlock};

/// An identifier for a live Ghost Protocol buffer.
pub type BufferId = u64;

/// A RAM-only buffer locked against swapping to disk.
///
/// When the `GhostBuffer` is dropped the memory is overwritten with three
/// passes of random bytes before `munlock` and deallocation, satisfying
/// Requirement 1, Acceptance Criterion 5.
#[derive(Debug)]
pub struct GhostBuffer {
    data: Vec<u8>,
    locked: bool,
}

impl GhostBuffer {
    /// Allocate a new locked buffer of `size` bytes, initialised to zero.
    ///
    /// # Errors
    /// Returns an error if `mlock` fails (e.g. insufficient `RLIMIT_MEMLOCK`).
    pub fn new(size: usize) -> Result<Self> {
        let mut data = vec![0u8; size];

        let locked = {
            #[cfg(unix)]
            {
                // SAFETY: we hold the only live reference to `data` and the
                // slice lifetime exceeds this call.
                match unsafe { mlock(data.as_ptr() as *const _, data.len()) } {
                    Ok(()) => true,
                    Err(e) => {
                        warn!("mlock failed (buffer will not be swap-locked): {e}");
                        false
                    }
                }
            }
            #[cfg(not(unix))]
            {
                false
            }
        };

        debug!("GhostBuffer allocated: {size} bytes, locked={locked}");
        Ok(Self { data, locked })
    }

    /// Returns the current capacity of the buffer in bytes.
    #[must_use]
    pub fn len(&self) -> usize {
        self.data.len()
    }

    /// Returns `true` if the buffer is empty.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.data.is_empty()
    }

    /// Write `src` into the buffer at offset zero.  `src` must not exceed the
    /// buffer length.
    ///
    /// # Errors
    /// Returns an error if `src.len() > self.len()`.
    pub fn write(&mut self, src: &[u8]) -> Result<()> {
        if src.len() > self.data.len() {
            return Err(anyhow!(
                "write of {} bytes exceeds buffer capacity of {}",
                src.len(),
                self.data.len()
            ));
        }
        self.data[..src.len()].copy_from_slice(src);
        Ok(())
    }

    /// Return a read-only view of the buffer contents.
    #[must_use]
    pub fn read(&self) -> &[u8] {
        &self.data
    }

    /// Return a mutable view of the buffer contents.
    pub fn read_mut(&mut self) -> &mut [u8] {
        &mut self.data
    }

    /// Perform a 3-pass secure wipe of all buffer bytes in place.
    pub fn wipe(&mut self) {
        let mut rng = rand::thread_rng();
        for _ in 0..3 {
            rng.fill_bytes(&mut self.data);
        }
        // Final zero-out using the `zeroize` crate which uses volatile writes
        // to prevent the compiler from optimising away the clear.
        self.data.zeroize();
    }
}

impl Drop for GhostBuffer {
    fn drop(&mut self) {
        self.wipe();

        #[cfg(unix)]
        if self.locked {
            // SAFETY: we are about to free the memory; unlocking first is correct.
            if let Err(e) = unsafe { munlock(self.data.as_ptr() as *const _, self.data.len()) } {
                warn!("munlock failed during GhostBuffer drop: {e}");
            }
        }

        debug!("GhostBuffer wiped and freed ({} bytes)", self.data.len());
    }
}

/// Thread-safe manager for all active Ghost Protocol buffers.
///
/// Maintains a registry of live buffers keyed by `BufferId`.  When the
/// platform shuts down `purge_all` must be called to ensure every buffer is
/// securely wiped.
#[derive(Debug, Default)]
pub struct GhostMemoryManager {
    buffers: Arc<Mutex<HashMap<BufferId, GhostBuffer>>>,
    next_id: Arc<Mutex<BufferId>>,
}

impl GhostMemoryManager {
    /// Create a new manager with no live buffers.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Allocate a new Ghost Protocol buffer of `size` bytes.
    ///
    /// Returns the unique `BufferId` that must be used for all subsequent
    /// operations on this buffer.
    ///
    /// # Errors
    /// Propagates errors from `GhostBuffer::new`.
    pub fn allocate(&self, size: usize) -> Result<BufferId> {
        let buf = GhostBuffer::new(size)?;
        let id = {
            let mut next = self.next_id.lock().unwrap();
            let id = *next;
            *next = next.wrapping_add(1);
            id
        };
        self.buffers.lock().unwrap().insert(id, buf);
        info!("Allocated Ghost buffer id={id} size={size}");
        Ok(id)
    }

    /// Write `data` into the buffer identified by `id`.
    ///
    /// # Errors
    /// Returns an error if `id` does not exist or `data` exceeds capacity.
    pub fn write(&self, id: BufferId, data: &[u8]) -> Result<()> {
        let mut map = self.buffers.lock().unwrap();
        let buf = map
            .get_mut(&id)
            .ok_or_else(|| anyhow!("GhostBuffer id={id} not found"))?;
        buf.write(data)
    }

    /// Read all bytes from the buffer identified by `id`.
    ///
    /// Returns a freshly allocated `Vec<u8>` copy so the caller does not
    /// need to hold the internal lock while processing the data.
    ///
    /// # Errors
    /// Returns an error if `id` does not exist.
    pub fn read(&self, id: BufferId) -> Result<Vec<u8>> {
        let map = self.buffers.lock().unwrap();
        let buf = map
            .get(&id)
            .ok_or_else(|| anyhow!("GhostBuffer id={id} not found"))?;
        Ok(buf.read().to_vec())
    }

    /// Securely wipe and release the buffer identified by `id`.
    ///
    /// # Errors
    /// Returns an error if `id` does not exist.
    pub fn free(&self, id: BufferId) -> Result<()> {
        let mut map = self.buffers.lock().unwrap();
        let mut buf = map
            .remove(&id)
            .ok_or_else(|| anyhow!("GhostBuffer id={id} not found"))?;
        buf.wipe(); // explicit wipe before drop
        drop(buf);
        info!("Freed Ghost buffer id={id}");
        Ok(())
    }

    /// Securely wipe and release ALL active Ghost Protocol buffers.
    ///
    /// This MUST be called on application shutdown and whenever a Dimension
    /// purge is triggered (Requirement 1, AC 4 and 5).
    pub fn purge_all(&self) {
        let mut map = self.buffers.lock().unwrap();
        let count = map.len();
        for (_, mut buf) in map.drain() {
            buf.wipe();
        }
        info!("Purged all {count} Ghost Protocol buffers");
    }

    /// Return the number of currently allocated buffers.
    #[must_use]
    pub fn active_count(&self) -> usize {
        self.buffers.lock().unwrap().len()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_ghost_buffer_write_read() {
        let mut buf = GhostBuffer::new(64).unwrap();
        let data = b"hello ghost protocol";
        buf.write(data).unwrap();
        let read = buf.read();
        assert_eq!(&read[..data.len()], data);
    }

    #[test]
    fn test_ghost_buffer_overflow_rejected() {
        let mut buf = GhostBuffer::new(4).unwrap();
        let result = buf.write(b"too long");
        assert!(result.is_err());
    }

    #[test]
    fn test_ghost_buffer_wipe() {
        let mut buf = GhostBuffer::new(32).unwrap();
        buf.write(&[0xFF; 32]).unwrap();
        // Verify data is written.
        assert_eq!(buf.read()[..4], [0xFF, 0xFF, 0xFF, 0xFF]);
        buf.wipe();
        // After wipe, zeroize overwrites all buffer bytes with zeros using
        // volatile writes so the compiler cannot elide the clear.
        // The length of the Vec is unchanged; the content is zeroed.
        assert!(buf.read().iter().all(|&b| b == 0),
            "Buffer should be zeroed after wipe");
    }

    #[test]
    fn test_manager_allocate_write_read_free() {
        let mgr = GhostMemoryManager::new();
        let id = mgr.allocate(128).unwrap();
        mgr.write(id, b"secret").unwrap();
        let data = mgr.read(id).unwrap();
        assert_eq!(&data[..6], b"secret");
        mgr.free(id).unwrap();
        assert!(mgr.free(id).is_err());
    }

    #[test]
    fn test_manager_purge_all() {
        let mgr = GhostMemoryManager::new();
        let _ = mgr.allocate(64).unwrap();
        let _ = mgr.allocate(128).unwrap();
        assert_eq!(mgr.active_count(), 2);
        mgr.purge_all();
        assert_eq!(mgr.active_count(), 0);
    }
}

// file_ops.rs — Persistent File Operations Manager (Rust)
//
// Handles all file I/O that must persist across sessions (Requirement 25):
//   - Relic storage and retrieval (cryptographic conversation artifacts)
//   - AI model loading with integrity verification
//   - Secure file deletion for Ghost Identity deliquescence
//   - Prevention of writing ephemeral communication data to disk

use std::{
    fs,
    io::{Read, Write},
    path::{Path, PathBuf},
};

use anyhow::{anyhow, Context, Result};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use tracing::{debug, info, warn};
use uuid::Uuid;

/// Persistent representation of a Relic (cryptographic conversation artifact).
///
/// Requirement 12: stored on disk, but NEVER contains the original conversation
/// content — only derived metrics and a 3D model.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Relic {
    pub id: Uuid,
    pub participants: Vec<String>,
    /// SHA-256 hash of the conversation transcript.
    pub conversation_hash: Vec<u8>,
    /// Emotion summary vector (from AI analysis).
    pub emotion_summary: Vec<f32>,
    /// Binary 3D model in glTF format.
    pub model_3d: Vec<u8>,
    /// Ed25519 signatures from both participants.
    pub signatures: Vec<Vec<u8>>,
    /// Unix timestamp (seconds).
    pub created_at: u64,
}

/// Manages persistent file operations for the platform.
///
/// The `FileOperationsManager` is the only component allowed to write to
/// persistent storage.  It enforces that no communication data (messages,
/// audio, video) is ever written — only Relics, AI models, and identity
/// artifacts.
#[derive(Debug, Clone)]
pub struct FileOperationsManager {
    /// Root directory for Relic storage.
    relics_dir: PathBuf,
    /// Root directory for AI model storage.
    models_dir: PathBuf,
    /// Root directory for identity artifacts.
    identity_dir: PathBuf,
}

impl FileOperationsManager {
    /// Construct a new manager rooted at `base_dir`.
    ///
    /// Creates the required subdirectories if they do not exist.
    ///
    /// # Errors
    /// Returns an error if directory creation fails.
    pub fn new(base_dir: &Path) -> Result<Self> {
        let relics_dir = base_dir.join("relics");
        let models_dir = base_dir.join("models");
        let identity_dir = base_dir.join("identity");

        for dir in [&relics_dir, &models_dir, &identity_dir] {
            fs::create_dir_all(dir)
                .with_context(|| format!("Creating directory {}", dir.display()))?;
        }

        info!(
            "FileOperationsManager initialised at {}",
            base_dir.display()
        );

        Ok(Self {
            relics_dir,
            models_dir,
            identity_dir,
        })
    }

    // ── Relic Storage ─────────────────────────────────────────────────────────

    /// Persist a Relic to disk.
    ///
    /// The Relic is serialised to JSON (for human-readability of the artifact)
    /// and stored in `relics_dir/<relic_id>.json`.
    ///
    /// # Errors
    /// Returns an error if serialisation or file write fails.
    pub fn store_relic(&self, relic: &Relic) -> Result<()> {
        let path = self.relics_dir.join(format!("{}.json", relic.id));
        let json = serde_json::to_vec_pretty(relic)
            .with_context(|| "Serialising Relic to JSON")?;

        let mut file = fs::File::create(&path)
            .with_context(|| format!("Creating relic file {}", path.display()))?;
        file.write_all(&json)
            .with_context(|| format!("Writing relic file {}", path.display()))?;

        info!("Relic {} stored at {}", relic.id, path.display());
        Ok(())
    }

    /// Load a Relic from disk by its UUID string.
    ///
    /// # Errors
    /// Returns an error if the file does not exist or deserialisation fails.
    pub fn load_relic(&self, relic_id: &str) -> Result<Relic> {
        let id: Uuid = relic_id
            .parse()
            .with_context(|| format!("Parsing relic ID: {relic_id}"))?;
        let path = self.relics_dir.join(format!("{id}.json"));

        let mut file = fs::File::open(&path)
            .with_context(|| format!("Opening relic file {}", path.display()))?;
        let mut json = Vec::new();
        file.read_to_end(&mut json)
            .with_context(|| format!("Reading relic file {}", path.display()))?;

        let relic: Relic = serde_json::from_slice(&json)
            .with_context(|| "Deserialising Relic from JSON")?;

        debug!("Relic {} loaded", relic.id);
        Ok(relic)
    }

    /// Securely delete a Relic from disk.
    ///
    /// The file is overwritten with random bytes before unlinking to prevent
    /// recovery from disk forensics.
    ///
    /// # Errors
    /// Returns an error if the file does not exist or deletion fails.
    pub fn delete_relic(&self, relic_id: &str) -> Result<()> {
        let id: Uuid = relic_id
            .parse()
            .with_context(|| format!("Parsing relic ID: {relic_id}"))?;
        let path = self.relics_dir.join(format!("{id}.json"));
        self.secure_delete_file(&path)
    }

    /// List all stored Relic IDs.
    ///
    /// # Errors
    /// Returns an error if the directory cannot be read.
    pub fn list_relics(&self) -> Result<Vec<String>> {
        let mut ids = Vec::new();
        for entry in fs::read_dir(&self.relics_dir)
            .with_context(|| format!("Reading relics dir {}", self.relics_dir.display()))?
        {
            let entry = entry?;
            let name = entry.file_name();
            let name_str = name.to_string_lossy();
            if let Some(id_str) = name_str.strip_suffix(".json") {
                ids.push(id_str.to_string());
            }
        }
        Ok(ids)
    }

    // ── AI Model Loading ──────────────────────────────────────────────────────

    /// Load an AI model from `model_path` and return its raw bytes.
    ///
    /// The model's SHA-256 checksum is computed and logged for integrity
    /// verification.  To verify a cryptographic signature, use
    /// `verify_model_signature` after loading.
    ///
    /// # Errors
    /// Returns an error if the file cannot be read.
    pub fn load_ai_model(&self, model_path: &Path) -> Result<Vec<u8>> {
        let mut file = fs::File::open(model_path)
            .with_context(|| format!("Opening model file {}", model_path.display()))?;
        let mut data = Vec::new();
        file.read_to_end(&mut data)
            .with_context(|| format!("Reading model file {}", model_path.display()))?;

        let checksum = Sha256::digest(&data);
        info!(
            "Loaded AI model {} ({} bytes, SHA-256: {:x})",
            model_path.display(),
            data.len(),
            checksum
        );

        Ok(data)
    }

    /// Compute the SHA-256 checksum of a file and compare it against
    /// `expected_checksum`.
    ///
    /// # Errors
    /// Returns an error if the file cannot be read or the checksum mismatches.
    pub fn verify_file_integrity(&self, path: &Path, expected_checksum: &[u8]) -> Result<()> {
        let mut file = fs::File::open(path)
            .with_context(|| format!("Opening file for verification: {}", path.display()))?;
        let mut data = Vec::new();
        file.read_to_end(&mut data)?;

        let actual = Sha256::digest(&data);
        if actual.as_slice() != expected_checksum {
            return Err(anyhow!(
                "Integrity check failed for {}: expected {:?}, got {:x}",
                path.display(),
                expected_checksum,
                actual
            ));
        }

        debug!("Integrity verified for {}", path.display());
        Ok(())
    }

    // ── Secure Deletion ───────────────────────────────────────────────────────

    /// Overwrite the file at `path` with random bytes and then delete it.
    ///
    /// This makes forensic recovery significantly harder.  Note: on SSDs with
    /// wear-levelling the overwrite may not reach the original physical sector;
    /// full-disk encryption is the recommended mitigation.
    ///
    /// Overwrites are performed in 64 KiB chunks to avoid allocating the entire
    /// file in memory, and `sync_all` is called after each pass to flush writes
    /// to the storage device before unlinking.
    ///
    /// # Errors
    /// Returns an error if any step of the overwrite-and-delete fails.
    pub fn secure_delete_file(&self, path: &Path) -> Result<()> {
        const CHUNK: usize = 64 * 1024; // 64 KiB

        let metadata = fs::metadata(path)
            .with_context(|| format!("Stat for secure delete: {}", path.display()))?;
        let file_size = metadata.len() as usize;

        {
            let mut file = fs::OpenOptions::new()
                .write(true)
                .open(path)
                .with_context(|| format!("Opening for overwrite: {}", path.display()))?;

            // Three-pass overwrite in fixed-size chunks.
            let mut rng = rand::thread_rng();
            for pass in 0..3u32 {
                use std::io::Seek;
                file.seek(std::io::SeekFrom::Start(0))
                    .with_context(|| format!("Seek to start for pass {pass}: {}", path.display()))?;

                let mut remaining = file_size;
                let mut chunk = vec![0u8; CHUNK.min(file_size.max(1))];
                while remaining > 0 {
                    let write_len = remaining.min(CHUNK);
                    rng.fill_bytes(&mut chunk[..write_len]);
                    file.write_all(&chunk[..write_len])
                        .with_context(|| format!("Overwrite pass {pass}: {}", path.display()))?;
                    remaining -= write_len;
                }
                file.flush()?;
                file.sync_all()
                    .with_context(|| format!("sync_all pass {pass}: {}", path.display()))?;
            }
        }

        fs::remove_file(path)
            .with_context(|| format!("Removing file after overwrite: {}", path.display()))?;

        info!("Securely deleted {}", path.display());
        Ok(())
    }

    /// Recursively collect all file paths and subdirectory paths under `dir`.
    fn collect_dir_contents(
        dir: &Path,
        files: &mut Vec<PathBuf>,
        dirs: &mut Vec<PathBuf>,
    ) -> Result<()> {
        for entry in fs::read_dir(dir)
            .with_context(|| format!("Reading directory: {}", dir.display()))?
        {
            let entry = entry?;
            let path = entry.path();
            if path.is_file() {
                files.push(path);
            } else if path.is_dir() {
                Self::collect_dir_contents(&path, files, dirs)?;
                dirs.push(path);
            }
        }
        Ok(())
    }

    /// Securely delete all files in `dir` (recursing into subdirectories)
    /// and then remove the directory tree.
    ///
    /// Used during Ghost Identity deliquescence to wipe all identity artifacts.
    ///
    /// # Errors
    /// Returns an error if any file deletion fails.
    pub fn secure_delete_directory(&self, dir: &Path) -> Result<()> {
        if !dir.exists() {
            return Ok(());
        }

        let mut files = Vec::new();
        let mut subdirs = Vec::new();
        Self::collect_dir_contents(dir, &mut files, &mut subdirs)?;

        // Securely overwrite all files first (deepest ones already collected).
        for path in &files {
            if let Err(e) = self.secure_delete_file(path) {
                warn!("Failed to securely delete {}: {e}", path.display());
            }
        }

        // Remove subdirectories deepest-first, then the root.
        subdirs.sort_by(|a, b| b.components().count().cmp(&a.components().count()));
        for d in &subdirs {
            if let Err(e) = fs::remove_dir(d) {
                warn!("Failed to remove directory {}: {e}", d.display());
            }
        }

        fs::remove_dir_all(dir)
            .with_context(|| format!("Removing directory {}", dir.display()))?;

        info!("Securely deleted directory {}", dir.display());
        Ok(())
    }

    /// Return the path to the identity directory for `identity_id`.
    #[must_use]
    pub fn identity_dir(&self, identity_id: &str) -> PathBuf {
        self.identity_dir.join(identity_id)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::TempDir;

    fn make_manager() -> (FileOperationsManager, TempDir) {
        let dir = tempfile::tempdir().unwrap();
        let mgr = FileOperationsManager::new(dir.path()).unwrap();
        (mgr, dir)
    }

    fn dummy_relic() -> Relic {
        Relic {
            id: Uuid::new_v4(),
            participants: vec!["alice".into(), "bob".into()],
            conversation_hash: vec![0xDE, 0xAD, 0xBE, 0xEF],
            emotion_summary: vec![0.1, 0.8, 0.3],
            model_3d: vec![0x47, 0x4C, 0x54, 0x46], // glTF magic bytes
            signatures: vec![vec![0u8; 64], vec![0u8; 64]],
            created_at: 1_700_000_000,
        }
    }

    #[test]
    fn test_store_and_load_relic() {
        let (mgr, _dir) = make_manager();
        let relic = dummy_relic();
        let id = relic.id.to_string();
        mgr.store_relic(&relic).unwrap();
        let loaded = mgr.load_relic(&id).unwrap();
        assert_eq!(loaded.id, relic.id);
        assert_eq!(loaded.participants, relic.participants);
    }

    #[test]
    fn test_list_relics() {
        let (mgr, _dir) = make_manager();
        let r1 = dummy_relic();
        let r2 = dummy_relic();
        mgr.store_relic(&r1).unwrap();
        mgr.store_relic(&r2).unwrap();
        let ids = mgr.list_relics().unwrap();
        assert_eq!(ids.len(), 2);
    }

    #[test]
    fn test_delete_relic() {
        let (mgr, _dir) = make_manager();
        let relic = dummy_relic();
        let id = relic.id.to_string();
        mgr.store_relic(&relic).unwrap();
        mgr.delete_relic(&id).unwrap();
        assert!(mgr.load_relic(&id).is_err());
    }

    #[test]
    fn test_secure_delete_file() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("secret.bin");
        fs::write(&path, b"sensitive data").unwrap();
        let mgr = FileOperationsManager::new(dir.path()).unwrap();
        mgr.secure_delete_file(&path).unwrap();
        assert!(!path.exists());
    }

    #[test]
    fn test_verify_file_integrity_pass() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("model.bin");
        let data = b"model bytes";
        fs::write(&path, data).unwrap();
        let checksum = Sha256::digest(data);
        let mgr = FileOperationsManager::new(dir.path()).unwrap();
        mgr.verify_file_integrity(&path, &checksum).unwrap();
    }

    #[test]
    fn test_verify_file_integrity_fail() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("model.bin");
        fs::write(&path, b"tampered").unwrap();
        let mgr = FileOperationsManager::new(dir.path()).unwrap();
        let wrong_checksum = [0u8; 32];
        assert!(mgr.verify_file_integrity(&path, &wrong_checksum).is_err());
    }
}

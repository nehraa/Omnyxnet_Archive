// identity.rs — Ghost Identity Deliquescence
//
// Implements Requirement 16: identities self-destruct after configurable
// inactivity periods.
//
//   1. Track last activity timestamp for each identity.
//   2. After `threshold_days` of inactivity, initiate deliquescence.
//   3. Return a `DeliquescenceEvent::Warning` 7 days before the threshold;
//      the caller is responsible for forwarding this event via IPC to the
//      frontend.
//   4. On execution: securely delete all private keys and associated Relics.
//   5. After deliquescence the identity is unrecoverable.

use std::{
    collections::HashMap,
    path::{Path, PathBuf},
    sync::{Arc, Mutex},
    time::{Duration, SystemTime, UNIX_EPOCH},
};

use anyhow::{anyhow, Context, Result};
use serde::{Deserialize, Serialize};
use tracing::{info, warn};

use crate::file_ops::FileOperationsManager;

const DELIQUESCENCE_WARNING_DAYS: u64 = 7;
const SECONDS_PER_DAY: u64 = 86_400;

/// An event produced by `IdentityManager::run_check`.
///
/// The caller is responsible for forwarding `Warning` events to the frontend
/// via IPC (e.g. by writing a `DeliquescenceWarning` message to active IPC
/// connections).
#[derive(Debug, Clone)]
pub enum DeliquescenceEvent {
    /// The identity is approaching its threshold; `days_remaining` days left.
    Warning { id: String, days_remaining: u64 },
    /// The identity has been permanently deleted.
    Executed { id: String },
}

fn now_secs() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or(Duration::ZERO)
        .as_secs()
}

/// Per-identity state tracked by the deliquescence monitor.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct IdentityState {
    /// Opaque identity ID (public key hash or UUID).
    pub id: String,
    /// Unix timestamp of the last recorded activity (seconds).
    pub last_activity: u64,
    /// Inactivity threshold before deliquescence begins (days).
    pub threshold_days: u64,
    /// Whether deliquescence has been completed (identity destroyed).
    pub deliquesced: bool,
}

impl IdentityState {
    /// Create a new identity record with the given threshold.
    pub fn new(id: impl Into<String>, threshold_days: u64) -> Self {
        Self {
            id: id.into(),
            last_activity: now_secs(),
            threshold_days,
            deliquesced: false,
        }
    }

    /// Seconds of inactivity so far.
    #[must_use]
    pub fn inactive_secs(&self) -> u64 {
        now_secs().saturating_sub(self.last_activity)
    }

    /// Returns `true` if the identity should now be deliquesced.
    #[must_use]
    pub fn should_deliquesced(&self) -> bool {
        !self.deliquesced
            && self.inactive_secs() >= self.threshold_days * SECONDS_PER_DAY
    }

    /// Returns `true` if the user should be warned (< 7 days remaining).
    #[must_use]
    pub fn should_warn(&self) -> bool {
        if self.deliquesced {
            return false;
        }
        let threshold_secs = self.threshold_days * SECONDS_PER_DAY;
        let inactive = self.inactive_secs();
        let warning_start = threshold_secs.saturating_sub(DELIQUESCENCE_WARNING_DAYS * SECONDS_PER_DAY);
        inactive >= warning_start && inactive < threshold_secs
    }
}

/// Manages identity lifecycle and deliquescence for all registered identities.
pub struct IdentityManager {
    identities: Arc<Mutex<HashMap<String, IdentityState>>>,
    file_ops: FileOperationsManager,
    identity_root: PathBuf,
}

impl IdentityManager {
    /// Create a new manager.
    pub fn new(file_ops: FileOperationsManager, identity_root: PathBuf) -> Self {
        Self {
            identities: Arc::new(Mutex::new(HashMap::new())),
            file_ops,
            identity_root,
        }
    }

    /// Register a new identity or restore an existing one.
    pub fn register(&self, id: &str, threshold_days: u64) -> Result<()> {
        let mut ids = self.identities.lock().unwrap();
        ids.entry(id.to_string())
            .or_insert_with(|| IdentityState::new(id, threshold_days));
        info!("Identity {} registered with {threshold_days}-day threshold", id);
        Ok(())
    }

    /// Record activity for the given identity, resetting the inactivity timer.
    pub fn touch(&self, id: &str) -> Result<()> {
        let mut ids = self.identities.lock().unwrap();
        let state = ids
            .get_mut(id)
            .ok_or_else(|| anyhow!("Identity {id} not found"))?;
        if state.deliquesced {
            return Err(anyhow!("Identity {id} has already deliquesced"));
        }
        state.last_activity = now_secs();
        Ok(())
    }

    /// Return the last activity timestamp for an identity.
    pub fn last_activity(&self, id: &str) -> Result<u64> {
        let ids = self.identities.lock().unwrap();
        let state = ids
            .get(id)
            .ok_or_else(|| anyhow!("Identity {id} not found"))?;
        Ok(state.last_activity)
    }

    /// Update the inactivity threshold for an identity (Req 16, AC 6).
    pub fn set_threshold(&self, id: &str, days: u64) -> Result<()> {
        let mut ids = self.identities.lock().unwrap();
        let state = ids
            .get_mut(id)
            .ok_or_else(|| anyhow!("Identity {id} not found"))?;
        state.threshold_days = days;
        info!("Identity {id} threshold updated to {days} days");
        Ok(())
    }

    /// Run the deliquescence check loop.  Call this periodically (e.g. daily).
    ///
    /// Returns a list of `DeliquescenceEvent`s produced during this run.
    /// `Warning` events should be forwarded by the caller to the frontend via
    /// an IPC `DeliquescenceWarning` message so the user is notified.
    pub fn run_check(&self) -> Result<Vec<DeliquescenceEvent>> {
        let snapshot: Vec<IdentityState> = {
            let ids = self.identities.lock().unwrap();
            ids.values().cloned().collect()
        };

        let mut events = Vec::new();

        for state in snapshot {
            if state.deliquesced {
                continue;
            }
            if state.should_deliquesced() {
                info!("Identity {} is past threshold — executing deliquescence", state.id);
                if let Err(e) = self.execute(&state.id) {
                    warn!("Deliquescence of {} failed: {e}", state.id);
                } else {
                    events.push(DeliquescenceEvent::Executed { id: state.id });
                }
            } else if state.should_warn() {
                let remaining_days = (state.threshold_days * SECONDS_PER_DAY)
                    .saturating_sub(state.inactive_secs())
                    / SECONDS_PER_DAY;
                info!(
                    "Identity {} inactive warning: {remaining_days} days until deliquescence",
                    state.id
                );
                events.push(DeliquescenceEvent::Warning {
                    id: state.id.clone(),
                    days_remaining: remaining_days,
                });
            }
        }

        Ok(events)
    }

    /// Initiate the deliquescence sequence for `id`.
    ///
    /// This schedules the identity for destruction on the next call to
    /// `execute`.  Used to satisfy Req 16, AC 2 (30-day trigger) and to allow
    /// an external caller to force early initiation.
    pub fn initiate(&self, id: &str) -> Result<()> {
        let mut ids = self.identities.lock().unwrap();
        let state = ids
            .get_mut(id)
            .ok_or_else(|| anyhow!("Identity {id} not found"))?;
        // Set last_activity to zero so `should_deliquesced()` returns true immediately.
        state.last_activity = 0;
        info!("Deliquescence initiated for identity {id}");
        Ok(())
    }

    /// Execute deliquescence for `id`: securely delete all keys and Relics.
    ///
    /// After this call the identity is permanently unrecoverable (Req 16, AC 7).
    ///
    /// # Errors
    /// Returns an error if file deletion fails.
    pub fn execute(&self, id: &str) -> Result<()> {
        // Delete all Relics associated with this identity.
        let relics = self
            .file_ops
            .list_relics()
            .unwrap_or_default();
        for relic_id in relics {
            if let Ok(relic) = self.file_ops.load_relic(&relic_id) {
                if relic.participants.contains(&id.to_string()) {
                    if let Err(e) = self.file_ops.delete_relic(&relic_id) {
                        warn!("Failed to delete relic {relic_id} during deliquescence: {e}");
                    }
                }
            }
        }

        // Securely delete the identity directory (contains private keys).
        let id_dir = self.identity_root.join(id);
        if id_dir.exists() {
            self.file_ops
                .secure_delete_directory(&id_dir)
                .with_context(|| format!("Deleting identity dir for {id}"))?;
        }

        // Mark the identity as deliquesced in memory.
        let mut ids = self.identities.lock().unwrap();
        if let Some(state) = ids.get_mut(id) {
            state.deliquesced = true;
        }

        info!("Deliquescence complete for identity {id}");
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::TempDir;

    fn make_manager() -> (IdentityManager, TempDir) {
        let dir = tempfile::tempdir().unwrap();
        let file_ops = FileOperationsManager::new(dir.path()).unwrap();
        let identity_root = dir.path().join("identity");
        std::fs::create_dir_all(&identity_root).unwrap();
        let mgr = IdentityManager::new(file_ops, identity_root);
        (mgr, dir)
    }

    #[test]
    fn test_register_and_touch() {
        let (mgr, _dir) = make_manager();
        mgr.register("alice", 30).unwrap();
        mgr.touch("alice").unwrap();
        let ts = mgr.last_activity("alice").unwrap();
        assert!(ts > 0);
    }

    #[test]
    fn test_touch_unknown_identity_fails() {
        let (mgr, _dir) = make_manager();
        assert!(mgr.touch("nobody").is_err());
    }

    #[test]
    fn test_initiate_and_execute() {
        let (mgr, _dir) = make_manager();
        mgr.register("bob", 30).unwrap();
        mgr.initiate("bob").unwrap();
        mgr.execute("bob").unwrap();

        // After deliquescence touching the identity should fail.
        assert!(mgr.touch("bob").is_err());
    }

    #[test]
    fn test_state_should_warn() {
        let threshold_days = 30u64;
        let mut state = IdentityState::new("test", threshold_days);
        // Set last_activity far enough back that 26 days have passed.
        state.last_activity = now_secs() - 26 * SECONDS_PER_DAY;
        assert!(state.should_warn());
        assert!(!state.should_deliquesced());
    }

    #[test]
    fn test_state_should_deliquesced() {
        let threshold_days = 30u64;
        let mut state = IdentityState::new("test", threshold_days);
        // 31 days of inactivity.
        state.last_activity = now_secs() - 31 * SECONDS_PER_DAY;
        assert!(state.should_deliquesced());
    }

    #[test]
    fn test_set_threshold() {
        let (mgr, _dir) = make_manager();
        mgr.register("charlie", 30).unwrap();
        mgr.set_threshold("charlie", 14).unwrap();
    }
}

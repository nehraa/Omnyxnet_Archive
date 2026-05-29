// main.rs — OmnyxNet Backend Core entry point
//
// Starts the Cap'n Proto IPC server and runs the deliquescence monitor.

use std::{path::PathBuf, sync::Arc};

use anyhow::Result;
use tokio::time::{self, Duration};
use tracing::{error, info};
use tracing_subscriber::EnvFilter;

use omnyxnet_backend::{
    entropy::verify_no_persistent_storage,
    file_ops::FileOperationsManager,
    ghost::GhostMemoryManager,
    identity::{DeliquescenceEvent, IdentityManager},
    ipc::{BackendState, IpcServer},
};

const DEFAULT_SOCKET_PATH: &str = "/tmp/omnyxnet_backend.sock";
const DEFAULT_DATA_DIR: &str = "/var/lib/omnyxnet";
const DELIQUESCENCE_CHECK_INTERVAL_HOURS: u64 = 24;

#[tokio::main]
async fn main() -> Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(EnvFilter::from_default_env().add_directive("info".parse().unwrap()))
        .init();

    let socket_path = std::env::var("BACKEND_SOCKET_PATH")
        .unwrap_or_else(|_| DEFAULT_SOCKET_PATH.to_string());

    let data_dir = std::env::var("BACKEND_DATA_DIR")
        .unwrap_or_else(|_| DEFAULT_DATA_DIR.to_string());
    let data_dir = PathBuf::from(&data_dir);

    // Verify startup preconditions (Requirement 1, AC 7).
    if let Err(e) = verify_no_persistent_storage() {
        error!("Persistent storage check failed: {e}");
        std::process::exit(1);
    }

    // Initialise core components.
    let ghost = GhostMemoryManager::new();
    let file_ops = FileOperationsManager::new(&data_dir)?;
    let identity_root = data_dir.join("identity");
    std::fs::create_dir_all(&identity_root)?;
    let identity = IdentityManager::new(
        FileOperationsManager::new(&data_dir)?,
        identity_root,
    );

    let state = Arc::new(BackendState::new(ghost, file_ops, identity));

    // Spawn deliquescence monitor.
    let state_clone = Arc::clone(&state);
    tokio::spawn(async move {
        let mut interval = time::interval(Duration::from_secs(
            DELIQUESCENCE_CHECK_INTERVAL_HOURS * 3600,
        ));
        loop {
            interval.tick().await;
            match state_clone.identity.lock().await.run_check() {
                Ok(events) => {
                    for event in &events {
                        match event {
                            DeliquescenceEvent::Warning { id, days_remaining } => {
                                info!(
                                    "Deliquescence warning for identity {id}: \
                                     {days_remaining} days remaining — forward to frontend via IPC"
                                );
                            }
                            DeliquescenceEvent::Executed { id } => {
                                info!("Deliquescence executed for identity {id}");
                            }
                        }
                    }
                }
                Err(e) => {
                    error!("Deliquescence check error: {e}");
                }
            }
        }
    });

    // Start IPC server (blocks until shutdown).
    let server = IpcServer::new(&socket_path, state);
    server.run().await
}

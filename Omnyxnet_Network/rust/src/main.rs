// OmnyxNet Core - Main entry point
// Coordinates all backend modules and starts IPC server

use anyhow::Result;
use std::net::SocketAddr;
use std::path::PathBuf;
use std::sync::Arc;
use tracing_subscriber::{layer::SubscriberExt, util::SubscriberInitExt};

use omnyxnet_core::{
    GhostMemoryManager,
    EncryptionEngine,
    FileOperationsManager,
    EntropyCollector,
    SharedMemoryManager,
    IPCServer,
    BackendCoreImpl,
    WebSocketBridge,
};

#[tokio::main]
async fn main() -> Result<()> {
    // Initialize logging
    tracing_subscriber::registry()
        .with(
            tracing_subscriber::EnvFilter::try_from_default_env()
                .unwrap_or_else(|_| "omnyxnet_core=info".into()),
        )
        .with(tracing_subscriber::fmt::layer())
        .init();
    
    tracing::info!("Starting OmnyxNet Core Backend");
    
    // Get base directory from environment or use default
    let base_dir = std::env::var("OMNYXNET_DATA_DIR")
        .unwrap_or_else(|_| {
            let home = std::env::var("HOME").unwrap_or_else(|_| ".".to_string());
            format!("{}/.omnyxnet", home)
        });
    let base_path = PathBuf::from(base_dir);
    
    tracing::info!("Data directory: {:?}", base_path);
    
    // Create base directory
    std::fs::create_dir_all(&base_path)?;
    
    // Initialize all modules
    tracing::info!("Initializing Ghost Protocol memory manager...");
    let ghost_manager = Arc::new(GhostMemoryManager::new());
    
    tracing::info!("Initializing encryption engine...");
    let encryption_engine = Arc::new(EncryptionEngine::new());
    
    tracing::info!("Initializing file operations manager...");
    let file_ops = Arc::new(FileOperationsManager::new(&base_path)?);
    
    tracing::info!("Initializing entropy collector...");
    let entropy_collector = Arc::new(EntropyCollector::new());
    
    tracing::info!("Initializing shared memory manager...");
    let shared_mem_path = base_path.join("shared_mem");
    let shared_mem = Arc::new(SharedMemoryManager::new(shared_mem_path)?);
    
    // Get IPC server address from environment or use default
    let ipc_addr = std::env::var("OMNYXNET_IPC_ADDR")
        .unwrap_or_else(|_| "127.0.0.1:9000".to_string());
    let addr: SocketAddr = ipc_addr.parse()?;
    
    // Get WebSocket bridge address from environment or use default
    let ws_addr = std::env::var("OMNYXNET_WS_ADDR")
        .unwrap_or_else(|_| "127.0.0.1:8080".to_string());
    let ws_socket_addr: SocketAddr = ws_addr.parse()?;
    
    // Create backend core implementation
    let backend_core = Arc::new(BackendCoreImpl::new(
        ghost_manager.clone(),
        encryption_engine.clone(),
        file_ops.clone(),
        entropy_collector.clone(),
        shared_mem.clone(),
    ));
    
    // Create IPC server
    tracing::info!("Creating IPC server...");
    let mut ipc_server = IPCServer::new(
        addr,
        ghost_manager.clone(),
        encryption_engine.clone(),
        file_ops.clone(),
        entropy_collector.clone(),
        shared_mem.clone(),
    );
    
    // Create WebSocket bridge
    tracing::info!("Creating WebSocket bridge...");
    let ws_bridge = Arc::new(WebSocketBridge::new(ws_socket_addr, backend_core.clone()));
    
    // Set WebSocket bridge in IPC server so Go can send messages to frontend
    ipc_server.set_ws_bridge(ws_bridge.clone());
    
    let ws_bridge_clone = ws_bridge.clone();
    
    // Start WebSocket bridge in background
    let ws_handle = tokio::spawn(async move {
        if let Err(e) = ws_bridge_clone.start().await {
            tracing::error!("WebSocket bridge error: {}", e);
        }
    });
    
    // Start IPC server
    tracing::info!("Starting IPC server on {}...", addr);
    tracing::info!("Starting WebSocket bridge on {}...", ws_socket_addr);
    tracing::info!("OmnyxNet Core Backend ready");
    tracing::info!("Waiting for connections from:");
    tracing::info!("  - Frontend (Next.js) via WebSocket on {}", ws_socket_addr);
    tracing::info!("  - Go Networking Layer via IPC on {}", addr);
    tracing::info!("  - Python ML Layer via IPC on {}", addr);
    
    // Run both servers
    tokio::select! {
        result = ipc_server.start() => {
            if let Err(e) = result {
                tracing::error!("IPC server error: {}", e);
            }
        }
        _ = ws_handle => {
            tracing::info!("WebSocket bridge stopped");
        }
    }
    
    Ok(())
}

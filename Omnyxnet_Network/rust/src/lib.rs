// OmnyxNet Core - Rust Backend
// Provides Ghost Protocol, encryption, file operations, and IPC coordination

pub mod ghost_protocol;
pub mod encryption;
pub mod file_ops;
pub mod entropy;
pub mod shared_mem;
pub mod ipc_server;
pub mod websocket_bridge;
pub mod compression;

pub use ghost_protocol::GhostMemoryManager;
pub use encryption::{EncryptionEngine, EncryptionMode};
pub use file_ops::FileOperationsManager;
pub use entropy::EntropyCollector;
pub use shared_mem::SharedMemoryManager;
pub use ipc_server::{IPCServer, BackendCoreImpl};
pub use websocket_bridge::WebSocketBridge;
pub use compression::CompressionEngine;

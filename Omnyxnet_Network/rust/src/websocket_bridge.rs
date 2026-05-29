// WebSocket Bridge - Connects frontend to backend via WebSocket
// Converts WebSocket messages to Cap'n Proto and forwards to appropriate modules

use anyhow::Result;
use std::net::SocketAddr;
use std::sync::Arc;
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{mpsc, Mutex};
use futures::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;

use crate::ghost_protocol::GhostMemoryManager;
use crate::encryption::{EncryptionEngine, EncryptionMode};
use crate::ipc_server::BackendCoreImpl;

// Store connected clients
type ClientId = String;
type ClientSender = mpsc::UnboundedSender<BackendMessage>;

#[derive(Debug, Serialize, Deserialize)]
#[serde(tag = "type")]
pub enum FrontendMessage {
    SendMessage {
        content: String,
        recipient_id: String,
        encryption_mode: String,
    },
    GetMetrics,
    GetPeers,
    SetEncryptionMode {
        mode: String,
    },
    AllocateBuffer {
        size: u64,
    },
    FreeBuffer {
        buffer_id: u64,
    },
}

#[derive(Debug, Serialize, Deserialize, Clone)]
#[serde(tag = "type")]
pub enum BackendMessage {
    MessageReceived {
        id: String,
        sender_id: String,
        sender_name: String,
        content: String,
        timestamp: u64,
        encryption_level: String,
    },
    MetricsUpdate {
        active_peers: u32,
        total_power: f32,
        active_sessions: u32,
        encryption_level: String,
        ram_usage: f32,
        throughput: f32,
    },
    PeerList {
        peers: Vec<PeerInfo>,
    },
    BufferAllocated {
        buffer_id: u64,
    },
    TerrainUpdate {
        data: TerrainData,
    },
    Error {
        message: String,
    },
    Success {
        message: String,
    },
}

#[derive(Debug, Serialize, Deserialize, Clone)]
pub struct TerrainData {
    pub vertices: Vec<f32>,
    pub colors: Vec<f32>,
    pub sentiment: f64,
    pub timestamp: f64,
    pub resolution: u32,
    pub vertex_count: usize,
}

#[derive(Debug, Serialize, Deserialize, Clone)]
pub struct PeerInfo {
    pub id: String,
    pub connected: bool,
    pub latency: u32,
    pub throughput: u64,
}

pub struct WebSocketBridge {
    addr: SocketAddr,
    backend_core: Arc<BackendCoreImpl>,
    clients: Arc<Mutex<HashMap<ClientId, ClientSender>>>,
}

impl WebSocketBridge {
    pub fn new(addr: SocketAddr, backend_core: Arc<BackendCoreImpl>) -> Self {
        WebSocketBridge {
            addr,
            backend_core,
            clients: Arc::new(Mutex::new(HashMap::new())),
        }
    }
    
    pub async fn broadcast(&self, message: BackendMessage) {
        let clients = self.clients.lock().await;
        for (_, sender) in clients.iter() {
            let _ = sender.send(message.clone());
        }
    }
    
    pub async fn start(&self) -> Result<()> {
        tracing::info!("Starting WebSocket bridge on {}", self.addr);
        
        let listener = TcpListener::bind(self.addr).await?;
        tracing::info!("WebSocket bridge listening on {}", self.addr);
        
        loop {
            let (stream, client_addr) = listener.accept().await?;
            tracing::info!("New WebSocket connection from {}", client_addr);
            
            let backend_core = self.backend_core.clone();
            let clients = self.clients.clone();
            let client_id = format!("{}", client_addr);
            
            tokio::spawn(async move {
                if let Err(e) = Self::handle_connection(stream, backend_core, clients, client_id).await {
                    tracing::error!("WebSocket connection error: {}", e);
                }
            });
        }
    }
    
    async fn handle_connection(
        stream: TcpStream,
        backend_core: Arc<BackendCoreImpl>,
        clients: Arc<Mutex<HashMap<ClientId, ClientSender>>>,
        client_id: ClientId,
    ) -> Result<()> {
        // For now, use a simple JSON-over-TCP protocol
        // In production, use tokio-tungstenite for proper WebSocket
        
        let (tx, mut rx) = mpsc::unbounded_channel::<BackendMessage>();
        
        // Register client
        {
            let mut clients_lock = clients.lock().await;
            clients_lock.insert(client_id.clone(), tx);
        }
        
        // Split stream
        let (mut reader, mut writer) = stream.into_split();
        
        // Spawn reader task
        let backend_core_clone = backend_core.clone();
        let client_id_clone = client_id.clone();
        tokio::spawn(async move {
            let mut buffer = vec![0u8; 8192];
            
            loop {
                match reader.try_read(&mut buffer) {
                    Ok(0) => break, // Connection closed
                    Ok(n) => {
                        if let Ok(msg_str) = std::str::from_utf8(&buffer[..n]) {
                            if let Ok(msg) = serde_json::from_str::<FrontendMessage>(msg_str) {
                                if let Err(e) = Self::handle_frontend_message(
                                    msg,
                                    backend_core_clone.clone(),
                                ).await {
                                    tracing::error!("Error handling message: {}", e);
                                }
                            }
                        }
                    }
                    Err(ref e) if e.kind() == std::io::ErrorKind::WouldBlock => {
                        tokio::time::sleep(tokio::time::Duration::from_millis(10)).await;
                    }
                    Err(e) => {
                        tracing::error!("Read error: {}", e);
                        break;
                    }
                }
            }
        });
        
        // Spawn writer task
        tokio::spawn(async move {
            while let Some(msg) = rx.recv().await {
                if let Ok(json) = serde_json::to_string(&msg) {
                    let data = format!("{}\n", json);
                    if let Err(e) = writer.try_write(data.as_bytes()) {
                        tracing::error!("Write error: {}", e);
                        break;
                    }
                }
            }
            
            // Unregister client
            let mut clients_lock = clients.lock().await;
            clients_lock.remove(&client_id);
        });
        
        Ok(())
    }
    
    async fn handle_frontend_message(
        msg: FrontendMessage,
        backend_core: Arc<BackendCoreImpl>,
    ) -> Result<()> {
        match msg {
            FrontendMessage::SendMessage { content, recipient_id, encryption_mode } => {
                tracing::info!("Frontend sending message to {}: {}", recipient_id, content);
                
                // Parse encryption mode
                let mode = match encryption_mode.as_str() {
                    "fortress" => EncryptionMode::Fortress,
                    "warrior" => EncryptionMode::Warrior,
                    _ => EncryptionMode::Berserker,
                };
                
                // Encrypt message
                let (encrypted, success, error) = backend_core.encrypt_data(content.as_bytes(), mode)?;
                
                if success {
                    // TODO: Send to Go networking layer via IPC
                    tracing::info!("Message encrypted ({} bytes)", encrypted.len());
                } else {
                    tracing::error!("Encryption failed: {}", error);
                }
            }
            
            FrontendMessage::GetMetrics => {
                // Metrics are pushed from Go layer
            }
            
            FrontendMessage::GetPeers => {
                // Peers are pushed from Go layer
            }
            
            FrontendMessage::SetEncryptionMode { mode } => {
                let encryption_mode = match mode.as_str() {
                    "fortress" => EncryptionMode::Fortress,
                    "warrior" => EncryptionMode::Warrior,
                    _ => EncryptionMode::Berserker,
                };
                
                let (success, error) = backend_core.set_encryption_mode(encryption_mode)?;
                
                if !success {
                    tracing::error!("Failed to set encryption mode: {}", error);
                }
            }
            
            FrontendMessage::AllocateBuffer { size } => {
                let (buffer_id, success, error) = backend_core.allocate_ghost_buffer(size)?;
                
                if !success {
                    tracing::error!("Failed to allocate buffer: {}", error);
                }
            }
            
            FrontendMessage::FreeBuffer { buffer_id } => {
                let (success, error) = backend_core.free_ghost_buffer(buffer_id)?;
                
                if !success {
                    tracing::error!("Failed to free buffer: {}", error);
                }
            }
        }
        
        Ok(())
    }
}

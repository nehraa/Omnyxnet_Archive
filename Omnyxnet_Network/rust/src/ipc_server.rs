use anyhow::{Result, anyhow};
use std::net::SocketAddr;
use std::sync::Arc;
use tokio::net::{TcpListener, TcpStream};
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use serde::{Deserialize, Serialize};
use std::collections::HashMap;

use crate::ghost_protocol::GhostMemoryManager;
use crate::encryption::{EncryptionEngine, EncryptionMode};
use crate::file_ops::{FileOperationsManager, RelicData};
use crate::entropy::{EntropyCollector, EntropySource};
use crate::shared_mem::SharedMemoryManager;
use crate::websocket_bridge::{WebSocketBridge, BackendMessage};

#[derive(Debug, Serialize, Deserialize)]
struct Request {
    id: u64,
    method: String,
    params: HashMap<String, serde_json::Value>,
}

#[derive(Debug, Serialize, Deserialize)]
struct Response {
    id: u64,
    success: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    result: Option<HashMap<String, serde_json::Value>>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

pub struct BackendCoreImpl {
    ghost_manager: Arc<GhostMemoryManager>,
    encryption_engine: Arc<EncryptionEngine>,
    file_ops: Arc<FileOperationsManager>,
    entropy_collector: Arc<EntropyCollector>,
    shared_mem: Arc<SharedMemoryManager>,
}

impl BackendCoreImpl {
    pub fn new(
        ghost_manager: Arc<GhostMemoryManager>,
        encryption_engine: Arc<EncryptionEngine>,
        file_ops: Arc<FileOperationsManager>,
        entropy_collector: Arc<EntropyCollector>,
        shared_mem: Arc<SharedMemoryManager>,
    ) -> Self {
        BackendCoreImpl {
            ghost_manager,
            encryption_engine,
            file_ops,
            entropy_collector,
            shared_mem,
        }
    }
    
    async fn handle_request(&self, req: Request) -> Response {
        match req.method.as_str() {
            "encrypt_data" => self.handle_encrypt(req.id, &req.params).await,
            "decrypt_data" => self.handle_decrypt(req.id, &req.params).await,
            "allocate_ghost_buffer" => self.handle_allocate(req.id, &req.params).await,
            "free_ghost_buffer" => self.handle_free(req.id, &req.params).await,
            "get_buffer_address" => self.handle_get_address(req.id, &req.params).await,
            "generate_key" => self.handle_generate_key(req.id, &req.params).await,
            "set_encryption_mode" => self.handle_set_mode(req.id, &req.params).await,
            _ => Response {
                id: req.id,
                success: false,
                result: None,
                error: Some(format!("Unknown method: {}", req.method)),
            },
        }
    }
    
    async fn handle_encrypt(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let data = match params.get("data").and_then(|v| v.as_str()) {
            Some(d) => d.as_bytes(),
            None => return Response {
                id,
                success: false,
                result: None,
                error: Some("Missing 'data' parameter".to_string()),
            },
        };
        
        let mode_str = params.get("mode").and_then(|v| v.as_str()).unwrap_or("berserker");
        let mode = match mode_str {
            "fortress" => EncryptionMode::Fortress,
            "warrior" => EncryptionMode::Warrior,
            _ => EncryptionMode::Berserker,
        };
        
        match self.encryption_engine.encrypt(data, mode) {
            Ok(encrypted) => {
                let mut result = HashMap::new();
                result.insert("encrypted".to_string(), serde_json::Value::String(
                    base64::encode(&encrypted)
                ));
                Response {
                    id,
                    success: true,
                    result: Some(result),
                    error: None,
                }
            }
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_decrypt(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let data_str = match params.get("data").and_then(|v| v.as_str()) {
            Some(d) => d,
            None => return Response {
                id,
                success: false,
                result: None,
                error: Some("Missing 'data' parameter".to_string()),
            },
        };
        
        let data = match base64::decode(data_str) {
            Ok(d) => d,
            Err(e) => return Response {
                id,
                success: false,
                result: None,
                error: Some(format!("Invalid base64: {}", e)),
            },
        };
        
        let mode_str = params.get("mode").and_then(|v| v.as_str()).unwrap_or("berserker");
        let mode = match mode_str {
            "fortress" => EncryptionMode::Fortress,
            "warrior" => EncryptionMode::Warrior,
            _ => EncryptionMode::Berserker,
        };
        
        match self.encryption_engine.decrypt(&data, mode) {
            Ok(decrypted) => {
                let mut result = HashMap::new();
                result.insert("decrypted".to_string(), serde_json::Value::String(
                    String::from_utf8_lossy(&decrypted).to_string()
                ));
                Response {
                    id,
                    success: true,
                    result: Some(result),
                    error: None,
                }
            }
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_allocate(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let size = match params.get("size").and_then(|v| v.as_u64()) {
            Some(s) => s as usize,
            None => return Response {
                id,
                success: false,
                result: None,
                error: Some("Missing 'size' parameter".to_string()),
            },
        };
        
        match self.ghost_manager.allocate(size) {
            Ok(buffer_id) => {
                let mut result = HashMap::new();
                result.insert("buffer_id".to_string(), serde_json::Value::Number(buffer_id.into()));
                Response {
                    id,
                    success: true,
                    result: Some(result),
                    error: None,
                }
            }
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_free(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let buffer_id = match params.get("buffer_id").and_then(|v| v.as_u64()) {
            Some(b) => b,
            None => return Response {
                id,
                success: false,
                result: None,
                error: Some("Missing 'buffer_id' parameter".to_string()),
            },
        };
        
        match self.ghost_manager.free(buffer_id) {
            Ok(_) => Response {
                id,
                success: true,
                result: Some(HashMap::new()),
                error: None,
            },
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_get_address(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let buffer_id = match params.get("buffer_id").and_then(|v| v.as_u64()) {
            Some(b) => b,
            None => return Response {
                id,
                success: false,
                result: None,
                error: Some("Missing 'buffer_id' parameter".to_string()),
            },
        };
        
        match self.ghost_manager.get_buffer_address(buffer_id) {
            Ok(address) => {
                let mut result = HashMap::new();
                result.insert("address".to_string(), serde_json::Value::Number(address.into()));
                Response {
                    id,
                    success: true,
                    result: Some(result),
                    error: None,
                }
            }
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_generate_key(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let mode_str = params.get("mode").and_then(|v| v.as_str()).unwrap_or("warrior");
        let mode = match mode_str {
            "fortress" => EncryptionMode::Fortress,
            "warrior" => EncryptionMode::Warrior,
            _ => EncryptionMode::Berserker,
        };
        
        match self.encryption_engine.generate_key(mode) {
            Ok(key) => {
                let mut result = HashMap::new();
                result.insert("key".to_string(), serde_json::Value::String(base64::encode(&key)));
                Response {
                    id,
                    success: true,
                    result: Some(result),
                    error: None,
                }
            }
            Err(e) => Response {
                id,
                success: false,
                result: None,
                error: Some(e.to_string()),
            },
        }
    }
    
    async fn handle_set_mode(&self, id: u64, params: &HashMap<String, serde_json::Value>) -> Response {
        let mode_str = params.get("mode").and_then(|v| v.as_str()).unwrap_or("berserker");
        let mode = match mode_str {
            "fortress" => EncryptionMode::Fortress,
            "warrior" => EncryptionMode::Warrior,
            _ => EncryptionMode::Berserker,
        };
        
        self.encryption_engine.set_mode(mode);
        Response {
            id,
            success: true,
            result: Some(HashMap::new()),
            error: None,
        }
    }
    
    // Public methods for WebSocket bridge
    pub fn allocate_ghost_buffer(&self, size: u64) -> Result<(u64, bool, String)> {
        match self.ghost_manager.allocate(size as usize) {
            Ok(buffer_id) => Ok((buffer_id, true, String::new())),
            Err(e) => Ok((0, false, e.to_string())),
        }
    }
    
    pub fn free_ghost_buffer(&self, buffer_id: u64) -> Result<(bool, String)> {
        match self.ghost_manager.free(buffer_id) {
            Ok(_) => Ok((true, String::new())),
            Err(e) => Ok((false, e.to_string())),
        }
    }
    
    pub fn encrypt_data(&self, data: &[u8], mode: EncryptionMode) -> Result<(Vec<u8>, bool, String)> {
        match self.encryption_engine.encrypt(data, mode) {
            Ok(encrypted) => Ok((encrypted, true, String::new())),
            Err(e) => Ok((Vec::new(), false, e.to_string())),
        }
    }
    
    pub fn decrypt_data(&self, data: &[u8], mode: EncryptionMode) -> Result<(Vec<u8>, bool, String)> {
        match self.encryption_engine.decrypt(data, mode) {
            Ok(decrypted) => Ok((decrypted, true, String::new())),
            Err(e) => Ok((Vec::new(), false, e.to_string())),
        }
    }
    
    pub fn set_encryption_mode(&self, mode: EncryptionMode) -> Result<(bool, String)> {
        self.encryption_engine.set_mode(mode);
        Ok((true, String::new()))
    }
}

pub struct IPCServer {
    addr: SocketAddr,
    backend_core: Arc<BackendCoreImpl>,
    ws_bridge: Option<Arc<WebSocketBridge>>,
}

impl IPCServer {
    pub fn new(
        addr: SocketAddr,
        ghost_manager: Arc<GhostMemoryManager>,
        encryption_engine: Arc<EncryptionEngine>,
        file_ops: Arc<FileOperationsManager>,
        entropy_collector: Arc<EntropyCollector>,
        shared_mem: Arc<SharedMemoryManager>,
    ) -> Self {
        let backend_core = Arc::new(BackendCoreImpl::new(
            ghost_manager,
            encryption_engine,
            file_ops,
            entropy_collector,
            shared_mem,
        ));
        
        IPCServer {
            addr,
            backend_core,
            ws_bridge: None,
        }
    }
    
    pub fn set_ws_bridge(&mut self, ws_bridge: Arc<WebSocketBridge>) {
        self.ws_bridge = Some(ws_bridge);
    }
    
    pub async fn start(&self) -> Result<()> {
        tracing::info!("Starting IPC server on {}", self.addr);
        
        let listener = TcpListener::bind(self.addr).await?;
        tracing::info!("IPC server listening on {}", self.addr);
        
        loop {
            let (stream, client_addr) = listener.accept().await?;
            tracing::info!("New IPC connection from {}", client_addr);
            
            let backend_core = self.backend_core.clone();
            let ws_bridge = self.ws_bridge.clone();
            
            tokio::spawn(async move {
                if let Err(e) = Self::handle_connection(stream, backend_core, ws_bridge).await {
                    tracing::error!("IPC connection error: {}", e);
                }
            });
        }
    }
    
    async fn handle_connection(
        stream: TcpStream,
        backend_core: Arc<BackendCoreImpl>,
        ws_bridge: Option<Arc<WebSocketBridge>>,
    ) -> Result<()> {
        let (reader, mut writer) = stream.into_split();
        let mut reader = BufReader::new(reader);
        let mut line = String::new();
        
        loop {
            line.clear();
            let n = reader.read_line(&mut line).await?;
            if n == 0 {
                break; // Connection closed
            }
            
            // Parse request
            let req: Request = match serde_json::from_str(&line) {
                Ok(r) => r,
                Err(e) => {
                    tracing::error!("Failed to parse request: {}", e);
                    continue;
                }
            };
            
            // Handle request with WebSocket bridge access
            let resp = Self::handle_request_with_ws(req, &backend_core, &ws_bridge).await;
            
            // Send response
            let resp_json = serde_json::to_string(&resp)?;
            writer.write_all(resp_json.as_bytes()).await?;
            writer.write_all(b"\n").await?;
        }
        
        Ok(())
    }
    
    async fn handle_request_with_ws(
        req: Request,
        backend_core: &Arc<BackendCoreImpl>,
        ws_bridge: &Option<Arc<WebSocketBridge>>,
    ) -> Response {
        if req.method == "send_to_frontend" {
            return Self::handle_send_to_frontend_static(req.id, &req.params, ws_bridge).await;
        }
        
        backend_core.handle_request(req).await
    }
    
    async fn handle_send_to_frontend_static(
        id: u64,
        params: &HashMap<String, serde_json::Value>,
        ws_bridge: &Option<Arc<WebSocketBridge>>,
    ) -> Response {
        let message = params.get("message");
        
        if let Some(msg_value) = message {
            if let Some(ws) = ws_bridge {
                if let Ok(backend_msg) = serde_json::from_value::<BackendMessage>(msg_value.clone()) {
                    ws.broadcast(backend_msg).await;
                    
                    return Response {
                        id,
                        success: true,
                        result: Some(HashMap::new()),
                        error: None,
                    };
                }
            }
        }
        
        Response {
            id,
            success: false,
            result: None,
            error: Some("Failed to send to frontend".to_string()),
        }
    }
}

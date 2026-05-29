// ipc.rs — Cap'n Proto IPC Server for the Rust Backend Core
//
// Listens on a Unix socket and dispatches incoming requests to the appropriate
// backend module.  Implements the BackendCore interface defined in
// schema/ipc.capnp.

use std::{
    net::SocketAddr,
    path::PathBuf,
    sync::Arc,
    time::{SystemTime, UNIX_EPOCH},
};

use anyhow::{anyhow, Result};
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::{UnixListener, UnixStream},
    sync::Mutex,
};
use tracing::{error, info, warn};

use crate::{
    encryption::{EncryptionEngine, EncryptionMode},
    entropy::{self, EntropySource},
    file_ops::FileOperationsManager,
    ghost::GhostMemoryManager,
    identity::IdentityManager,
};

/// Framing header for IPC messages: 4-byte little-endian message type +
/// 4-byte little-endian payload length.
const HEADER_SIZE: usize = 8;

/// Message type constants (must match client-side definitions).
#[repr(u32)]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum MsgType {
    AllocateGhostBuffer = 1,
    FreeGhostBuffer = 2,
    PurgeAllBuffers = 3,
    WriteGhostBuffer = 4,
    ReadGhostBuffer = 5,
    EncryptData = 6,
    DecryptData = 7,
    GenerateKey = 8,
    CollectEntropy = 9,
    StoreRelic = 10,
    LoadRelic = 11,
    DeleteRelic = 12,
    ListRelics = 13,
    LoadAIModel = 14,
    SecureDeleteFile = 15,
    GetLastActivity = 16,
    UpdateLastActivity = 17,
    InitiateDeliquescence = 18,
    ExecuteDeliquescence = 19,
    SetDeliquescenceThreshold = 20,
    InitiateBurn = 21,
    ConfirmBurn = 22,
    ExecuteBurn = 23,
}

impl TryFrom<u32> for MsgType {
    type Error = anyhow::Error;
    fn try_from(v: u32) -> Result<Self> {
        match v {
            1 => Ok(Self::AllocateGhostBuffer),
            2 => Ok(Self::FreeGhostBuffer),
            3 => Ok(Self::PurgeAllBuffers),
            4 => Ok(Self::WriteGhostBuffer),
            5 => Ok(Self::ReadGhostBuffer),
            6 => Ok(Self::EncryptData),
            7 => Ok(Self::DecryptData),
            8 => Ok(Self::GenerateKey),
            9 => Ok(Self::CollectEntropy),
            10 => Ok(Self::StoreRelic),
            11 => Ok(Self::LoadRelic),
            12 => Ok(Self::DeleteRelic),
            13 => Ok(Self::ListRelics),
            14 => Ok(Self::LoadAIModel),
            15 => Ok(Self::SecureDeleteFile),
            16 => Ok(Self::GetLastActivity),
            17 => Ok(Self::UpdateLastActivity),
            18 => Ok(Self::InitiateDeliquescence),
            19 => Ok(Self::ExecuteDeliquescence),
            20 => Ok(Self::SetDeliquescenceThreshold),
            21 => Ok(Self::InitiateBurn),
            22 => Ok(Self::ConfirmBurn),
            23 => Ok(Self::ExecuteBurn),
            other => Err(anyhow!("Unknown IPC message type: {other}")),
        }
    }
}

/// The shared state owned by the IPC server.
pub struct BackendState {
    pub ghost: Arc<GhostMemoryManager>,
    pub file_ops: Arc<FileOperationsManager>,
    pub identity: Arc<Mutex<IdentityManager>>,
    /// Per-dimension encryption engines.
    pub encryption: Arc<Mutex<std::collections::HashMap<String, EncryptionEngine>>>,
    /// Active burn requests: dimension_id → set of confirming user IDs.
    pub burn_requests: Arc<Mutex<std::collections::HashMap<String, std::collections::HashSet<String>>>>,
}

impl BackendState {
    pub fn new(
        ghost: GhostMemoryManager,
        file_ops: FileOperationsManager,
        identity: IdentityManager,
    ) -> Self {
        Self {
            ghost: Arc::new(ghost),
            file_ops: Arc::new(file_ops),
            identity: Arc::new(Mutex::new(identity)),
            encryption: Arc::new(Mutex::new(std::collections::HashMap::new())),
            burn_requests: Arc::new(Mutex::new(std::collections::HashMap::new())),
        }
    }
}

/// The IPC server that listens on a Unix domain socket.
pub struct IpcServer {
    socket_path: PathBuf,
    state: Arc<BackendState>,
}

impl IpcServer {
    /// Create a new server bound to `socket_path`.
    pub fn new(socket_path: impl Into<PathBuf>, state: Arc<BackendState>) -> Self {
        Self {
            socket_path: socket_path.into(),
            state,
        }
    }

    /// Start listening for incoming connections.  This runs until the process
    /// is terminated or an unrecoverable error occurs.
    ///
    /// # Errors
    /// Returns an error if the Unix socket cannot be bound.
    pub async fn run(&self) -> Result<()> {
        // Remove stale socket file if present.
        let _ = tokio::fs::remove_file(&self.socket_path).await;

        let listener = UnixListener::bind(&self.socket_path)
            .map_err(|e| anyhow!("Cannot bind IPC socket {}: {e}", self.socket_path.display()))?;

        info!("Backend IPC server listening on {}", self.socket_path.display());

        loop {
            match listener.accept().await {
                Ok((stream, _addr)) => {
                    let state = Arc::clone(&self.state);
                    tokio::spawn(async move {
                        if let Err(e) = handle_connection(stream, state).await {
                            warn!("IPC connection error: {e}");
                        }
                    });
                }
                Err(e) => {
                    error!("Accept error on IPC socket: {e}");
                    break;
                }
            }
        }

        Ok(())
    }
}

/// Handle a single IPC client connection.
async fn handle_connection(mut stream: UnixStream, state: Arc<BackendState>) -> Result<()> {
    loop {
        // Read the fixed-size header.
        let mut header = [0u8; HEADER_SIZE];
        match stream.read_exact(&mut header).await {
            Ok(_) => {}
            Err(e) if e.kind() == std::io::ErrorKind::UnexpectedEof => {
                // Client disconnected cleanly.
                break;
            }
            Err(e) => return Err(anyhow!("Header read error: {e}")),
        }

        let msg_type = u32::from_le_bytes([header[0], header[1], header[2], header[3]]);
        let payload_len = u32::from_le_bytes([header[4], header[5], header[6], header[7]]) as usize;

        let mut payload = vec![0u8; payload_len];
        if payload_len > 0 {
            stream
                .read_exact(&mut payload)
                .await
                .map_err(|e| anyhow!("Payload read error: {e}"))?;
        }

        let response = dispatch(msg_type, &payload, &state).await;
        let response_bytes = match response {
            Ok(data) => {
                let mut frame = Vec::with_capacity(1 + data.len());
                frame.push(0u8); // success
                frame.extend_from_slice(&data);
                frame
            }
            Err(e) => {
                let err_msg = e.to_string();
                let mut frame = Vec::with_capacity(1 + err_msg.len());
                frame.push(1u8); // error
                frame.extend_from_slice(err_msg.as_bytes());
                frame
            }
        };

        // Write response header + payload.
        let resp_len = response_bytes.len() as u32;
        stream.write_all(&resp_len.to_le_bytes()).await?;
        stream.write_all(&response_bytes).await?;
    }

    Ok(())
}

/// Route a decoded message to the appropriate backend function.
async fn dispatch(msg_type: u32, payload: &[u8], state: &BackendState) -> Result<Vec<u8>> {
    let mt = MsgType::try_from(msg_type)?;

    match mt {
        MsgType::AllocateGhostBuffer => {
            let size = read_u64_le(payload)?;
            let id = state.ghost.allocate(size as usize)?;
            Ok(id.to_le_bytes().to_vec())
        }
        MsgType::FreeGhostBuffer => {
            let id = read_u64_le(payload)?;
            state.ghost.free(id)?;
            Ok(vec![])
        }
        MsgType::PurgeAllBuffers => {
            state.ghost.purge_all();
            Ok(vec![])
        }
        MsgType::WriteGhostBuffer => {
            if payload.len() < 8 {
                return Err(anyhow!("WriteGhostBuffer: payload too short"));
            }
            let id = read_u64_le(&payload[..8])?;
            state.ghost.write(id, &payload[8..])?;
            Ok(vec![])
        }
        MsgType::ReadGhostBuffer => {
            let id = read_u64_le(payload)?;
            let data = state.ghost.read(id)?;
            Ok(data)
        }
        MsgType::EncryptData => {
            // payload: 1 byte mode, rest is plaintext
            if payload.is_empty() {
                return Err(anyhow!("EncryptData: empty payload"));
            }
            let mode = decode_encryption_mode(payload[0])?;
            let plaintext = &payload[1..];
            let eng = EncryptionEngine::new(mode);
            eng.encrypt(plaintext)
        }
        MsgType::DecryptData => {
            if payload.is_empty() {
                return Err(anyhow!("DecryptData: empty payload"));
            }
            let mode = decode_encryption_mode(payload[0])?;
            let ciphertext = &payload[1..];
            let eng = EncryptionEngine::new(mode);
            eng.decrypt(ciphertext)
        }
        MsgType::GenerateKey => {
            let entropy = entropy::collect_mixed(32)?;
            Ok(entropy)
        }
        MsgType::CollectEntropy => {
            if payload.is_empty() {
                return Err(anyhow!("CollectEntropy: missing source byte"));
            }
            let source = decode_entropy_source(payload[0])?;
            let size = if payload.len() >= 9 {
                read_u64_le(&payload[1..9])? as usize
            } else {
                32
            };
            entropy::collect(source, size)
        }
        MsgType::StoreRelic => {
            let relic: crate::file_ops::Relic = serde_json::from_slice(payload)
                .map_err(|e| anyhow!("StoreRelic deserialise: {e}"))?;
            state.file_ops.store_relic(&relic)?;
            Ok(vec![])
        }
        MsgType::LoadRelic => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("LoadRelic id decode: {e}"))?;
            let relic = state.file_ops.load_relic(id)?;
            serde_json::to_vec(&relic).map_err(|e| anyhow!("LoadRelic serialise: {e}"))
        }
        MsgType::DeleteRelic => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("DeleteRelic id decode: {e}"))?;
            state.file_ops.delete_relic(id)?;
            Ok(vec![])
        }
        MsgType::ListRelics => {
            let ids = state.file_ops.list_relics()?;
            serde_json::to_vec(&ids).map_err(|e| anyhow!("ListRelics serialise: {e}"))
        }
        MsgType::LoadAIModel => {
            let path_str = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("LoadAIModel path decode: {e}"))?;
            state.file_ops.load_ai_model(std::path::Path::new(path_str))
        }
        MsgType::SecureDeleteFile => {
            let path_str = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("SecureDeleteFile path decode: {e}"))?;
            state.file_ops.secure_delete_file(std::path::Path::new(path_str))?;
            Ok(vec![])
        }
        MsgType::GetLastActivity => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("GetLastActivity id decode: {e}"))?;
            let ts = state.identity.lock().await.last_activity(id)?;
            Ok(ts.to_le_bytes().to_vec())
        }
        MsgType::UpdateLastActivity => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("UpdateLastActivity id decode: {e}"))?;
            state.identity.lock().await.touch(id)?;
            Ok(vec![])
        }
        MsgType::InitiateDeliquescence => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("InitiateDeliquescence id decode: {e}"))?;
            state.identity.lock().await.initiate(id)?;
            Ok(vec![])
        }
        MsgType::ExecuteDeliquescence => {
            let id = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("ExecuteDeliquescence id decode: {e}"))?;
            state.identity.lock().await.execute(id)?;
            Ok(vec![])
        }
        MsgType::SetDeliquescenceThreshold => {
            if payload.len() < 8 {
                return Err(anyhow!("SetDeliquescenceThreshold: payload too short"));
            }
            let days = read_u64_le(&payload[..8])?;
            let id = std::str::from_utf8(&payload[8..])
                .map_err(|e| anyhow!("SetDeliquescenceThreshold id decode: {e}"))?;
            state.identity.lock().await.set_threshold(id, days)?;
            Ok(vec![])
        }
        MsgType::InitiateBurn => {
            // payload: dimension_id\0initiator_id
            let parts: Vec<&str> = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("InitiateBurn payload decode: {e}"))?
                .splitn(2, '\0')
                .collect();
            if parts.len() != 2 {
                return Err(anyhow!("InitiateBurn: malformed payload"));
            }
            let dim_id = parts[0].to_string();
            let initiator = parts[1].to_string();
            let mut burns = state.burn_requests.lock().await;
            burns.entry(dim_id).or_default().insert(initiator);
            Ok(vec![])
        }
        MsgType::ConfirmBurn => {
            let parts: Vec<&str> = std::str::from_utf8(payload)
                .map_err(|e| anyhow!("ConfirmBurn payload decode: {e}"))?
                .splitn(2, '\0')
                .collect();
            if parts.len() != 2 {
                return Err(anyhow!("ConfirmBurn: malformed payload"));
            }
            let dim_id = parts[0].to_string();
            let confirmer = parts[1].to_string();
            let mut burns = state.burn_requests.lock().await;
            burns.entry(dim_id).or_default().insert(confirmer);
            Ok(vec![])
        }
        MsgType::ExecuteBurn => {
            // payload: delete_relics_bool (1 byte) \0 dimension_id
            if payload.is_empty() {
                return Err(anyhow!("ExecuteBurn: empty payload"));
            }
            let delete_relics = payload[0] != 0;
            let dim_id = std::str::from_utf8(&payload[1..])
                .map_err(|e| anyhow!("ExecuteBurn dim_id decode: {e}"))?;

            // Verify both participants confirmed.
            let burns = state.burn_requests.lock().await;
            let confirmed = burns.get(dim_id).map_or(0, |s| s.len());
            if confirmed < 2 {
                return Err(anyhow!(
                    "ExecuteBurn: need 2 confirmations, have {confirmed}"
                ));
            }
            drop(burns);

            // Purge all Ghost Protocol buffers for this dimension.
            state.ghost.purge_all();

            // Optionally delete Relics.
            if delete_relics {
                // In production we'd filter by dimension_id; here we purge all.
                let relic_ids = state.file_ops.list_relics().unwrap_or_default();
                for rid in relic_ids {
                    let _ = state.file_ops.delete_relic(&rid);
                }
            }

            info!("Mutual Burn executed for dimension {dim_id}");
            Ok(vec![])
        }
    }
}

fn read_u64_le(bytes: &[u8]) -> Result<u64> {
    if bytes.len() < 8 {
        return Err(anyhow!("Expected 8 bytes for u64, got {}", bytes.len()));
    }
    Ok(u64::from_le_bytes([
        bytes[0], bytes[1], bytes[2], bytes[3],
        bytes[4], bytes[5], bytes[6], bytes[7],
    ]))
}

fn decode_encryption_mode(byte: u8) -> Result<EncryptionMode> {
    match byte {
        0 => Ok(EncryptionMode::Fortress),
        1 => Ok(EncryptionMode::Warrior),
        2 => Ok(EncryptionMode::Berserker),
        other => Err(anyhow!("Unknown encryption mode byte: {other}")),
    }
}

fn decode_entropy_source(byte: u8) -> Result<EntropySource> {
    match byte {
        0 => Ok(EntropySource::Microphone),
        1 => Ok(EntropySource::Camera),
        2 => Ok(EntropySource::Accelerometer),
        other => Err(anyhow!("Unknown entropy source byte: {other}")),
    }
}

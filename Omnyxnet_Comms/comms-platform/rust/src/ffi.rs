// ffi.rs — C-ABI exports for the Android JNI bridge and iOS CFunctions
//
// Every symbol declared in omnyxnet_jni.cpp (JNI side) and
// BackendIPCClient.swift (iOS direct-call side) is defined here.
//
// Return codes: 0 = success, negative = error.
// All functions are #[no_mangle] extern "C" with stable, simple types.
//
// Requirement 23.1: Rust for file I/O, RAM management, Ghost Protocol,
//                   encryption, and entropy.

use std::path::Path;
use std::sync::{LazyLock, Mutex};
use std::collections::HashMap;
use std::collections::HashSet;

use crate::encryption::{EncryptionEngine, EncryptionMode};
use crate::entropy;
use crate::file_ops::FileOperationsManager;
use crate::ghost::GhostMemoryManager;
use crate::identity::IdentityManager;

// ── Global singletons ─────────────────────────────────────────────────────────
// These are initialised once at library load time and live for the process
// lifetime.  Access is protected by Mutex to satisfy the Sync requirement.

static GHOST: LazyLock<GhostMemoryManager>  = LazyLock::new(GhostMemoryManager::new);
static FILE_OPS: LazyLock<FileOperationsManager> = LazyLock::new(|| {
    // Default base directory.  Android apps should call omnyxnet_set_base_dir()
    // with Context.getFilesDir() before any file operations.
    // iOS apps should pass the app's Documents directory path.
    // The environment variable is set by omnyxnet_set_base_dir().
    const ANDROID_DEFAULT: &str = "/data/user/0/com.omnyxnet.comms/files";
    let base_dir = std::env::var("OMNYXNET_BASE_DIR")
        .unwrap_or_else(|_| ANDROID_DEFAULT.to_owned());
    FileOperationsManager::new(std::path::Path::new(&base_dir))
        .expect("FileOperationsManager init failed")
});
static IDENTITY: LazyLock<Mutex<IdentityManager>> = LazyLock::new(|| {
    let base_dir = std::env::var("OMNYXNET_BASE_DIR")
        .unwrap_or_else(|_| "/data/user/0/com.omnyxnet.comms/files".to_owned());
    let file_ops = FileOperationsManager::new(std::path::Path::new(&base_dir))
        .expect("IdentityManager FileOperationsManager init failed");
    let root = std::path::PathBuf::from(&base_dir).join("identities");
    Mutex::new(IdentityManager::new(file_ops, root))
});
static BURN_REQUESTS: LazyLock<Mutex<HashMap<String, HashSet<String>>>> =
    LazyLock::new(|| Mutex::new(HashMap::new()));

// ── Configuration ─────────────────────────────────────────────────────────────

/// Set the base directory for Relic storage and model loading.
/// Must be called before any file operations.
#[no_mangle]
pub extern "C" fn omnyxnet_set_base_dir(path: *const std::os::raw::c_char) -> i32 {
    if path.is_null() { return -1; }
    // Validated in FFI: safe to call CStr from known non-null pointer.
    let c_str = unsafe { std::ffi::CStr::from_ptr(path) };
    if let Ok(s) = c_str.to_str() {
        // SAFETY: std::env is process-global; this must be called before
        // any FILE_OPS access.
        unsafe { std::env::set_var("OMNYXNET_BASE_DIR", s) };
        0
    } else {
        -1
    }
}

// ── Ghost Protocol ────────────────────────────────────────────────────────────

#[no_mangle]
pub extern "C" fn omnyxnet_ghost_allocate(size: u64) -> u64 {
    GHOST.allocate(size as usize).unwrap_or(u64::MAX)
}

#[no_mangle]
pub extern "C" fn omnyxnet_ghost_free(id: u64) -> i32 {
    match GHOST.free(id) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_ghost_write(id: u64, data: *const u8, len: u64) -> i32 {
    if data.is_null() { return -1; }
    let slice = unsafe { std::slice::from_raw_parts(data, len as usize) };
    match GHOST.write(id, slice) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_ghost_read(id: u64, out: *mut u8, out_len: *mut u64) -> i32 {
    if out.is_null() || out_len.is_null() { return -1; }
    match GHOST.read(id) {
        Ok(data) => {
            let cap = unsafe { *out_len } as usize;
            if data.len() > cap { return -2; } // buffer too small
            unsafe {
                std::ptr::copy_nonoverlapping(data.as_ptr(), out, data.len());
                *out_len = data.len() as u64;
            }
            0
        }
        Err(_) => -1,
    }
}

#[no_mangle]
pub extern "C" fn omnyxnet_ghost_purge_all() {
    GHOST.purge_all();
}

// ── Encryption ────────────────────────────────────────────────────────────────

fn mode_from_byte(b: u8) -> Option<EncryptionMode> {
    match b {
        0 => Some(EncryptionMode::Fortress),
        1 => Some(EncryptionMode::Warrior),
        2 => Some(EncryptionMode::Berserker),
        _ => None,
    }
}

#[no_mangle]
pub extern "C" fn omnyxnet_encrypt(
    mode: u8,
    input: *const u8, input_len: u64,
    output: *mut u8,  output_len: *mut u64,
) -> i32 {
    let Some(m) = mode_from_byte(mode) else { return -1 };
    if input.is_null() || output.is_null() || output_len.is_null() { return -1; }
    let plaintext = unsafe { std::slice::from_raw_parts(input, input_len as usize) };
    let eng = EncryptionEngine::new(m);
    match eng.encrypt(plaintext) {
        Ok(ct) => {
            let cap = unsafe { *output_len } as usize;
            if ct.len() > cap { return -2; }
            unsafe {
                std::ptr::copy_nonoverlapping(ct.as_ptr(), output, ct.len());
                *output_len = ct.len() as u64;
            }
            0
        }
        Err(_) => -1,
    }
}

#[no_mangle]
pub extern "C" fn omnyxnet_decrypt(
    mode: u8,
    input: *const u8, input_len: u64,
    output: *mut u8,  output_len: *mut u64,
) -> i32 {
    let Some(m) = mode_from_byte(mode) else { return -1 };
    if input.is_null() || output.is_null() || output_len.is_null() { return -1; }
    let ct = unsafe { std::slice::from_raw_parts(input, input_len as usize) };
    let eng = EncryptionEngine::new(m);
    match eng.decrypt(ct) {
        Ok(pt) => {
            let cap = unsafe { *output_len } as usize;
            if pt.len() > cap { return -2; }
            unsafe {
                std::ptr::copy_nonoverlapping(pt.as_ptr(), output, pt.len());
                *output_len = pt.len() as u64;
            }
            0
        }
        Err(_) => -1,
    }
}

// ── Entropy ───────────────────────────────────────────────────────────────────

#[no_mangle]
pub extern "C" fn omnyxnet_collect_entropy(source: u8, out: *mut u8, len: u64) -> i32 {
    use crate::entropy::EntropySource;
    let src = match source {
        0 => EntropySource::Microphone,
        1 => EntropySource::Camera,
        2 => EntropySource::Accelerometer,
        _ => return -1,
    };
    if out.is_null() { return -1; }
    match entropy::collect(src, len as usize) {
        Ok(data) => {
            unsafe { std::ptr::copy_nonoverlapping(data.as_ptr(), out, data.len()); }
            0
        }
        Err(_) => -1,
    }
}

// ── Relic Storage ─────────────────────────────────────────────────────────────

#[no_mangle]
pub extern "C" fn omnyxnet_store_relic(json: *const u8, json_len: u64) -> i32 {
    if json.is_null() { return -1; }
    let slice = unsafe { std::slice::from_raw_parts(json, json_len as usize) };
    let relic: crate::file_ops::Relic = match serde_json::from_slice(slice) {
        Ok(r) => r,
        Err(_) => return -1,
    };
    match FILE_OPS.store_relic(&relic) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_load_relic(id: *const std::os::raw::c_char, out: *mut u8, out_len: *mut u64) -> i32 {
    if id.is_null() || out.is_null() || out_len.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    match FILE_OPS.load_relic(id_str) {
        Ok(relic) => match serde_json::to_vec(&relic) {
            Ok(json) => {
                let cap = unsafe { *out_len } as usize;
                if json.len() > cap { return -2; }
                unsafe {
                    std::ptr::copy_nonoverlapping(json.as_ptr(), out, json.len());
                    *out_len = json.len() as u64;
                }
                0
            }
            Err(_) => -1,
        },
        Err(_) => -1,
    }
}

#[no_mangle]
pub extern "C" fn omnyxnet_delete_relic(id: *const std::os::raw::c_char) -> i32 {
    if id.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    match FILE_OPS.delete_relic(id_str) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_list_relics(out: *mut u8, out_len: *mut u64) -> i32 {
    if out.is_null() || out_len.is_null() { return -1; }
    match FILE_OPS.list_relics() {
        Ok(ids) => match serde_json::to_vec(&ids) {
            Ok(json) => {
                let cap = unsafe { *out_len } as usize;
                if json.len() > cap { return -2; }
                unsafe {
                    std::ptr::copy_nonoverlapping(json.as_ptr(), out, json.len());
                    *out_len = json.len() as u64;
                }
                0
            }
            Err(_) => -1,
        },
        Err(_) => -1,
    }
}

// ── Identity ──────────────────────────────────────────────────────────────────

#[no_mangle]
pub extern "C" fn omnyxnet_last_activity(id: *const std::os::raw::c_char) -> i64 {
    if id.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    IDENTITY.lock().unwrap().last_activity(id_str).map(|v| v as i64).unwrap_or(-1)
}

#[no_mangle]
pub extern "C" fn omnyxnet_touch_activity(id: *const std::os::raw::c_char) -> i32 {
    if id.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    match IDENTITY.lock().unwrap().touch(id_str) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_initiate_deliquescence(id: *const std::os::raw::c_char) -> i32 {
    if id.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    match IDENTITY.lock().unwrap().initiate(id_str) { Ok(_) => 0, Err(_) => -1 }
}

#[no_mangle]
pub extern "C" fn omnyxnet_execute_deliquescence(id: *const std::os::raw::c_char) -> i32 {
    if id.is_null() { return -1; }
    let id_str = unsafe { std::ffi::CStr::from_ptr(id) }.to_str().unwrap_or("");
    match IDENTITY.lock().unwrap().execute(id_str) { Ok(_) => 0, Err(_) => -1 }
}

// ── Mutual Burn ───────────────────────────────────────────────────────────────

#[no_mangle]
pub extern "C" fn omnyxnet_initiate_burn(
    dim_id: *const std::os::raw::c_char,
    user_id: *const std::os::raw::c_char,
) -> i32 {
    if dim_id.is_null() || user_id.is_null() { return -1; }
    let dim  = unsafe { std::ffi::CStr::from_ptr(dim_id)  }.to_str().unwrap_or("").to_owned();
    let user = unsafe { std::ffi::CStr::from_ptr(user_id) }.to_str().unwrap_or("").to_owned();
    BURN_REQUESTS.lock().unwrap().entry(dim).or_default().insert(user);
    0
}

#[no_mangle]
pub extern "C" fn omnyxnet_confirm_burn(
    dim_id: *const std::os::raw::c_char,
    user_id: *const std::os::raw::c_char,
) -> i32 {
    omnyxnet_initiate_burn(dim_id, user_id) // same operation: add confirmer
}

#[no_mangle]
pub extern "C" fn omnyxnet_execute_burn(
    dim_id: *const std::os::raw::c_char,
    delete_relics: u8,
) -> i32 {
    if dim_id.is_null() { return -1; }
    let dim = unsafe { std::ffi::CStr::from_ptr(dim_id) }.to_str().unwrap_or("");
    {
        let burns = BURN_REQUESTS.lock().unwrap();
        let confirmed = burns.get(dim).map_or(0, |s| s.len());
        if confirmed < 2 { return -2; } // need both participants
    }
    GHOST.purge_all();
    if delete_relics != 0 {
        if let Ok(ids) = FILE_OPS.list_relics() {
            for id in ids {
                let _ = FILE_OPS.delete_relic(&id);
            }
        }
    }
    0
}

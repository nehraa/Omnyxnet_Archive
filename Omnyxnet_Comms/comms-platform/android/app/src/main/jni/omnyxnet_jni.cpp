// omnyxnet_jni.cpp — JNI bridge between Android Kotlin and the Rust backend
//
// The Rust backend (libomnyxnet_backend.so) exposes a C-ABI entry point for
// each high-level operation needed by the Android app.  This file is compiled
// by the Android NDK CMake build and produces libomnyxnet_jni.so which is
// loaded at runtime by OmnyxNetJNI.kt via System.loadLibrary("omnyxnet_jni").
//
// The Rust side exports these symbols from src/ffi.rs (see comms-platform/rust).
// The signatures match exactly: every function takes JNIEnv + jobject + typed
// Java primitives / jbyteArray and returns jbyteArray or jint/jlong/jboolean.
//
// Requirement 23.1: Rust for file I/O, RAM management, Ghost Protocol,
//                   encryption, and entropy.

#include <jni.h>
#include <android/log.h>
#include <string>
#include <cstdint>
#include <cstring>

#define LOG_TAG "OmnyxNetJNI"
#define LOGI(...) __android_log_print(ANDROID_LOG_INFO,  LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

// ── Rust C-ABI symbols ────────────────────────────────────────────────────────
// These are exported by the Rust backend with #[no_mangle] extern "C".
// See comms-platform/rust/src/ffi.rs.

extern "C" {
    // Ghost Protocol
    uint64_t omnyxnet_ghost_allocate(uint64_t size);
    int      omnyxnet_ghost_free(uint64_t id);
    int      omnyxnet_ghost_write(uint64_t id, const uint8_t* data, uint64_t len);
    int      omnyxnet_ghost_read(uint64_t id, uint8_t* out, uint64_t* out_len);
    void     omnyxnet_ghost_purge_all(void);

    // Encryption
    int      omnyxnet_encrypt(uint8_t mode, const uint8_t* in, uint64_t in_len,
                              uint8_t* out, uint64_t* out_len);
    int      omnyxnet_decrypt(uint8_t mode, const uint8_t* in, uint64_t in_len,
                              uint8_t* out, uint64_t* out_len);

    // Entropy
    int      omnyxnet_collect_entropy(uint8_t source, uint8_t* out, uint64_t len);

    // Relic storage
    int      omnyxnet_store_relic(const uint8_t* json, uint64_t json_len);
    int      omnyxnet_load_relic(const char* id, uint8_t* out, uint64_t* out_len);
    int      omnyxnet_delete_relic(const char* id);
    int      omnyxnet_list_relics(uint8_t* out, uint64_t* out_len);

    // Identity / deliquescence
    int64_t  omnyxnet_last_activity(const char* identity_id);
    int      omnyxnet_touch_activity(const char* identity_id);
    int      omnyxnet_initiate_deliquescence(const char* identity_id);
    int      omnyxnet_execute_deliquescence(const char* identity_id);

    // Mutual Burn
    int      omnyxnet_initiate_burn(const char* dim_id, const char* user_id);
    int      omnyxnet_confirm_burn(const char* dim_id, const char* user_id);
    int      omnyxnet_execute_burn(const char* dim_id, uint8_t delete_relics);
}

// ── Constants ─────────────────────────────────────────────────────────────────

/// Maximum size of a Ghost buffer or Relic payload read via JNI.
/// Ghost buffers are RAM-only and capped at 64 KiB per buffer by design.
/// Relic payloads are JSON and expected to be well under this limit.
static constexpr uint64_t kJniMaxReadSize = 65536;   // 64 KiB

// ── Helper: jbyteArray → native buffer ───────────────────────────────────────

static std::vector<uint8_t> jbyteArrayToVec(JNIEnv* env, jbyteArray arr) {
    if (!arr) return {};
    jsize len = env->GetArrayLength(arr);
    std::vector<uint8_t> buf(len);
    env->GetByteArrayRegion(arr, 0, len, reinterpret_cast<jbyte*>(buf.data()));
    return buf;
}

static jbyteArray vecToJbyteArray(JNIEnv* env, const uint8_t* data, uint64_t len) {
    jbyteArray arr = env->NewByteArray(static_cast<jsize>(len));
    env->SetByteArrayRegion(arr, 0, static_cast<jsize>(len),
                            reinterpret_cast<const jbyte*>(data));
    return arr;
}

// ── JNI exports ──────────────────────────────────────────────────────────────

extern "C" JNIEXPORT jlong JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_ghostAllocate(JNIEnv*, jobject, jlong size) {
    return static_cast<jlong>(omnyxnet_ghost_allocate(static_cast<uint64_t>(size)));
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_ghostFree(JNIEnv*, jobject, jlong id) {
    return omnyxnet_ghost_free(static_cast<uint64_t>(id)) == 0;
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_ghostWrite(JNIEnv* env, jobject, jlong id, jbyteArray data) {
    auto buf = jbyteArrayToVec(env, data);
    return omnyxnet_ghost_write(static_cast<uint64_t>(id), buf.data(), buf.size()) == 0;
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_ghostRead(JNIEnv* env, jobject, jlong id) {
    std::vector<uint8_t> out(kJniMaxReadSize);
    uint64_t out_len = kJniMaxReadSize;
    if (omnyxnet_ghost_read(static_cast<uint64_t>(id), out.data(), &out_len) != 0) {
        return nullptr;
    }
    return vecToJbyteArray(env, out.data(), out_len);
}

extern "C" JNIEXPORT void JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_ghostPurgeAll(JNIEnv*, jobject) {
    omnyxnet_ghost_purge_all();
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_encrypt(JNIEnv* env, jobject, jbyte mode, jbyteArray plaintext) {
    auto in = jbyteArrayToVec(env, plaintext);
    // Ciphertext is at most in.size() + 64 bytes (nonce + tag overhead).
    std::vector<uint8_t> out(in.size() + 64);
    uint64_t out_len = out.size();
    if (omnyxnet_encrypt(static_cast<uint8_t>(mode), in.data(), in.size(),
                         out.data(), &out_len) != 0) {
        return nullptr;
    }
    return vecToJbyteArray(env, out.data(), out_len);
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_decrypt(JNIEnv* env, jobject, jbyte mode, jbyteArray ciphertext) {
    auto in = jbyteArrayToVec(env, ciphertext);
    std::vector<uint8_t> out(in.size());
    uint64_t out_len = out.size();
    if (omnyxnet_decrypt(static_cast<uint8_t>(mode), in.data(), in.size(),
                         out.data(), &out_len) != 0) {
        return nullptr;
    }
    return vecToJbyteArray(env, out.data(), out_len);
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_collectEntropy(JNIEnv* env, jobject, jbyte source, jint size) {
    std::vector<uint8_t> out(static_cast<size_t>(size));
    if (omnyxnet_collect_entropy(static_cast<uint8_t>(source), out.data(), out.size()) != 0) {
        return nullptr;
    }
    return vecToJbyteArray(env, out.data(), out.size());
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_storeRelic(JNIEnv* env, jobject, jbyteArray json) {
    auto buf = jbyteArrayToVec(env, json);
    return omnyxnet_store_relic(buf.data(), buf.size()) == 0;
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_loadRelic(JNIEnv* env, jobject, jstring id) {
    const char* idStr = env->GetStringUTFChars(id, nullptr);
    std::vector<uint8_t> out(kJniMaxReadSize);
    uint64_t out_len = kJniMaxReadSize;
    int rc = omnyxnet_load_relic(idStr, out.data(), &out_len);
    env->ReleaseStringUTFChars(id, idStr);
    if (rc != 0) return nullptr;
    return vecToJbyteArray(env, out.data(), out_len);
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_deleteRelic(JNIEnv* env, jobject, jstring id) {
    const char* idStr = env->GetStringUTFChars(id, nullptr);
    int rc = omnyxnet_delete_relic(idStr);
    env->ReleaseStringUTFChars(id, idStr);
    return rc == 0;
}

extern "C" JNIEXPORT jbyteArray JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_listRelics(JNIEnv* env, jobject) {
    std::vector<uint8_t> out(kJniMaxReadSize);
    uint64_t out_len = kJniMaxReadSize;
    if (omnyxnet_list_relics(out.data(), &out_len) != 0) return nullptr;
    return vecToJbyteArray(env, out.data(), out_len);
}

extern "C" JNIEXPORT jlong JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_lastActivity(JNIEnv* env, jobject, jstring id) {
    const char* idStr = env->GetStringUTFChars(id, nullptr);
    int64_t ts = omnyxnet_last_activity(idStr);
    env->ReleaseStringUTFChars(id, idStr);
    return static_cast<jlong>(ts);
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_touchActivity(JNIEnv* env, jobject, jstring id) {
    const char* idStr = env->GetStringUTFChars(id, nullptr);
    int rc = omnyxnet_touch_activity(idStr);
    env->ReleaseStringUTFChars(id, idStr);
    return rc == 0;
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_initiateBurn(JNIEnv* env, jobject,
                                                       jstring dimId, jstring userId) {
    const char* dim  = env->GetStringUTFChars(dimId,  nullptr);
    const char* user = env->GetStringUTFChars(userId, nullptr);
    int rc = omnyxnet_initiate_burn(dim, user);
    env->ReleaseStringUTFChars(dimId,  dim);
    env->ReleaseStringUTFChars(userId, user);
    return rc == 0;
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_confirmBurn(JNIEnv* env, jobject,
                                                      jstring dimId, jstring userId) {
    const char* dim  = env->GetStringUTFChars(dimId,  nullptr);
    const char* user = env->GetStringUTFChars(userId, nullptr);
    int rc = omnyxnet_confirm_burn(dim, user);
    env->ReleaseStringUTFChars(dimId,  dim);
    env->ReleaseStringUTFChars(userId, user);
    return rc == 0;
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_omnyxnet_comms_jni_OmnyxNetJNI_executeBurn(JNIEnv* env, jobject,
                                                      jstring dimId, jboolean deleteRelics) {
    const char* dim = env->GetStringUTFChars(dimId, nullptr);
    int rc = omnyxnet_execute_burn(dim, deleteRelics ? 1 : 0);
    env->ReleaseStringUTFChars(dimId, dim);
    return rc == 0;
}

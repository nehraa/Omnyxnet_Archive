// OmnyxNetJNI.kt — Kotlin wrapper for the Rust backend JNI bridge
//
// Loads libomnyxnet_jni.so and exposes every Rust backend capability as a
// Kotlin API.  All operations that touch the Rust layer go through this class.
//
// Thread-safety: all native calls are made on coroutine Dispatchers.IO.
//
// Requirement 23.1: Rust handles file I/O, RAM, Ghost Protocol, encryption,
//                   entropy.

package com.omnyxnet.comms.jni

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Singleton wrapper around the Rust backend native library.
 *
 * Encryption mode bytes match the Rust EncryptionMode enum:
 *   0 = Fortress (X25519 + AES-256-GCM)
 *   1 = Warrior  (AES-256-GCM symmetric)
 *   2 = Berserker (pass-through, no encryption)
 *
 * Entropy source bytes match the Rust EntropySource enum:
 *   0 = Microphone
 *   1 = Camera
 *   2 = Accelerometer
 */
object OmnyxNetJNI {

    init {
        System.loadLibrary("omnyxnet_jni")
    }

    // ── Ghost Protocol ────────────────────────────────────────────────────────

    /** Allocate a new mlock'd Ghost buffer of [size] bytes. Returns the buffer ID. */
    external fun ghostAllocate(size: Long): Long

    /** Free (3-pass wipe + munlock + dealloc) the Ghost buffer [id]. */
    external fun ghostFree(id: Long): Boolean

    /** Write [data] into the Ghost buffer [id]. */
    external fun ghostWrite(id: Long, data: ByteArray): Boolean

    /** Read the contents of Ghost buffer [id]. Returns null on error. */
    external fun ghostRead(id: Long): ByteArray?

    /** Wipe and free all Ghost buffers (called on app close / Mutual Burn). */
    external fun ghostPurgeAll()

    // ── Encryption ────────────────────────────────────────────────────────────

    /** Encrypt [plaintext] with [mode]. Returns ciphertext or null on error. */
    external fun encrypt(mode: Byte, plaintext: ByteArray): ByteArray?

    /** Decrypt [ciphertext] with [mode]. Returns plaintext or null on error. */
    external fun decrypt(mode: Byte, ciphertext: ByteArray): ByteArray?

    // ── Entropy ───────────────────────────────────────────────────────────────

    /** Collect [size] bytes of entropy from [source]. Returns null on error. */
    external fun collectEntropy(source: Byte, size: Int): ByteArray?

    // ── Relic Storage ─────────────────────────────────────────────────────────

    /** Store a relic given its JSON payload. Returns true on success. */
    external fun storeRelic(json: ByteArray): Boolean

    /** Load relic [id] and return its JSON payload. Returns null if not found. */
    external fun loadRelic(id: String): ByteArray?

    /** Securely delete relic [id] (3-pass overwrite). Returns true on success. */
    external fun deleteRelic(id: String): Boolean

    /** List all relic IDs as a JSON array. Returns null on error. */
    external fun listRelics(): ByteArray?

    // ── Identity / Deliquescence ──────────────────────────────────────────────

    /** Get the last-activity Unix timestamp for [id]. Returns -1 on error. */
    external fun lastActivity(id: String): Long

    /** Update the last-activity timestamp for [id] to now. */
    external fun touchActivity(id: String): Boolean

    /** Initiate deliquescence countdown for [id]. */
    external fun initiateDeliquescence(id: String): Boolean

    /** Execute full identity deletion for [id]. */
    external fun executeDeliquescence(id: String): Boolean

    // ── Mutual Burn ───────────────────────────────────────────────────────────

    /** Register burn initiation from [userId] for dimension [dimId]. */
    external fun initiateBurn(dimId: String, userId: String): Boolean

    /** Register burn confirmation from [userId] for dimension [dimId]. */
    external fun confirmBurn(dimId: String, userId: String): Boolean

    /** Execute burn for [dimId].  Requires 2 prior confirmations. */
    external fun executeBurn(dimId: String, deleteRelics: Boolean): Boolean

    // ── Coroutine-friendly wrappers ───────────────────────────────────────────
    // These run the native calls on Dispatchers.IO to avoid blocking the main thread.

    suspend fun ghostAllocateAsync(size: Long) = withContext(Dispatchers.IO) { ghostAllocate(size) }
    suspend fun ghostPurgeAllAsync()           = withContext(Dispatchers.IO) { ghostPurgeAll() }

    suspend fun encryptAsync(mode: Byte, plaintext: ByteArray) =
        withContext(Dispatchers.IO) { encrypt(mode, plaintext) }

    suspend fun decryptAsync(mode: Byte, ciphertext: ByteArray) =
        withContext(Dispatchers.IO) { decrypt(mode, ciphertext) }

    suspend fun storeRelicAsync(json: ByteArray) =
        withContext(Dispatchers.IO) { storeRelic(json) }

    suspend fun listRelicsAsync() =
        withContext(Dispatchers.IO) { listRelics() }

    suspend fun executeBurnAsync(dimId: String, deleteRelics: Boolean) =
        withContext(Dispatchers.IO) { executeBurn(dimId, deleteRelics) }
}

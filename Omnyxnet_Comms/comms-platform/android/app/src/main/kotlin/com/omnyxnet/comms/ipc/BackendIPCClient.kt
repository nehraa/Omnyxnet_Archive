// BackendIPCClient.kt — Android Backend IPC Client
//
// Communicates with the Rust Backend Core over a Unix domain socket using
// the same simple framing protocol as the iOS client.
//
// [4-byte msg_type LE] [4-byte payload_len LE] [payload]
// Response: [4-byte resp_len LE] [1-byte ok/err] [payload]

package com.omnyxnet.comms.ipc

import android.net.LocalSocket
import android.net.LocalSocketAddress
import android.util.Log
import com.omnyxnet.comms.models.EncryptionMode
import com.omnyxnet.comms.models.BlindDatePhase
import com.omnyxnet.comms.models.Relic
import com.omnyxnet.comms.models.OmnyxMessage
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.IOException
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.time.Instant

// Message type constants (mirrors Rust ipc/mod.rs)
private object MsgType {
    const val ALLOCATE_GHOST_BUFFER       = 1u
    const val FREE_GHOST_BUFFER           = 2u
    const val PURGE_ALL_BUFFERS           = 3u
    const val ENCRYPT_DATA                = 6u
    const val DECRYPT_DATA                = 7u
    const val STORE_RELIC                 = 10u
    const val LOAD_RELIC                  = 11u
    const val DELETE_RELIC                = 12u
    const val LIST_RELICS                 = 13u
    const val GET_LAST_ACTIVITY           = 16u
    const val UPDATE_LAST_ACTIVITY        = 17u
    const val INITIATE_DELIQUESCENCE      = 18u
    const val EXECUTE_DELIQUESCENCE       = 19u
    const val SET_DELIQUESCENCE_THRESHOLD = 20u
    const val INITIATE_BURN               = 21u
    const val CONFIRM_BURN                = 22u
    const val EXECUTE_BURN                = 23u
}

class BackendIPCClient private constructor() {
    private var socket: LocalSocket? = null
    private var input:  DataInputStream?  = null
    private var output: DataOutputStream? = null
    private val lock = Object()

    companion object {
        private const val TAG         = "BackendIPCClient"
        private const val SOCKET_PATH = "/tmp/omnyxnet_backend.sock"

        @Volatile private var INSTANCE: BackendIPCClient? = null

        fun getInstance(): BackendIPCClient =
            INSTANCE ?: synchronized(this) {
                INSTANCE ?: BackendIPCClient().also { INSTANCE = it }
            }
    }

    // ── Connection lifecycle ─────────────────────────────────────────────────

    suspend fun connect() = withContext(Dispatchers.IO) {
        synchronized(lock) {
            try {
                val sock = LocalSocket()
                sock.connect(LocalSocketAddress(SOCKET_PATH, LocalSocketAddress.Namespace.FILESYSTEM))
                socket = sock
                input  = DataInputStream(sock.inputStream)
                output = DataOutputStream(sock.outputStream)
                Log.i(TAG, "Connected to Backend IPC socket")
            } catch (e: IOException) {
                Log.w(TAG, "Backend IPC socket not available: ${e.message}")
            }
        }
    }

    fun isConnected(): Boolean = synchronized(lock) { socket?.isConnected == true }

    // ── Public API ────────────────────────────────────────────────────────────

    suspend fun listRelics(): List<Relic> = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext emptyList()
        return@withContext try {
            val resp = send(MsgType.LIST_RELICS.toInt(), ByteArray(0))
            // Parse JSON array of relic ID strings.
            val json = String(resp, Charsets.UTF_8).trim()
            if (json.isEmpty() || json == "[]") return@withContext emptyList()
            // Minimal JSON array parse: extract strings between quotes.
            val ids = json.removePrefix("[").removeSuffix("]")
                .split(",")
                .map { it.trim().removeSurrounding("\"") }
                .filter { it.isNotEmpty() }
            ids.map {
                Relic(id = it, participants = emptyList(), emotionSummary = emptyList(), createdAt = Instant.now())
            }
        } catch (e: Exception) {
            Log.e(TAG, "listRelics error: ${e.message}")
            emptyList()
        }
    }

    suspend fun setEncryptionMode(mode: EncryptionMode, dimensionId: String) = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext
        val modeByte = when (mode) {
            EncryptionMode.FORTRESS  -> 0
            EncryptionMode.WARRIOR   -> 1
            EncryptionMode.BERSERKER -> 2
        }.toByte()
        val dimBytes = dimensionId.toByteArray(Charsets.UTF_8)
        val payload  = byteArrayOf(modeByte) + dimBytes
        try { send(9, payload) } catch (e: Exception) { Log.e(TAG, "setEncryptionMode: ${e.message}") }
    }

    suspend fun initiateBurn(dimensionId: String) = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext
        try { send(MsgType.INITIATE_BURN.toInt(), dimensionId.toByteArray()) }
        catch (e: Exception) { Log.e(TAG, "initiateBurn: ${e.message}") }
    }

    suspend fun confirmBurn(dimensionId: String) = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext
        try { send(MsgType.CONFIRM_BURN.toInt(), dimensionId.toByteArray()) }
        catch (e: Exception) { Log.e(TAG, "confirmBurn: ${e.message}") }
    }

    suspend fun purgeGhostBuffers() = withContext(Dispatchers.IO) {
        if (!isConnected()) return@withContext
        try { send(MsgType.PURGE_ALL_BUFFERS.toInt(), ByteArray(0)) }
        catch (e: Exception) { Log.e(TAG, "purgeGhostBuffers: ${e.message}") }
    }

    // ── Transport ─────────────────────────────────────────────────────────────

    @Throws(IOException::class)
    private fun send(msgType: Int, payload: ByteArray): ByteArray {
        synchronized(lock) {
            val out = output ?: throw IOException("Not connected")
            val inp = input  ?: throw IOException("Not connected")

            // Write header: [4-byte type LE][4-byte payload_len LE]
            val header = ByteBuffer.allocate(8).order(ByteOrder.LITTLE_ENDIAN)
            header.putInt(msgType)
            header.putInt(payload.size)
            out.write(header.array())
            if (payload.isNotEmpty()) out.write(payload)
            out.flush()

            // Read response length (4 bytes LE).
            val lenBuf = ByteArray(4)
            inp.readFully(lenBuf)
            val respLen = ByteBuffer.wrap(lenBuf).order(ByteOrder.LITTLE_ENDIAN).int

            // Read response body.
            val respBuf = ByteArray(respLen)
            inp.readFully(respBuf)

            val status = respBuf[0]
            val body   = respBuf.drop(1).toByteArray()
            if (status != 0.toByte()) {
                throw IOException("IPC server error: ${String(body, Charsets.UTF_8)}")
            }
            return body
        }
    }
}

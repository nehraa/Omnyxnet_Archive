// Models.kt — Data models shared across the Android platform
package com.omnyxnet.comms.models

import java.time.Instant

// ── Encryption Mode ─────────────────────────────────────────────────────────
enum class EncryptionMode(val displayName: String) {
    FORTRESS("Fortress (Asymmetric)"),
    WARRIOR("Warrior (Symmetric)"),
    BERSERKER("Berserker (None)")
}

// ── Blind Date Phase ─────────────────────────────────────────────────────────
enum class BlindDatePhase(val value: Int) {
    PHASE1_VIBE_ONLY(1),   // Only Vibe_Nebula visible
    PHASE2_VOICE_TEXT(2),  // Voice and text unblurred
    PHASE3_FULL_ID(3);      // Full profile and avatar revealed

    fun next(): BlindDatePhase = when (this) {
        PHASE1_VIBE_ONLY  -> PHASE2_VOICE_TEXT
        PHASE2_VOICE_TEXT -> PHASE3_FULL_ID
        PHASE3_FULL_ID    -> PHASE3_FULL_ID
    }
}

// ── Message ──────────────────────────────────────────────────────────────────
data class OmnyxMessage(
    val id: String,
    val sender: String,
    val content: ByteArray,
    val timestamp: Instant,
    val encryptionMode: EncryptionMode,
    val dimensionId: String
)

// ── Peer ─────────────────────────────────────────────────────────────────────
data class Peer(
    val id: String,
    val latencyMs: Long,
    val connected: Boolean
)

// ── Vibe Match ───────────────────────────────────────────────────────────────
data class VibeMatch(
    val userId: String,
    val similarity: Float,
    val positionX: Float,
    val positionY: Float,
    val positionZ: Float,
    val phase: BlindDatePhase
)

// ── Relic ────────────────────────────────────────────────────────────────────
data class Relic(
    val id: String,
    val participants: List<String>,
    val emotionSummary: List<Float>,
    val createdAt: Instant
)

// ── Dream Map Event ──────────────────────────────────────────────────────────
data class DreamMapEvent(
    val eventType: String,
    val positionX: Float,
    val positionY: Float,
    val positionZ: Float,
    val intensity: Float,
    val timestamp: Instant
)

// ── Flow State ───────────────────────────────────────────────────────────────
data class FlowState(
    val usersInSync: List<String>,
    val syncLevel: Float,
    val heartRateSync: Boolean,
    val cadenceSync: Boolean
)

// ── Haptic Pattern ────────────────────────────────────────────────────────────
data class HapticPattern(
    val intensity: Float,
    val frequency: Float,
    val durationMs: Int
)

// ── Bio Signature ─────────────────────────────────────────────────────────────
data class BioSignatureResult(
    val verified: Boolean,
    val confidenceScore: Float,
    val eyeMovements: List<Float>,
    val pupilDilation: List<Float>,
    val microExpressions: List<Float>
)

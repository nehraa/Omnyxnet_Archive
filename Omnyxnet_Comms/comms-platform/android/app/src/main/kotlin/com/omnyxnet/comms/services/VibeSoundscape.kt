// VibeSoundscape.kt — Android ambient audio generation engine
//
// Implements Requirement 5: Generative Vibe Soundscapes.
//
// Generates background audio entirely on-device using Android's AudioTrack API
// and a custom PCM write loop running on a dedicated audio thread.
// No audio data is sent to external servers (Requirement 5.6).
//
// The soundscape dynamically responds to conversation sentiment via
// updateSentiment(). Transitions between biomes are smoothed via
// per-frame coefficient interpolation (Requirement 5.3).
//
// Biome mapping mirrors iOS VibeSoundscape.swift:
//   sentiment ≥  0.6 → Celestial   (bright overtones, cathedral reverb)
//   sentiment ∈ [0.2, 0.6) → Forest  (organic, lush reverb)
//   sentiment ∈ [-0.2, 0.2) → Neutral (balanced drone)
//   sentiment ∈ [-0.6, -0.2) → Wasteland (dissonant, dry)
//   sentiment < -0.6 → Volcanic    (sub-bass rumble, harsh)

package com.omnyxnet.comms.services

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioTrack
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.isActive
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.sin

// ── Biome definitions ─────────────────────────────────────────────────────────

enum class SoundscapeBiome(
    val fundamentalHz: Float,
    val harmonicRatios: FloatArray,
    val noiseMix: Float,
    val tremoloRateHz: Float,
    val masterVolume: Float
) {
    CELESTIAL(528f, floatArrayOf(1f, 2f, 3f, 4f, 5f, 6f), 0.05f, 0.3f, 0.55f),
    FOREST   (396f, floatArrayOf(1f, 1.5f, 2f, 3f),        0.20f, 0.8f, 0.45f),
    NEUTRAL  (432f, floatArrayOf(1f, 2f, 3f),               0.10f, 0.2f, 0.35f),
    WASTELAND(174f, floatArrayOf(1f, 1.125f),               0.35f, 1.5f, 0.40f),
    VOLCANIC (110f, floatArrayOf(1f, 1.059f),               0.50f, 2.5f, 0.50f);

    companion object {
        fun fromSentiment(sentiment: Float): SoundscapeBiome = when {
            sentiment >= 0.6f  -> CELESTIAL
            sentiment >= 0.2f  -> FOREST
            sentiment >= -0.2f -> NEUTRAL
            sentiment >= -0.6f -> WASTELAND
            else               -> VOLCANIC
        }
    }
}

// ── VibeSoundscape ────────────────────────────────────────────────────────────

/**
 * On-device ambient soundscape engine driven by conversation sentiment.
 *
 * Usage:
 * ```kotlin
 * val soundscape = VibeSoundscape()
 * soundscape.start()
 * soundscape.updateSentiment(0.7f)   // triggers Celestial biome transition
 * soundscape.stop()
 * ```
 */
class VibeSoundscape {

    // ── State ─────────────────────────────────────────────────────────────────
    @Volatile var currentBiome: SoundscapeBiome = SoundscapeBiome.NEUTRAL
        private set
    @Volatile var isRunning: Boolean = false
        private set

    // ── DSP parameters (written on main thread, read on audio thread) ─────────
    @Volatile private var targetFundamental: Float = SoundscapeBiome.NEUTRAL.fundamentalHz
    @Volatile private var targetNoiseMix:    Float = SoundscapeBiome.NEUTRAL.noiseMix
    @Volatile private var targetTremoloRate: Float = SoundscapeBiome.NEUTRAL.tremoloRateHz
    @Volatile private var targetVolume:      Float = SoundscapeBiome.NEUTRAL.masterVolume
    @Volatile private var harmonicRatios:    FloatArray = SoundscapeBiome.NEUTRAL.harmonicRatios

    // ── AudioTrack ────────────────────────────────────────────────────────────
    private var audioTrack: AudioTrack? = null
    private var audioJob: Job? = null
    private val scope = CoroutineScope(Dispatchers.Default + SupervisorJob())

    companion object {
        private const val SAMPLE_RATE   = 44100
        private const val CHANNEL_COUNT = 2
        // Buffer size: 1024 stereo frames per write → ~23ms at 44100 Hz
        private const val FRAMES_PER_WRITE = 1024
        private const val SAMPLES_PER_WRITE = FRAMES_PER_WRITE * CHANNEL_COUNT
        // Smoothing alpha: ~2-second transition at 44100 Hz
        private const val SMOOTH_ALPHA = 0.00002f
        private const val TWO_PI = (2.0 * PI).toFloat()
        // Pre-calculated divisor for xorshift32 → [-1, 1] conversion.
        // Using Long arithmetic to avoid sign-extension of UInt.MAX_VALUE.
        private val UINT_MAX_FLOAT = UInt.MAX_VALUE.toLong().toFloat()
    }

    // MARK: - Public API

    fun start() {
        if (isRunning) return
        val minBuf = AudioTrack.getMinBufferSize(
            SAMPLE_RATE,
            AudioFormat.CHANNEL_OUT_STEREO,
            AudioFormat.ENCODING_PCM_FLOAT
        )
        val bufBytes = maxOf(minBuf, SAMPLES_PER_WRITE * 4 * 4) // 4x for headroom

        val track = AudioTrack.Builder()
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_MEDIA)
                    .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                    .build()
            )
            .setAudioFormat(
                AudioFormat.Builder()
                    .setSampleRate(SAMPLE_RATE)
                    .setChannelMask(AudioFormat.CHANNEL_OUT_STEREO)
                    .setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
                    .build()
            )
            .setBufferSizeInBytes(bufBytes)
            .setTransferMode(AudioTrack.MODE_STREAM)
            .build()

        track.play()
        audioTrack = track
        isRunning  = true

        audioJob = scope.launch {
            renderLoop(track)
        }
    }

    fun stop() {
        isRunning = false
        audioJob?.cancel()
        audioJob = null
        audioTrack?.stop()
        audioTrack?.release()
        audioTrack = null
    }

    /** Update the soundscape to reflect the new sentiment score in [-1, 1]. */
    fun updateSentiment(sentiment: Float) {
        val biome = SoundscapeBiome.fromSentiment(sentiment)
        if (biome == currentBiome) return
        currentBiome     = biome
        targetFundamental = biome.fundamentalHz
        targetNoiseMix    = biome.noiseMix
        targetTremoloRate = biome.tremoloRateHz
        targetVolume      = biome.masterVolume
        harmonicRatios    = biome.harmonicRatios
    }

    // ── PCM render loop ───────────────────────────────────────────────────────

    private fun renderLoop(track: AudioTrack) {
        val buffer = FloatArray(SAMPLES_PER_WRITE)

        // DSP state — all local to this coroutine / audio thread.
        val phases       = FloatArray(8) { 0f }
        var tremoloPhase = 0f
        var noiseState   = 12345u   // xorshift32 seed
        var curFundamental  = targetFundamental
        var curNoiseMix     = targetNoiseMix
        var curTremoloRate  = targetTremoloRate

        while (isActive && isRunning) {
            for (frame in 0 until FRAMES_PER_WRITE) {
                // ── Smooth parameter transitions ──────────────────────────────
                curFundamental  += (targetFundamental  - curFundamental)  * SMOOTH_ALPHA
                curNoiseMix     += (targetNoiseMix     - curNoiseMix)     * SMOOTH_ALPHA
                curTremoloRate  += (targetTremoloRate  - curTremoloRate)  * SMOOTH_ALPHA
                val vol = targetVolume

                // ── Tremolo LFO ───────────────────────────────────────────────
                val tremolo = 0.5f + 0.5f * sin(tremoloPhase.toDouble()).toFloat()
                tremoloPhase += TWO_PI * curTremoloRate / SAMPLE_RATE
                if (tremoloPhase > TWO_PI) tremoloPhase -= TWO_PI

                // ── Tone oscillators ──────────────────────────────────────────
                val ratios = harmonicRatios
                val hCount = min(ratios.size, phases.size)
                var toneSample = 0f
                for (h in 0 until hCount) {
                    val freq = curFundamental * ratios[h]
                    val amp  = 1f / (h + 1).toFloat()
                    toneSample += amp * sin(phases[h].toDouble()).toFloat()
                    phases[h] += TWO_PI * freq / SAMPLE_RATE
                    if (phases[h] > TWO_PI) phases[h] -= TWO_PI
                }
                if (hCount > 0) toneSample /= hCount.toFloat()

                // ── Pink noise (xorshift32) ───────────────────────────────────
                noiseState = noiseState xor (noiseState shl 13)
                noiseState = noiseState xor (noiseState shr 17)
                noiseState = noiseState xor (noiseState shl 5)
                val whiteNoise = (noiseState.toLong().toFloat() / UINT_MAX_FLOAT) * 2f - 1f

                // ── Mix ───────────────────────────────────────────────────────
                val raw = (1f - curNoiseMix) * toneSample + curNoiseMix * whiteNoise * 0.5f
                val out = raw * tremolo * vol * 0.8f

                // Stereo interleaved (L, R)
                buffer[frame * CHANNEL_COUNT]     = out
                buffer[frame * CHANNEL_COUNT + 1] = out
            }
            track.write(buffer, 0, buffer.size, AudioTrack.WRITE_BLOCKING)
        }
    }
}

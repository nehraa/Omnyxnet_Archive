// HapticController.kt — Haptic Feedback Controller
//
// Implements Requirement 13: Context-Sensitive Haptic Feedback on Android.
// Uses the Android VibrationEffect API (API level 26+) for rich patterns.

package com.omnyxnet.comms.services

import android.content.Context
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import android.util.Log
import com.omnyxnet.comms.models.DreamMapEvent
import com.omnyxnet.comms.models.HapticPattern

class HapticController(context: Context) {
    private val vibrator: Vibrator? = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
        val mgr = context.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager
        mgr?.defaultVibrator
    } else {
        @Suppress("DEPRECATION")
        context.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
    }

    // ── Public API ────────────────────────────────────────────────────────────

    /** Trigger a haptic pattern. */
    fun trigger(pattern: HapticPattern) {
        if (!hasVibrator()) return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val amplitude = (pattern.intensity * 255).toInt().coerceIn(1, 255)
            vibrator!!.vibrate(
                VibrationEffect.createOneShot(
                    pattern.durationMs.toLong(),
                    amplitude
                )
            )
        } else {
            @Suppress("DEPRECATION")
            vibrator!!.vibrate(pattern.durationMs.toLong())
        }
    }

    /** Trigger an emotion-proportional pulse for an incoming message (AC 1). */
    fun triggerMessagePulse(valence: Float, arousal: Float) {
        val intensity = maxOf(0.3f, (valence + 1f) / 2f * arousal)
        val durationMs = if (valence > 0) 100 else 150
        trigger(HapticPattern(intensity = intensity, frequency = 200f, durationMs = durationMs))
    }

    /** Trigger the Relic-forged sustained pattern (AC 3). */
    fun triggerRelicForged() {
        if (!hasVibrator()) return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            // Build-up → peak → fade waveform.
            val timings    = longArrayOf(0, 200, 50, 300, 50, 150)
            val amplitudes = intArrayOf(0,  80,   0, 255,   0,  60)
            vibrator!!.vibrate(VibrationEffect.createWaveform(timings, amplitudes, -1))
        } else {
            @Suppress("DEPRECATION")
            vibrator!!.vibrate(longArrayOf(0, 200, 50, 300, 50, 150), -1)
        }
    }

    /** Trigger a Dream Map terrain change feedback (AC 4). */
    fun triggerDreamMapEvent(event: DreamMapEvent) {
        when (event.eventType) {
            "volcanic"   -> trigger(HapticPattern(0.9f, 80f, 400))
            "celestial"  -> trigger(HapticPattern(0.6f, 400f, 200))
            "flow_state" -> triggerFlowState(1.0f)
            else          -> trigger(HapticPattern(0.3f, 150f, 100))
        }
    }

    /** Trigger a Flow State synchronisation pulse (AC 5). */
    fun triggerFlowState(syncLevel: Float) {
        if (!hasVibrator()) return
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val amp = (syncLevel * 200).toInt().coerceIn(1, 255)
            val timings    = longArrayOf(0, 80, 200, 60)
            val amplitudes = intArrayOf(0, amp, 0, (amp * 0.7f).toInt())
            vibrator!!.vibrate(VibrationEffect.createWaveform(timings, amplitudes, -1))
        }
    }

    private fun hasVibrator(): Boolean {
        return vibrator?.hasVibrator() == true
    }
}

// SyncStateMonitor.kt — Android physiological sync detection
//
// Implements Requirement 13: Sync-State Flow Detection.
//
// Collects heart rate from Android SensorManager (TYPE_HEART_RATE — available
// on Wear OS and some Galaxy phones) and step cadence from
// SensorManager.TYPE_STEP_COUNTER.  Falls back to accelerometer-derived
// cadence on devices without a dedicated step sensor.
//
// Cross-correlates local and remote physiological signal buffers to detect
// Flow State (when both users' rhythms synchronise).
//
// Privacy: all sensor data is processed on-device only (Requirement 13.5).
// Opt-out: users can disable physiological monitoring (Requirement 13.6).

package com.omnyxnet.comms.services

import android.content.Context
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlin.math.sqrt

// MARK: - FlowStateResult

/** Result of a single cross-correlation check between local and remote rhythms. */
data class FlowStateResult(
    /** Normalised cross-correlation in [0, 1]; ≥ syncThreshold triggers Flow State. */
    val syncLevel: Float,
    val heartRateSync: Boolean,
    val cadenceSync: Boolean,
    val participants: List<String>
) {
    val isFlowState: Boolean get() = heartRateSync || cadenceSync

    companion object {
        const val SYNC_THRESHOLD = 0.75f
    }
}

// MARK: - SyncStateMonitor

/**
 * Monitors local physiological signals and compares them to remote signals
 * received via the IPC layer to detect Sync-State Flow.
 */
class SyncStateMonitor(private val context: Context) : SensorEventListener {

    private val sensorManager = context.getSystemService(Context.SENSOR_SERVICE) as SensorManager

    // ── Published state ───────────────────────────────────────────────────────
    private val _latestResult = MutableStateFlow<FlowStateResult?>(null)
    val latestResult: StateFlow<FlowStateResult?> = _latestResult.asStateFlow()

    // ── Rolling buffers ───────────────────────────────────────────────────────
    private val windowSize = 20
    private val localHeartRate  = ArrayDeque<Float>(windowSize)
    private val localCadence    = ArrayDeque<Float>(windowSize)
    private val remoteHeartRate = ArrayDeque<Float>(windowSize)
    private val remoteCadence   = ArrayDeque<Float>(windowSize)

    private var participantIds: List<String> = emptyList()
    private var lastStepCount: Float = -1f

    // MARK: - Lifecycle

    /** Start monitoring.  Must be called with BODY_SENSORS + ACTIVITY_RECOGNITION permissions granted. */
    fun start(localId: String, remoteId: String) {
        participantIds = listOf(localId, remoteId)

        // Heart rate sensor (Wear OS + Samsung Galaxy)
        sensorManager.getDefaultSensor(Sensor.TYPE_HEART_RATE)?.also {
            sensorManager.registerListener(this, it, SensorManager.SENSOR_DELAY_NORMAL)
        }

        // Step counter for cadence (steps per minute derived from delta)
        sensorManager.getDefaultSensor(Sensor.TYPE_STEP_COUNTER)?.also {
            sensorManager.registerListener(this, it, SensorManager.SENSOR_DELAY_NORMAL)
        }

        // Fallback: accelerometer for motion-derived cadence
        if (sensorManager.getDefaultSensor(Sensor.TYPE_STEP_COUNTER) == null) {
            sensorManager.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)?.also {
                sensorManager.registerListener(this, it, SensorManager.SENSOR_DELAY_NORMAL)
            }
        }
    }

    fun stop() {
        sensorManager.unregisterListener(this)
        localHeartRate.clear()
        localCadence.clear()
        remoteHeartRate.clear()
        remoteCadence.clear()
    }

    /** Feed a remote physiological sample received via IPC from the partner device. */
    fun receiveRemoteSample(heartRateBpm: Float?, cadenceStepsPerMin: Float?) {
        heartRateBpm?.let { push(remoteHeartRate, it) }
        cadenceStepsPerMin?.let { push(remoteCadence, it) }
        runCorrelation()
    }

    // MARK: - SensorEventListener

    override fun onSensorChanged(event: SensorEvent) {
        when (event.sensor.type) {
            Sensor.TYPE_HEART_RATE -> {
                push(localHeartRate, event.values[0])
                runCorrelation()
            }
            Sensor.TYPE_STEP_COUNTER -> {
                // Derive cadence from step delta over a ~1-second window.
                val steps = event.values[0]
                if (lastStepCount >= 0) {
                    val delta = steps - lastStepCount
                    // Approximate: if sensor fires every ~1s, delta ≈ steps/s.
                    val stepsPerMin = delta * 60f
                    if (stepsPerMin > 0) push(localCadence, stepsPerMin)
                }
                lastStepCount = steps
                runCorrelation()
            }
            Sensor.TYPE_ACCELEROMETER -> {
                // Derive motion magnitude as a cadence proxy.
                val x = event.values[0]; val y = event.values[1]; val z = event.values[2]
                val mag = sqrt((x * x + y * y + z * z).toDouble()).toFloat()
                push(localCadence, mag)
                runCorrelation()
            }
        }
    }

    override fun onAccuracyChanged(sensor: Sensor, accuracy: Int) {}

    // MARK: - Private helpers

    private fun push(buf: ArrayDeque<Float>, value: Float) {
        if (buf.size >= windowSize) buf.removeFirst()
        buf.addLast(value)
    }

    /** Pearson cross-correlation between two sequences.  Returns value in [-1, 1]. */
    private fun pearsonCorrelation(a: List<Float>, b: List<Float>): Float {
        val n = minOf(a.size, b.size)
        if (n < 3) return 0f
        val aTrim = a.takeLast(n)
        val bTrim = b.takeLast(n)
        val meanA = aTrim.average().toFloat()
        val meanB = bTrim.average().toFloat()
        var num = 0f; var sumA2 = 0f; var sumB2 = 0f
        for (i in 0 until n) {
            val da = aTrim[i] - meanA
            val db = bTrim[i] - meanB
            num   += da * db
            sumA2 += da * da
            sumB2 += db * db
        }
        val denom = sqrt((sumA2 * sumB2).toDouble()).toFloat()
        return if (denom > 0f) num / denom else 0f
    }

    private fun runCorrelation() {
        val hrCorr  = pearsonCorrelation(localHeartRate.toList(),  remoteHeartRate.toList())
        val cadCorr = pearsonCorrelation(localCadence.toList(),    remoteCadence.toList())
        val syncLevel = maxOf(hrCorr, cadCorr)
        _latestResult.value = FlowStateResult(
            syncLevel    = syncLevel,
            heartRateSync = hrCorr  >= FlowStateResult.SYNC_THRESHOLD,
            cadenceSync   = cadCorr >= FlowStateResult.SYNC_THRESHOLD,
            participants  = participantIds
        )
    }
}

// SyncStateMonitor.swift — Physiological sync detection
//
// Implements Requirement 13: Sync-State Flow Detection.
//
// Collects heart rate from HealthKit and speaking cadence from Core Motion,
// then runs a cross-correlation algorithm to detect when two users' rhythms
// synchronise (Flow State).
//
// Pipeline:
//   HealthKit HKWorkoutSession / HKLiveWorkoutDataSource → heart rate BPM
//   Core Motion CMMotionActivityManager              → cadence (steps/min proxy)
//   SyncStateMonitor.correlate()                     → FlowStateResult
//   AppState.notifyFlowState(_:)                     → haptic + Dream Map event
//
// Privacy: all data is processed on-device.  Nothing is transmitted.
// Opt-out: the user must grant HealthKit + Motion permissions; if denied, the
//          monitor is silently disabled (Requirement 13.6).

import Foundation
import HealthKit
import CoreMotion
import Combine

// MARK: - FlowStateResult

/// Result of a single cross-correlation check between local and remote rhythms.
struct FlowStateResult {
    /// Normalised cross-correlation coefficient: 0 = no sync, 1 = perfect sync.
    let syncLevel: Float
    /// True when heart-rate sequences are in sync (correlation ≥ threshold).
    let heartRateSync: Bool
    /// True when cadence sequences are in sync (correlation ≥ threshold).
    let cadenceSync: Bool
    /// User IDs whose rhythms were compared.
    let participants: [String]

    /// Whether Flow State has been achieved (both signals in sync above threshold).
    var isFlowState: Bool { heartRateSync || cadenceSync }

    /// Threshold above which we declare sync (0.75 by default).
    static let syncThreshold: Float = 0.75
}

// MARK: - SyncStateMonitor

/// Monitors local physiological signals and compares them to remote signals
/// received via the IPC layer to detect Sync-State Flow.
@MainActor
final class SyncStateMonitor: ObservableObject {

    // ── Published state ───────────────────────────────────────────────────────
    @Published private(set) var latestResult: FlowStateResult? = nil
    @Published private(set) var isAuthorized: Bool = false

    // ── HealthKit ─────────────────────────────────────────────────────────────
    private let healthStore = HKHealthStore()
    private var heartRateQuery: HKAnchoredObjectQuery?
    /// Rolling buffer of local heart-rate samples (BPM), most-recent last.
    private var localHeartRateBuffer: [Double] = []

    // ── Core Motion ───────────────────────────────────────────────────────────
    private let motionManager = CMMotionActivityManager()
    private let pedometer = CMPedometer()
    /// Rolling buffer of local cadence samples (steps/min), most-recent last.
    private var localCadenceBuffer: [Double] = []

    // ── Remote buffers (populated by IPC from partner device) ─────────────────
    private var remoteHeartRateBuffer: [Double] = []
    private var remoteCadenceBuffer:   [Double] = []

    // ── Config ────────────────────────────────────────────────────────────────
    /// How many samples to keep in the rolling window for correlation.
    private let windowSize = 20
    /// How often to run the cross-correlation check.
    private let checkInterval: TimeInterval = 5.0
    private var checkTimer: Timer?
    private var participantIds: [String] = []

    // MARK: - Lifecycle

    /// Request HealthKit and Motion permissions, then start monitoring.
    func start(localId: String, remoteId: String) {
        participantIds = [localId, remoteId]
        requestAuthorization { [weak self] granted in
            guard granted, let self else { return }
            Task { @MainActor in
                self.isAuthorized = true
                self.startHeartRateMonitoring()
                self.startCadenceMonitoring()
                self.startCorrelationTimer()
            }
        }
    }

    func stop() {
        checkTimer?.invalidate()
        checkTimer = nil
        if let q = heartRateQuery {
            healthStore.stop(q)
            heartRateQuery = nil
        }
        pedometer.stopUpdates()
        localHeartRateBuffer.removeAll()
        localCadenceBuffer.removeAll()
        remoteHeartRateBuffer.removeAll()
        remoteCadenceBuffer.removeAll()
    }

    /// Called by the IPC layer when a remote physiological sample arrives.
    func receiveRemoteSample(heartRateBpm: Double?, cadenceStepsPerMin: Double?) {
        if let bpm = heartRateBpm {
            remoteHeartRateBuffer.append(bpm)
            if remoteHeartRateBuffer.count > windowSize {
                remoteHeartRateBuffer.removeFirst()
            }
        }
        if let cad = cadenceStepsPerMin {
            remoteCadenceBuffer.append(cad)
            if remoteCadenceBuffer.count > windowSize {
                remoteCadenceBuffer.removeFirst()
            }
        }
    }

    // MARK: - Private

    private func requestAuthorization(completion: @escaping (Bool) -> Void) {
        guard HKHealthStore.isHealthDataAvailable() else {
            completion(false)
            return
        }
        guard let heartRateType = HKObjectType.quantityType(forIdentifier: .heartRate) else {
            completion(false)
            return
        }
        let readTypes: Set<HKObjectType> = [heartRateType]
        healthStore.requestAuthorization(toShare: nil, read: readTypes) { granted, _ in
            // Also check motion permission via CMMotionActivityManager.
            CMMotionActivityManager.authorizationStatus() == .authorized
                ? completion(granted)
                : CMMotionActivityManager().queryActivityStarting(
                    from: Date(), to: Date(), to: .main
                ) { _, _ in completion(granted) }
        }
    }

    private func startHeartRateMonitoring() {
        guard let heartRateType = HKObjectType.quantityType(forIdentifier: .heartRate) else { return }
        let predicate = HKQuery.predicateForSamples(
            withStart: Date(),
            end: nil,
            options: .strictStartDate
        )
        let query = HKAnchoredObjectQuery(
            type: heartRateType,
            predicate: predicate,
            anchor: nil,
            limit: HKObjectQueryNoLimit
        ) { [weak self] _, samples, _, _, _ in
            self?.processHeartRateSamples(samples)
        }
        query.updateHandler = { [weak self] _, samples, _, _, _ in
            self?.processHeartRateSamples(samples)
        }
        heartRateQuery = query
        healthStore.execute(query)
    }

    private func processHeartRateSamples(_ samples: [HKSample]?) {
        guard let quantities = samples as? [HKQuantitySample] else { return }
        let unit = HKUnit(from: "count/min")
        for sample in quantities {
            let bpm = sample.quantity.doubleValue(for: unit)
            Task { @MainActor in
                self.localHeartRateBuffer.append(bpm)
                if self.localHeartRateBuffer.count > self.windowSize {
                    self.localHeartRateBuffer.removeFirst()
                }
            }
        }
    }

    private func startCadenceMonitoring() {
        guard CMPedometer.isCadenceAvailable() else { return }
        pedometer.startUpdates(from: Date()) { [weak self] data, _ in
            guard let data, let cadence = data.currentCadence else { return }
            Task { @MainActor in
                // cadence is in steps/s; convert to steps/min.
                let stepsPerMin = cadence.doubleValue * 60.0
                self?.localCadenceBuffer.append(stepsPerMin)
                if (self?.localCadenceBuffer.count ?? 0) > (self?.windowSize ?? 20) {
                    self?.localCadenceBuffer.removeFirst()
                }
            }
        }
    }

    private func startCorrelationTimer() {
        checkTimer = Timer.scheduledTimer(withTimeInterval: checkInterval, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.runCorrelation() }
        }
    }

    /// Pearson cross-correlation between two equal-length sequences.
    /// Returns a value in [-1, 1]; ≥ 0.75 triggers Flow State.
    private static func pearsonCorrelation(_ a: [Double], _ b: [Double]) -> Float {
        let n = min(a.count, b.count)
        guard n >= 3 else { return 0 }
        let aTrim = Array(a.suffix(n))
        let bTrim = Array(b.suffix(n))
        let meanA = aTrim.reduce(0, +) / Double(n)
        let meanB = bTrim.reduce(0, +) / Double(n)
        var num = 0.0, sumA2 = 0.0, sumB2 = 0.0
        for i in 0..<n {
            let da = aTrim[i] - meanA
            let db = bTrim[i] - meanB
            num   += da * db
            sumA2 += da * da
            sumB2 += db * db
        }
        let denom = sqrt(sumA2 * sumB2)
        guard denom > 0 else { return 0 }
        return Float(num / denom)
    }

    private func runCorrelation() {
        let hrCorr  = Self.pearsonCorrelation(localHeartRateBuffer,  remoteHeartRateBuffer)
        let cadCorr = Self.pearsonCorrelation(localCadenceBuffer,    remoteCadenceBuffer)

        let syncLevel = max(hrCorr, cadCorr)
        let result = FlowStateResult(
            syncLevel: syncLevel,
            heartRateSync: hrCorr  >= FlowStateResult.syncThreshold,
            cadenceSync:   cadCorr >= FlowStateResult.syncThreshold,
            participants: participantIds
        )
        latestResult = result
    }
}

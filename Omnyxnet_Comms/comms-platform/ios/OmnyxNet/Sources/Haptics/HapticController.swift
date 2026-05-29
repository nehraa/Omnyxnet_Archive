// HapticController.swift — Haptic Feedback Controller
//
// Implements Requirement 13: Context-Sensitive Haptic Feedback.
//
// Three haptic layers:
//   1. Message reception pulses (intensity proportional to emotion valence)
//   2. Relic forging sustained vibration pattern
//   3. Dream Map events (volcanic, celestial, etc.) custom waveforms
//
// Uses Core Haptics (CHHapticEngine) for rich, parameter-driven patterns.

import CoreHaptics

// MARK: - Haptic Pattern
struct HapticPattern {
    /// Intensity in [0.0, 1.0]
    var intensity: Float
    /// Frequency in Hz
    var frequency: Float
    /// Duration in milliseconds
    var durationMs: UInt32
}

// MARK: - HapticController
@MainActor
final class HapticController {
    private var engine: CHHapticEngine?

    init() {
        guard CHHapticEngine.capabilitiesForHardware().supportsHaptics else { return }
        do {
            engine = try CHHapticEngine()
            try engine?.start()
            engine?.resetHandler = { [weak self] in
                try? self?.engine?.start()
            }
            engine?.stoppedHandler = { reason in
                // Engine stopped (e.g. audio session interrupted).
            }
        } catch {
            engine = nil
        }
    }

    // MARK: - Public API

    /// Trigger a haptic pattern with the specified parameters.
    func trigger(_ pattern: HapticPattern) {
        guard let engine else { return }
        do {
            let hapticEvent = CHHapticEvent(
                eventType: .hapticContinuous,
                parameters: [
                    CHHapticEventParameter(
                        parameterID: .hapticIntensity,
                        value: pattern.intensity
                    ),
                    CHHapticEventParameter(
                        parameterID: .hapticSharpness,
                        value: pattern.frequency / 1000.0
                    ),
                ],
                relativeTime: 0,
                duration: TimeInterval(pattern.durationMs) / 1000.0
            )
            let hapticPattern = try CHHapticPattern(events: [hapticEvent], parameters: [])
            let player = try engine.makePlayer(with: hapticPattern)
            try player.start(atTime: CHHapticTimeImmediate)
        } catch {
            // Haptic unavailable — fail silently.
        }
    }

    /// Trigger an emotion-proportional pulse for an incoming message.
    ///
    /// Requirement 13, AC 1: intensity reflects emotional weight.
    func triggerMessagePulse(valence: Float, arousal: Float) {
        let intensity = max(0.3, (valence + 1.0) / 2.0 * arousal)
        let frequency: Float = valence > 0 ? 250 : 100  // warm vs cold
        trigger(HapticPattern(intensity: intensity, frequency: frequency, durationMs: 120))
    }

    /// Trigger the sustained Relic-forged vibration (Requirement 13, AC 3).
    func triggerRelicForged() {
        guard let engine else { return }
        do {
            // Multi-phase relic forge: build-up, peak, fade.
            let buildUp = CHHapticEvent(
                eventType: .hapticContinuous,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: 0.3),
                    CHHapticEventParameter(parameterID: .hapticSharpness,  value: 0.1),
                ],
                relativeTime: 0,
                duration: 0.4
            )
            let peak = CHHapticEvent(
                eventType: .hapticContinuous,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: 1.0),
                    CHHapticEventParameter(parameterID: .hapticSharpness,  value: 0.8),
                ],
                relativeTime: 0.4,
                duration: 0.5
            )
            let fade = CHHapticEvent(
                eventType: .hapticContinuous,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: 0.4),
                    CHHapticEventParameter(parameterID: .hapticSharpness,  value: 0.2),
                ],
                relativeTime: 0.9,
                duration: 0.3
            )
            let hapticPattern = try CHHapticPattern(events: [buildUp, peak, fade], parameters: [])
            let player = try engine.makePlayer(with: hapticPattern)
            try player.start(atTime: CHHapticTimeImmediate)
        } catch {}
    }

    /// Trigger a Dream Map terrain change feedback (Requirement 13, AC 4).
    func triggerDreamMapEvent(_ event: DreamMapEvent) {
        switch event.eventType {
        case "volcanic":
            trigger(HapticPattern(intensity: 0.9, frequency: 80, durationMs: 400))
        case "celestial":
            trigger(HapticPattern(intensity: 0.6, frequency: 400, durationMs: 200))
        case "flow_state":
            triggerFlowState(1.0)
        default:
            trigger(HapticPattern(intensity: 0.3, frequency: 150, durationMs: 100))
        }
    }

    /// Trigger a Flow State synchronisation pulse (Requirement 13, AC 5).
    ///
    /// The intensity scales with the physiological sync level.
    func triggerFlowState(_ syncLevel: Float) {
        guard let engine else { return }
        do {
            // Dual-pulse: two peaks mirroring a shared heartbeat.
            let pulse1 = CHHapticEvent(
                eventType: .hapticTransient,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: syncLevel),
                    CHHapticEventParameter(parameterID: .hapticSharpness,  value: 0.5),
                ],
                relativeTime: 0
            )
            let pulse2 = CHHapticEvent(
                eventType: .hapticTransient,
                parameters: [
                    CHHapticEventParameter(parameterID: .hapticIntensity, value: syncLevel * 0.7),
                    CHHapticEventParameter(parameterID: .hapticSharpness,  value: 0.3),
                ],
                relativeTime: 0.3
            )
            let hapticPattern = try CHHapticPattern(events: [pulse1, pulse2], parameters: [])
            let player = try engine.makePlayer(with: hapticPattern)
            try player.start(atTime: CHHapticTimeImmediate)
        } catch {}
    }
}

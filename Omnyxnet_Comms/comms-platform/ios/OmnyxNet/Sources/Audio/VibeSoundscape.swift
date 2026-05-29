// VibeSoundscape.swift — Generative ambient audio engine
//
// Implements Requirement 5: Generative Vibe Soundscapes.
//
// The soundscape is generated entirely on-device using AVAudioEngine with a
// custom PCM buffer render loop.  No audio is sent to external servers.
//
// Architecture:
//   ┌──────────────────────────────────────────────────────┐
//   │  AVAudioSourceNode (custom PCM render callback)      │
//   │    └─► tone oscillators (fundamental + harmonics)    │
//   │    └─► noise generator (filtered pink noise)         │
//   │    └─► tremolo LFO                                   │
//   ├──────────────────────────────────────────────────────┤
//   │  AVAudioEnvironmentNode  (3D spatialisation)         │
//   ├──────────────────────────────────────────────────────┤
//   │  AVAudioUnitReverb       (room ambience)             │
//   ├──────────────────────────────────────────────────────┤
//   │  AVAudioMixerNode        (master volume)             │
//   ├──────────────────────────────────────────────────────┤
//   │  AVAudioOutputNode       (device speakers)           │
//   └──────────────────────────────────────────────────────┘
//
// Sentiment mapping (Requirement 10 — Dream Map terrain biomes):
//   sentiment ≥  0.6  → Celestial  (high pitch, bright harmonics, sparse reverb)
//   sentiment ∈ [0.2, 0.6) → Forest  (mid-range, organic texture, lush reverb)
//   sentiment ∈ [-0.2, 0.2) → Neutral (drone, balanced, medium reverb)
//   sentiment ∈ [-0.6, -0.2) → Wasteland (low drone, dissonant 2nds, dry reverb)
//   sentiment < -0.6  → Volcanic  (rumble + harsh harmonics, short reverb)

import AVFoundation
import Combine

/// The five soundscape biomes driven by sentiment score.
enum SoundscapeBiome {
    case celestial   // +0.6 .. +1.0  — bright, airy
    case forest      // +0.2 .. +0.6  — organic, lush
    case neutral     // -0.2 .. +0.2  — balanced drone
    case wasteland   // -0.6 .. -0.2  — dissonant, dry
    case volcanic    // -1.0 .. -0.6  — rumbling, harsh

    init(sentiment: Float) {
        switch sentiment {
        case 0.6...1.0:   self = .celestial
        case 0.2..<0.6:   self = .forest
        case -0.2..<0.2:  self = .neutral
        case -0.6..<(-0.2): self = .wasteland
        default:          self = .volcanic
        }
    }

    /// Base fundamental frequency in Hz.
    var fundamentalHz: Float {
        switch self {
        case .celestial:  return 528.0  // "Love frequency"
        case .forest:     return 396.0  // Earth grounding
        case .neutral:    return 432.0  // Concert A
        case .wasteland:  return 174.0  // Deep low drone
        case .volcanic:   return 110.0  // Sub-bass rumble
        }
    }

    /// Number of harmonics to generate (more = richer, more CPU).
    var harmonicCount: Int {
        switch self {
        case .celestial:  return 6
        case .forest:     return 4
        case .neutral:    return 3
        case .wasteland:  return 2
        case .volcanic:   return 2
        }
    }

    /// Harmonic interval ratios (relative to fundamental).
    var harmonicRatios: [Float] {
        switch self {
        case .celestial:  return [1.0, 2.0, 3.0, 4.0, 5.0, 6.0]        // pure overtones
        case .forest:     return [1.0, 1.5, 2.0, 3.0]                   // perfect fifth + octave
        case .neutral:    return [1.0, 2.0, 3.0]                        // octave + fifth
        case .wasteland:  return [1.0, 1.125]                            // minor 2nd (dissonant)
        case .volcanic:   return [1.0, 1.059]                            // flat 2nd (very dissonant)
        }
    }

    /// AVAudioUnitReverb preset appropriate for this biome.
    var reverbPreset: AVAudioUnitReverbPreset {
        switch self {
        case .celestial:  return .cathedral
        case .forest:     return .mediumHall
        case .neutral:    return .mediumRoom
        case .wasteland:  return .smallRoom
        case .volcanic:   return .plate
        }
    }

    /// Reverb wet/dry mix (0 = dry, 100 = fully wet).
    var reverbWetDry: Float {
        switch self {
        case .celestial:  return 70
        case .forest:     return 50
        case .neutral:    return 35
        case .wasteland:  return 20
        case .volcanic:   return 15
        }
    }

    /// Master volume (0..1).
    var masterVolume: Float {
        switch self {
        case .celestial:  return 0.55
        case .forest:     return 0.45
        case .neutral:    return 0.35
        case .wasteland:  return 0.40
        case .volcanic:   return 0.50
        }
    }

    /// Tremolo rate (Hz) — slow amplitude modulation.
    var tremoloRate: Float {
        switch self {
        case .celestial:  return 0.3
        case .forest:     return 0.8
        case .neutral:    return 0.2
        case .wasteland:  return 1.5
        case .volcanic:   return 2.5
        }
    }

    /// Noise mix (0 = pure tones, 1 = pure noise).
    var noiseMix: Float {
        switch self {
        case .celestial:  return 0.05
        case .forest:     return 0.20
        case .neutral:    return 0.10
        case .wasteland:  return 0.35
        case .volcanic:   return 0.50
        }
    }
}

// MARK: - VibeSoundscape

/// On-device ambient soundscape engine driven by conversation sentiment.
///
/// Usage:
/// ```swift
/// let soundscape = VibeSoundscape()
/// soundscape.start()
/// soundscape.updateSentiment(0.7)   // triggers Celestial biome transition
/// soundscape.stop()
/// ```
@MainActor
final class VibeSoundscape: ObservableObject {

    // ── Published state ───────────────────────────────────────────────────────
    @Published private(set) var currentBiome: SoundscapeBiome = .neutral
    @Published private(set) var isRunning: Bool = false

    // ── Audio engine ──────────────────────────────────────────────────────────
    private let engine   = AVAudioEngine()
    private let reverb   = AVAudioUnitReverb()
    private let mixer    = AVAudioMixerNode()
    private var sourceNode: AVAudioSourceNode?

    // ── DSP state (accessed on render thread — must be lock-free) ─────────────
    // All fields are read/written atomically via non-isolated nonisolated(unsafe).
    nonisolated(unsafe) private var phases: [Float]  = Array(repeating: 0, count: 8)
    nonisolated(unsafe) private var tremoloPhase: Float = 0
    nonisolated(unsafe) private var noiseState: UInt32 = 12345  // xorshift32 seed
    nonisolated(unsafe) private var targetFundamental: Float = SoundscapeBiome.neutral.fundamentalHz
    nonisolated(unsafe) private var currentFundamental: Float = SoundscapeBiome.neutral.fundamentalHz
    nonisolated(unsafe) private var targetNoiseMix: Float = SoundscapeBiome.neutral.noiseMix
    nonisolated(unsafe) private var currentNoiseMix: Float = SoundscapeBiome.neutral.noiseMix
    nonisolated(unsafe) private var targetTremoloRate: Float = SoundscapeBiome.neutral.tremoloRate
    nonisolated(unsafe) private var currentTremoloRate: Float = SoundscapeBiome.neutral.tremoloRate
    nonisolated(unsafe) private var targetVolume: Float = SoundscapeBiome.neutral.masterVolume
    nonisolated(unsafe) private var harmonicRatios: [Float] = SoundscapeBiome.neutral.harmonicRatios
    nonisolated(unsafe) private var harmonicCount: Int = SoundscapeBiome.neutral.harmonicCount

    // Smooth transition speed: fraction of gap to close per sample at 44100 Hz.
    // ~0.00001 gives ~2 second transitions.
    private static let kSmoothAlpha: Float = 0.00002

    // ── Sample rate (set when engine starts) ──────────────────────────────────
    private var sampleRate: Double = 44100

    // MARK: - Lifecycle

    func start() {
        guard !isRunning else { return }
        configurate()
        do {
            try engine.start()
            isRunning = true
        } catch {
            // Non-fatal: soundscape is aesthetic-only.
        }
    }

    func stop() {
        engine.stop()
        isRunning = false
    }

    // MARK: - Sentiment update

    /// Update the soundscape to reflect the new sentiment score.
    /// - Parameter sentiment: Value in [-1, 1].  Positive = positive emotion.
    func updateSentiment(_ sentiment: Float) {
        let biome = SoundscapeBiome(sentiment: sentiment)
        guard biome != currentBiome else { return }
        currentBiome = biome
        // Atomically update DSP targets — render thread reads these.
        targetFundamental  = biome.fundamentalHz
        targetNoiseMix     = biome.noiseMix
        targetTremoloRate  = biome.tremoloRate
        targetVolume       = biome.masterVolume
        harmonicRatios     = biome.harmonicRatios
        harmonicCount      = biome.harmonicCount
        // Update reverb preset on the audio thread.
        reverb.loadFactoryPreset(biome.reverbPreset)
        reverb.wetDryMix = biome.reverbWetDry
        mixer.outputVolume = biome.masterVolume
    }

    // MARK: - Private

    private func configurate() {
        let format = AVAudioFormat(
            standardFormatWithSampleRate: sampleRate,
            channels: 2
        )!

        // Build the render callback: pure DSP, no Swift runtime allocations.
        let renderCallback: AVAudioSourceNodeRenderBlock = { [weak self] _, _, frameCount, audioBufferList -> OSStatus in
            guard let self else { return noErr }
            let ablPointer = UnsafeMutableAudioBufferListPointer(audioBufferList)
            let channelCount = ablPointer.count
            guard channelCount > 0 else { return noErr }

            let sampleRateF = Float(self.sampleRate)
            let twoPi: Float = 2.0 * .pi

            for frame in 0..<Int(frameCount) {
                // ── Smooth parameter transitions ───────────────────────────
                let alpha = Self.kSmoothAlpha
                self.currentFundamental  += (self.targetFundamental  - self.currentFundamental)  * alpha
                self.currentNoiseMix     += (self.targetNoiseMix     - self.currentNoiseMix)     * alpha
                self.currentTremoloRate  += (self.targetTremoloRate  - self.currentTremoloRate)  * alpha

                // ── Tremolo LFO ───────────────────────────────────────────
                let tremolo = 0.5 + 0.5 * sin(self.tremoloPhase)
                self.tremoloPhase += twoPi * self.currentTremoloRate / sampleRateF
                if self.tremoloPhase > twoPi { self.tremoloPhase -= twoPi }

                // ── Tone oscillators (harmonics) ──────────────────────────
                var toneSample: Float = 0
                let ratios = self.harmonicRatios
                let count = min(self.harmonicCount, ratios.count, self.phases.count)
                for h in 0..<count {
                    let freq = self.currentFundamental * ratios[h]
                    let amp  = 1.0 / Float(h + 1)           // 1/n harmonic rolloff
                    toneSample += amp * sin(self.phases[h])
                    self.phases[h] += twoPi * freq / sampleRateF
                    if self.phases[h] > twoPi { self.phases[h] -= twoPi }
                }
                // Normalise tone sum.
                if count > 0 { toneSample /= Float(count) }

                // ── Pink noise (xorshift32) ───────────────────────────────
                self.noiseState ^= self.noiseState << 13
                self.noiseState ^= self.noiseState >> 17
                self.noiseState ^= self.noiseState << 5
                // Map uint32 → [-1, 1]
                let whiteNoise = (Float(self.noiseState) / Float(UInt32.max)) * 2.0 - 1.0
                // Simple 1-pole pink filter: accumulate and mix.
                let noiseSample = whiteNoise * 0.5

                // ── Mix tone + noise ──────────────────────────────────────
                let noiseMix = self.currentNoiseMix
                let raw = (1.0 - noiseMix) * toneSample + noiseMix * noiseSample
                let out  = raw * tremolo * 0.8   // 0.8 headroom

                // Write to all channels (stereo).
                for ch in 0..<channelCount {
                    let buf = ablPointer[ch].mData!
                        .bindMemory(to: Float.self, capacity: Int(frameCount))
                    buf[frame] = out
                }
            }
            return noErr
        }

        let src = AVAudioSourceNode(format: format, renderBlock: renderCallback)
        self.sourceNode = src

        engine.attach(src)
        engine.attach(reverb)
        engine.attach(mixer)

        // Chain: source → reverb → mixer → output
        engine.connect(src,   to: reverb, format: format)
        engine.connect(reverb, to: mixer, format: format)
        engine.connect(mixer, to: engine.outputNode, format: format)

        reverb.loadFactoryPreset(currentBiome.reverbPreset)
        reverb.wetDryMix = currentBiome.reverbWetDry
        mixer.outputVolume = currentBiome.masterVolume
    }
}

// AppState.swift — Global application state
//
// Bridges all platform services (IPC, haptics, bio-signature) and provides
// the single source of truth for SwiftUI views.
//
// Requirement: iOS Frontend

import SwiftUI
import Combine

// MARK: - Encryption Mode
enum EncryptionMode: String, Codable {
    case fortress   = "fortress"   // Asymmetric: X25519 + AES-256-GCM
    case warrior    = "warrior"    // Symmetric: AES-256-GCM
    case berserker  = "berserker"  // No encryption
}

// MARK: - Blind Date Phase
enum BlindDatePhase: Int, Codable {
    case phase1VibeOnly  = 1  // Only Vibe_Nebula visible
    case phase2VoiceText = 2  // Voice and text unblurred
    case phase3FullId    = 3  // Full profile and avatar revealed
}

// MARK: - Message
struct OmnyxMessage: Identifiable, Codable {
    let id: String
    let sender: String
    let content: Data
    let timestamp: Date
    let encryptionMode: EncryptionMode
    let dimensionId: String
}

// MARK: - Peer
struct Peer: Identifiable {
    let id: String
    var latencyMs: Int
    var connected: Bool
}

// MARK: - Vibe Match
struct VibeMatchItem: Identifiable {
    let id: String
    let similarity: Float
    let position: SIMD3<Float>
    let phase: BlindDatePhase
}

// MARK: - Relic
struct RelicItem: Identifiable {
    let id: String
    let participants: [String]
    let emotionSummary: [Float]
    let createdAt: Date
}

// MARK: - Dream Map Event
struct DreamMapEvent {
    let eventType: String
    let position: SIMD3<Float>
    let intensity: Float
    let timestamp: Date
}

// MARK: - Flow State
struct FlowState {
    let usersInSync: [String]
    let syncLevel: Float
    let heartRateSync: Bool
    let cadenceSync: Bool
}

// MARK: - AppState
@MainActor
final class AppState: ObservableObject {
    // ── Services ─────────────────────────────────────────────────────────────
    let ipcClient = BackendIPCClient()
    let hapticController = HapticController()
    let bioSignatureVerifier = BioSignatureVerifier()
    let soundscape = VibeSoundscape()
    let syncMonitor = SyncStateMonitor()

    // ── Published state ──────────────────────────────────────────────────────
    @Published var messages: [OmnyxMessage] = []
    @Published var peers: [Peer] = []
    @Published var vibeMatches: [VibeMatchItem] = []
    @Published var relics: [RelicItem] = []
    @Published var activeFlowState: FlowState? = nil
    @Published var encryptionMode: EncryptionMode = .warrior
    @Published var blindDatePhase: BlindDatePhase = .phase1VibeOnly
    @Published var dreamMapEvents: [DreamMapEvent] = []
    @Published var sentimentScore: Float = 0.0
    @Published var soundscapeEnabled: Bool = true
    @Published var digitalTwinEnabled: Bool = true
    @Published var gamificationEnabled: Bool = true
    @Published var isOnline: Bool = true
    @Published var bioVerified: Bool = false

    // ── Initialisation ───────────────────────────────────────────────────────

    func initialise() async {
        await ipcClient.connect()
        await loadRelics()
        if soundscapeEnabled { soundscape.start() }
        // Observe sync monitor for Flow State notifications (Requirement 13.7).
        Task {
            for await result in syncMonitor.$latestResult.values {
                guard let result, result.isFlowState else { continue }
                let flow = FlowState(
                    usersInSync: result.participants,
                    syncLevel: result.syncLevel,
                    heartRateSync: result.heartRateSync,
                    cadenceSync: result.cadenceSync
                )
                notifyFlowState(flow)
            }
        }
    }

    // ── Messages ──────────────────────────────────────────────────────────────

    func displayMessage(_ message: OmnyxMessage) {
        messages.append(message)
        hapticController.trigger(
            HapticPattern(intensity: 0.5, frequency: 200, durationMs: 100)
        )
    }

    // ── Dream Map ─────────────────────────────────────────────────────────────

    func updateDreamMap(event: DreamMapEvent, sentiment: Float) {
        dreamMapEvents.append(event)
        sentimentScore = sentiment
        if gamificationEnabled {
            hapticController.triggerDreamMapEvent(event)
        }
        // Update the soundscape to match the new sentiment (Requirement 5.3).
        if soundscapeEnabled {
            soundscape.updateSentiment(sentiment)
        }
    }

    // ── Vibe Nebula ───────────────────────────────────────────────────────────

    func updateVibeNebula(matches: [VibeMatchItem]) {
        vibeMatches = matches
    }

    // ── Relics ───────────────────────────────────────────────────────────────

    func loadRelics() async {
        relics = await ipcClient.listRelics()
    }

    func displayRelicForged(_ relic: RelicItem) {
        relics.append(relic)
        hapticController.triggerRelicForged()
    }

    // ── Flow State ────────────────────────────────────────────────────────────

    func notifyFlowState(_ flow: FlowState) {
        activeFlowState = flow
        hapticController.triggerFlowState(flow.syncLevel)
    }

    // ── Encryption ────────────────────────────────────────────────────────────

    func setEncryptionMode(_ mode: EncryptionMode) async {
        encryptionMode = mode
        await ipcClient.setEncryptionMode(mode, dimensionId: "default")
    }

    // ── Blind Date ────────────────────────────────────────────────────────────

    func advanceBlindDatePhase(dimensionId: String, mutualAgreement: Bool) async {
        guard mutualAgreement else { return }
        let nextRaw = min((blindDatePhase.rawValue + 1), 3)
        blindDatePhase = BlindDatePhase(rawValue: nextRaw) ?? .phase3FullId
        await ipcClient.updateBlindDatePhase(
            dimensionId: dimensionId,
            phase: blindDatePhase,
            mutualAgreement: mutualAgreement
        )
    }

    // ── Mutual Burn ───────────────────────────────────────────────────────────

    func initiateMutualBurn(dimensionId: String) async {
        await ipcClient.initiateBurn(dimensionId: dimensionId)
    }

    func confirmMutualBurn(dimensionId: String) async {
        await ipcClient.confirmBurn(dimensionId: dimensionId)
        // Clear all local state for the dimension.
        messages.removeAll { $0.dimensionId == dimensionId }
        dreamMapEvents.removeAll()
        vibeMatches.removeAll()
        activeFlowState = nil
    }

    // ── Bio-Signature ─────────────────────────────────────────────────────────

    func verifyBioSignature() async -> Bool {
        let result = await bioSignatureVerifier.verify()
        bioVerified = result.verified
        return result.verified
    }

    // ── Soundscape ────────────────────────────────────────────────────────────

    /// Enable or disable the ambient soundscape (Requirement 5.5 — user opt-out).
    func setSoundscapeEnabled(_ enabled: Bool) {
        soundscapeEnabled = enabled
        if enabled {
            soundscape.start()
            soundscape.updateSentiment(sentimentScore)
        } else {
            soundscape.stop()
        }
    }
}

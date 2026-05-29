// DigitalTwinView.swift — Digital Twin configuration and monitoring UI
//
// Implements Requirement 6: Digital Twin Offline Proxy.
//
// Shows:
//   - Enable/disable toggle (Requirement 6.8)
//   - Clear mandatory disclaimer that this is an AI proxy (Requirement 6.7)
//   - Persona bounds sliders (formality, verbosity, response depth)
//   - Offline interaction history (last N interactions while user was away)
//   - Current learning stats (vocabulary size, tone model accuracy)

import SwiftUI
import Combine

// MARK: - PersonaBounds

/// Configurable personality parameters for the Digital Twin.
struct PersonaBounds: Codable {
    /// 0 = very casual, 1 = very formal.
    var formality: Double = 0.5
    /// 0 = terse, 1 = verbose.
    var verbosity: Double = 0.4
    /// 0 = surface-level, 1 = deep analytical responses.
    var responseDepth: Double = 0.5
    /// Whether the twin can ask clarifying questions.
    var allowClarifyingQuestions: Bool = true
    /// Maximum response length in tokens.
    var maxResponseTokens: Int = 128
}

// MARK: - OfflineInteraction

/// A single interaction that occurred while the user was offline.
struct OfflineInteraction: Identifiable, Codable {
    let id: String
    let timestamp: Date
    let incomingMessage: String
    /// The Digital Twin's response (always clearly labelled as AI).
    let twinResponse: String
    let remoteUserId: String
}

// ── Named constants ───────────────────────────────────────────────────────────
private enum AIMessageType {
    static let getTwinHistory = "get_twin_history"
    static let getTwinStats   = "get_twin_stats"
    static let setTwinPersona = "set_twin_persona"
}

// MARK: - DigitalTwinViewModel

@MainActor
final class DigitalTwinViewModel: ObservableObject {
    @Published var personaBounds = PersonaBounds()
    @Published var offlineHistory: [OfflineInteraction] = []
    @Published var vocabularySize: Int = 0
    @Published var toneAccuracy: Double = 0.0

    private let ipcClient: BackendIPCClient

    init(ipcClient: BackendIPCClient) {
        self.ipcClient = ipcClient
    }

    func loadHistory() async {
        // Fetch offline interactions from the Python IPC server (GET_TWIN_HISTORY).
        struct HistoryRequest: Encodable { let type: String; let limit: Int }
        guard let payload = try? JSONEncoder().encode(
            HistoryRequest(type: AIMessageType.getTwinHistory, limit: 50)
        ) else { return }
        if let response = await ipcClient.sendAIRequest(payload: payload),
           let decoded = try? JSONDecoder().decode([OfflineInteraction].self, from: response) {
            offlineHistory = decoded
        }
    }

    func loadStats() async {
        struct StatsRequest: Encodable { let type: String }
        guard let payload = try? JSONEncoder().encode(
            StatsRequest(type: AIMessageType.getTwinStats)
        ) else { return }
        if let response = await ipcClient.sendAIRequest(payload: payload),
           let json = try? JSONSerialization.jsonObject(with: response) as? [String: Any] {
            vocabularySize = json["vocab_size"] as? Int ?? 0
            toneAccuracy   = json["tone_accuracy"] as? Double ?? 0.0
        }
    }

    func savePersonaBounds() async {
        struct PersonaRequest: Encodable {
            let type: String
            let bounds: PersonaBounds
        }
        guard let payload = try? JSONEncoder().encode(
            PersonaRequest(type: AIMessageType.setTwinPersona, bounds: personaBounds)
        ) else { return }
        _ = await ipcClient.sendAIRequest(payload: payload)
    }
}

// MARK: - DigitalTwinView

/// Full-screen configuration view for the Digital Twin.
struct DigitalTwinView: View {
    @EnvironmentObject private var appState: AppState
    @StateObject private var vm: DigitalTwinViewModel
    @State private var showDisclaimerSheet = false

    init(ipcClient: BackendIPCClient) {
        _vm = StateObject(wrappedValue: DigitalTwinViewModel(ipcClient: ipcClient))
    }

    var body: some View {
        NavigationStack {
            List {
                // ── Disclaimer (always shown — Requirement 6.7) ───────────────
                Section {
                    disclaimerBanner
                }

                // ── Enable toggle ─────────────────────────────────────────────
                Section("Status") {
                    Toggle("Digital Twin Active", isOn: Binding(
                        get: { appState.digitalTwinEnabled },
                        set: { appState.digitalTwinEnabled = $0 }
                    ))
                    .tint(.purple)

                    if appState.digitalTwinEnabled {
                        Label("Twin is active and learning from your conversations",
                              systemImage: "brain.head.profile")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    } else {
                        Label("Twin is disabled — contacts cannot reach your proxy",
                              systemImage: "nosign")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }

                // ── Learning stats ────────────────────────────────────────────
                Section("Model Stats") {
                    LabeledContent("Vocabulary size") {
                        Text("\(vm.vocabularySize) tokens")
                            .foregroundStyle(.secondary)
                    }
                    LabeledContent("Tone accuracy") {
                        Text("\(Int(vm.toneAccuracy * 100))%")
                            .foregroundStyle(vm.toneAccuracy > 0.8 ? .green : .orange)
                    }
                }

                // ── Persona bounds ────────────────────────────────────────────
                Section("Persona Bounds") {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Formality").font(.subheadline)
                        Text("Casual ←→ Formal").font(.caption).foregroundStyle(.secondary)
                        Slider(value: $vm.personaBounds.formality, in: 0...1, step: 0.05)
                            .tint(.purple)
                            .onChange(of: vm.personaBounds.formality) { Task { await vm.savePersonaBounds() } }
                    }

                    VStack(alignment: .leading, spacing: 4) {
                        Text("Verbosity").font(.subheadline)
                        Text("Brief ←→ Detailed").font(.caption).foregroundStyle(.secondary)
                        Slider(value: $vm.personaBounds.verbosity, in: 0...1, step: 0.05)
                            .tint(.purple)
                            .onChange(of: vm.personaBounds.verbosity) { Task { await vm.savePersonaBounds() } }
                    }

                    VStack(alignment: .leading, spacing: 4) {
                        Text("Response Depth").font(.subheadline)
                        Text("Surface ←→ Analytical").font(.caption).foregroundStyle(.secondary)
                        Slider(value: $vm.personaBounds.responseDepth, in: 0...1, step: 0.05)
                            .tint(.purple)
                            .onChange(of: vm.personaBounds.responseDepth) { Task { await vm.savePersonaBounds() } }
                    }

                    Toggle("Allow clarifying questions", isOn: $vm.personaBounds.allowClarifyingQuestions)
                        .tint(.purple)
                        .onChange(of: vm.personaBounds.allowClarifyingQuestions) { Task { await vm.savePersonaBounds() } }

                    Stepper(
                        "Max response: \(vm.personaBounds.maxResponseTokens) tokens",
                        value: $vm.personaBounds.maxResponseTokens,
                        in: 32...512,
                        step: 32
                    )
                    .onChange(of: vm.personaBounds.maxResponseTokens) { Task { await vm.savePersonaBounds() } }
                }

                // ── Offline interaction history ───────────────────────────────
                Section("Offline Interaction History") {
                    if vm.offlineHistory.isEmpty {
                        Text("No offline interactions yet.")
                            .foregroundStyle(.secondary)
                            .font(.caption)
                    } else {
                        ForEach(vm.offlineHistory) { interaction in
                            OfflineInteractionRow(interaction: interaction)
                        }
                    }
                }
            }
            .navigationTitle("Digital Twin")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Disclaimer") { showDisclaimerSheet = true }
                        .font(.caption)
                }
            }
            .sheet(isPresented: $showDisclaimerSheet) {
                DisclaimerSheet()
            }
            .task {
                await vm.loadHistory()
                await vm.loadStats()
            }
        }
    }

    // MARK: - Subviews

    private var disclaimerBanner: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "exclamationmark.triangle.fill")
                .foregroundStyle(.orange)
                .font(.title3)
            VStack(alignment: .leading, spacing: 4) {
                Text("AI Proxy Active")
                    .font(.headline)
                    .foregroundStyle(.orange)
                Text("When you are offline, your Digital Twin AI will respond on your behalf. " +
                     "Contacts are always told they are speaking with an AI proxy, not the real you. " +
                     "The twin cannot make commitments or share sensitive information.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 4)
    }
}

// MARK: - OfflineInteractionRow

private struct OfflineInteractionRow: View {
    let interaction: OfflineInteraction

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(interaction.remoteUserId)
                    .font(.subheadline).bold()
                Spacer()
                Text(interaction.timestamp, style: .relative)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Text("↓ \(interaction.incomingMessage)")
                .font(.caption)
                .foregroundStyle(.primary)
                .lineLimit(2)
            HStack {
                Image(systemName: "brain")
                    .foregroundStyle(.purple)
                    .font(.caption)
                Text("↑ \(interaction.twinResponse)")
                    .font(.caption)
                    .foregroundStyle(.purple)
                    .lineLimit(2)
            }
        }
        .padding(.vertical, 4)
    }
}

// MARK: - DisclaimerSheet

private struct DisclaimerSheet: View {
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                        .font(.largeTitle)
                        .frame(maxWidth: .infinity)

                    Text("Digital Twin Disclaimer")
                        .font(.title2).bold()
                        .frame(maxWidth: .infinity)

                    Group {
                        Text("What is the Digital Twin?")
                            .font(.headline)
                        Text("The Digital Twin is an on-device AI model that learns your communication style, vocabulary, and response patterns while you are online. When you go offline, it can respond to basic messages on your behalf.")

                        Text("What the Digital Twin WILL do:")
                            .font(.headline)
                        BulletList(items: [
                            "Respond to messages in your approximate communication style",
                            "Clearly identify itself as an AI proxy in every message",
                            "Provide you with a summary when you come back online",
                            "Operate entirely on your device — no cloud processing"
                        ])

                        Text("What the Digital Twin will NEVER do:")
                            .font(.headline)
                        BulletList(items: [
                            "Make commitments on your behalf",
                            "Share sensitive information or personal data",
                            "Impersonate you without disclosing it is an AI",
                            "Send data to external servers"
                        ])
                    }
                    .foregroundStyle(.primary)
                }
                .padding()
            }
            .navigationTitle("Disclaimer")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Done") { dismiss() }
                }
            }
        }
    }
}

private struct BulletList: View {
    let items: [String]
    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            ForEach(items, id: \.self) { item in
                HStack(alignment: .top, spacing: 6) {
                    Text("•")
                    Text(item)
                }
                .font(.subheadline)
            }
        }
    }
}

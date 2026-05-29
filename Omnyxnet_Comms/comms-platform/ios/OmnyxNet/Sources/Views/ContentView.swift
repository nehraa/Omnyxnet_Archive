// ContentView.swift — Main SwiftUI content view
// Assembles all platform features into the top-level tab structure.

import SwiftUI

struct ContentView: View {
    @EnvironmentObject var appState: AppState
    @State private var selectedTab: Tab = .vibe

    enum Tab {
        case vibe, dreamMap, messages, relics, settings
    }

    var body: some View {
        Group {
            if !appState.bioVerified {
                BioVerificationGateView()
            } else {
                TabView(selection: $selectedTab) {
                    NavigationStack {
                        VibeNebulaView(
                            matches: appState.vibeMatches,
                            currentPhase: appState.blindDatePhase,
                            onMatchSelected: { match in
                                Task { await appState.advanceBlindDatePhase(
                                    dimensionId: match.id,
                                    mutualAgreement: true
                                )}
                            }
                        )
                        .ignoresSafeArea()
                        .navigationTitle("Vibe Nebula")
                        .toolbar { encryptionModeToolbarItem }
                    }
                    .tabItem { Label("Vibe", systemImage: "sparkles") }
                    .tag(Tab.vibe)

                    NavigationStack {
                        DreamMapView(
                            sentimentScore: appState.sentimentScore,
                            events: appState.dreamMapEvents
                        )
                        .ignoresSafeArea()
                        .navigationTitle("Dream Map")
                    }
                    .tabItem { Label("Dream Map", systemImage: "map.fill") }
                    .tag(Tab.dreamMap)

                    NavigationStack {
                        MessagesView()
                    }
                    .tabItem { Label("Messages", systemImage: "bubble.left.and.bubble.right.fill") }
                    .tag(Tab.messages)

                    NavigationStack {
                        RelicsView()
                    }
                    .tabItem { Label("Relics", systemImage: "seal.fill") }
                    .tag(Tab.relics)

                    NavigationStack {
                        SettingsView()
                    }
                    .tabItem { Label("Settings", systemImage: "gearshape.fill") }
                    .tag(Tab.settings)
                }
                .accentColor(.purple)
            }
        }
    }

    private var encryptionModeToolbarItem: some ToolbarContent {
        ToolbarItem(placement: .navigationBarTrailing) {
            Menu {
                Button("Fortress (Asymmetric)") {
                    Task { await appState.setEncryptionMode(.fortress) }
                }
                Button("Warrior (Symmetric)") {
                    Task { await appState.setEncryptionMode(.warrior) }
                }
                Button("Berserker (None)") {
                    Task { await appState.setEncryptionMode(.berserker) }
                }
            } label: {
                Image(systemName: encryptionIcon)
                    .foregroundColor(encryptionColor)
            }
        }
    }

    private var encryptionIcon: String {
        switch appState.encryptionMode {
        case .fortress:  return "lock.shield.fill"
        case .warrior:   return "lock.fill"
        case .berserker: return "lock.open.fill"
        }
    }

    private var encryptionColor: Color {
        switch appState.encryptionMode {
        case .fortress:  return .green
        case .warrior:   return .yellow
        case .berserker: return .red
        }
    }
}

// MARK: - Bio Verification Gate
struct BioVerificationGateView: View {
    @EnvironmentObject var appState: AppState
    @State private var isVerifying = false
    @State private var verificationFailed = false

    var body: some View {
        VStack(spacing: 32) {
            Image(systemName: "eye.circle.fill")
                .font(.system(size: 80))
                .foregroundColor(.purple)

            Text("OmnyxNet")
                .font(.largeTitle.bold())
            Text("Bio-Signature Verification Required")
                .font(.subheadline)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            if isVerifying {
                ProgressView("Verifying…")
            } else {
                Button(action: startVerification) {
                    Label("Begin Verification", systemImage: "faceid")
                        .font(.headline)
                        .padding(.horizontal, 32)
                        .padding(.vertical, 14)
                        .background(.purple)
                        .foregroundColor(.white)
                        .cornerRadius(16)
                }
            }

            if verificationFailed {
                Text("Verification failed. Please try again.")
                    .foregroundColor(.red)
            }
        }
        .padding(32)
    }

    private func startVerification() {
        isVerifying = true
        verificationFailed = false
        Task {
            let passed = await appState.verifyBioSignature()
            isVerifying = false
            if !passed { verificationFailed = true }
        }
    }
}

// MARK: - Messages View
struct MessagesView: View {
    @EnvironmentObject var appState: AppState

    var body: some View {
        List {
            if appState.messages.isEmpty {
                ContentUnavailableView(
                    "No Messages",
                    systemImage: "bubble.left",
                    description: Text("Messages appear here when peers communicate with you.")
                )
            } else {
                ForEach(appState.messages) { msg in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(msg.sender).bold()
                            Spacer()
                            Image(systemName: encryptionIcon(msg.encryptionMode))
                                .foregroundColor(encryptionColor(msg.encryptionMode))
                                .font(.caption)
                        }
                        Text(String(data: msg.content, encoding: .utf8) ?? "(binary)")
                            .foregroundColor(.secondary)
                            .lineLimit(2)
                        Text(msg.timestamp, style: .time)
                            .font(.caption2)
                            .foregroundColor(.tertiary)
                    }
                }
            }
        }
        .navigationTitle("Messages")
    }

    private func encryptionIcon(_ mode: EncryptionMode) -> String {
        switch mode {
        case .fortress:  return "lock.shield"
        case .warrior:   return "lock"
        case .berserker: return "lock.open"
        }
    }

    private func encryptionColor(_ mode: EncryptionMode) -> Color {
        switch mode {
        case .fortress:  return .green
        case .warrior:   return .yellow
        case .berserker: return .red
        }
    }
}

// MARK: - Relics View
struct RelicsView: View {
    @EnvironmentObject var appState: AppState

    var body: some View {
        List {
            if appState.relics.isEmpty {
                ContentUnavailableView(
                    "No Relics",
                    systemImage: "seal",
                    description: Text("Relics are forged at the end of meaningful conversations.")
                )
            } else {
                ForEach(appState.relics) { relic in
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Relic \(relic.id.prefix(8))…").bold()
                        Text("Participants: \(relic.participants.joined(separator: ", "))")
                            .font(.caption)
                            .foregroundColor(.secondary)
                        Text(relic.createdAt, style: .date)
                            .font(.caption2)
                            .foregroundColor(.tertiary)
                    }
                }
            }
        }
        .navigationTitle("Relics")
    }
}

// MARK: - Settings View
struct SettingsView: View {
    @EnvironmentObject var appState: AppState

    var body: some View {
        Form {
            Section("AI Features") {
                Toggle("Vibe Soundscape", isOn: $appState.soundscapeEnabled)
                Toggle("Digital Twin Proxy", isOn: $appState.digitalTwinEnabled)
                Toggle("Dream Map Gamification", isOn: $appState.gamificationEnabled)
            }

            Section("Privacy") {
                LabeledContent("Encryption Mode") {
                    Text(appState.encryptionMode.rawValue.capitalized)
                        .foregroundColor(.secondary)
                }
                Button("Initiate Mutual Burn", role: .destructive) {
                    Task { await appState.initiateMutualBurn(dimensionId: "default") }
                }
            }

            Section("Platform") {
                LabeledContent("Blind Date Phase") {
                    Text("Phase \(appState.blindDatePhase.rawValue)")
                        .foregroundColor(.secondary)
                }
                LabeledContent("Bio-Signature") {
                    Image(systemName: appState.bioVerified ? "checkmark.seal.fill" : "xmark.seal")
                        .foregroundColor(appState.bioVerified ? .green : .red)
                }
            }
        }
        .navigationTitle("Settings")
    }
}

// OmnyxNetApp.swift — Application entry point
// Requirement: iOS Frontend

import SwiftUI

@main
struct OmnyxNetApp: App {
    @StateObject private var appState = AppState()

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environmentObject(appState)
                .onAppear {
                    Task { await appState.initialise() }
                }
        }
    }
}

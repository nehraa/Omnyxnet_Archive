// swift-tools-version: 5.9
// Package.swift — OmnyxNet iOS application
//
// This package declares all source targets.  The app is built with Xcode 15+
// by opening comms-platform/ios/OmnyxNet.xcodeproj, which references the
// sources here.  The Package manifest also enables SPM-based dependencies.
//
// Requirement 18.1: iOS 15+
// Requirement 23.4: Swift for iOS frontend

import PackageDescription

let package = Package(
    name: "OmnyxNet",
    platforms: [
        .iOS(.v15)
    ],
    products: [
        .library(
            name: "OmnyxNet",
            targets: ["OmnyxNet"]
        ),
    ],
    dependencies: [],
    targets: [
        .target(
            name: "OmnyxNet",
            dependencies: [],
            path: "Sources",
            resources: [
                .process("Resources")
            ],
            swiftSettings: [
                .enableExperimentalFeature("StrictConcurrency")
            ]
        ),
        .testTarget(
            name: "OmnyxNetTests",
            dependencies: ["OmnyxNet"],
            path: "Tests"
        ),
    ]
)

// VibeNebulaView.swift — Vibe Nebula 3D Renderer
//
// Implements Requirement 7: Semantic Vibe Nebula Matching.
// Implements Requirement 8: Blind Date Protocol.
//
// The Vibe_Nebula is a 3D particle system where:
//   - Each particle = one potential match (VibeMatchItem)
//   - Distance from centre = 1 − similarity
//   - Colour = Blind Date phase (blurred → revealed)
//   - Tapping a particle initiates a connection

import SwiftUI
import SceneKit

// MARK: - VibeNebulaView
struct VibeNebulaView: UIViewRepresentable {
    let matches: [VibeMatchItem]
    let currentPhase: BlindDatePhase
    var onMatchSelected: ((VibeMatchItem) -> Void)?

    func makeUIView(context: Context) -> SCNView {
        let sceneView = SCNView()
        sceneView.scene = SCNScene()
        sceneView.allowsCameraControl = true
        sceneView.autoenablesDefaultLighting = false
        sceneView.backgroundColor = UIColor(red: 0.02, green: 0.02, blue: 0.08, alpha: 1)

        // Camera — looking at the origin from above.
        let cam = SCNNode()
        cam.camera = SCNCamera()
        cam.camera?.zFar = 100
        cam.position = SCNVector3(0, 5, 10)
        cam.look(at: SCNVector3Zero)
        sceneView.scene?.rootNode.addChildNode(cam)
        sceneView.pointOfView = cam

        // Nebula ambient glow.
        let ambient = SCNNode()
        ambient.light = SCNLight()
        ambient.light?.type = .ambient
        ambient.light?.color = UIColor(red: 0.1, green: 0.1, blue: 0.3, alpha: 1)
        ambient.light?.intensity = 300
        sceneView.scene?.rootNode.addChildNode(ambient)

        // Tap gesture for match selection.
        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.handleTap(_:)))
        sceneView.addGestureRecognizer(tap)
        context.coordinator.sceneView = sceneView
        context.coordinator.onMatchSelected = onMatchSelected

        context.coordinator.buildNebula(matches: matches, phase: currentPhase)
        return sceneView
    }

    func updateUIView(_ uiView: SCNView, context: Context) {
        context.coordinator.buildNebula(matches: matches, phase: currentPhase)
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    // MARK: - Coordinator
    final class Coordinator: NSObject {
        weak var sceneView: SCNView?
        var onMatchSelected: ((VibeMatchItem) -> Void)?
        private var matchNodes: [SCNNode: VibeMatchItem] = [:]

        func buildNebula(matches: [VibeMatchItem], phase: BlindDatePhase) {
            guard let scene = sceneView?.scene else { return }

            // Remove old match nodes.
            for node in matchNodes.keys { node.removeFromParentNode() }
            matchNodes.removeAll()

            // Spawn a particle for each match.
            for match in matches {
                let node = makeParticle(match: match, phase: phase)
                scene.rootNode.addChildNode(node)
                matchNodes[node] = match

                // Gentle float animation.
                let floatUp = SCNAction.moveBy(x: 0, y: 0.15, z: 0, duration: 2.5)
                let floatDown = SCNAction.moveBy(x: 0, y: -0.15, z: 0, duration: 2.5)
                node.runAction(SCNAction.repeatForever(SCNAction.sequence([floatUp, floatDown])))
            }
        }

        private func makeParticle(match: VibeMatchItem, phase: BlindDatePhase) -> SCNNode {
            let radius: CGFloat = 0.08 + CGFloat(match.similarity) * 0.12
            let sphere = SCNSphere(radius: radius)
            sphere.segmentCount = 16

            let material = SCNMaterial()
            material.diffuse.contents  = particleColor(similarity: match.similarity, phase: phase)
            material.emission.contents = particleGlow(similarity: match.similarity, phase: phase)
            material.lightingModel     = .physicallyBased
            material.roughness.contents = 0.3
            material.metalness.contents = 0.1
            sphere.materials = [material]

            // Phase 1: blur the particle to obscure identity (no label).
            if phase == .phase1VibeOnly {
                material.transparent.contents = UIColor.white.withAlphaComponent(0.7)
            }

            let node = SCNNode(geometry: sphere)
            node.position = SCNVector3(match.position.x * 5, match.position.y * 3, match.position.z * 5)
            return node
        }

        private func particleColor(similarity: Float, phase: BlindDatePhase) -> UIColor {
            switch phase {
            case .phase1VibeOnly:
                // Colour only — no identity information.
                return UIColor(
                    hue:        CGFloat(0.6 - similarity * 0.4),
                    saturation: 0.8,
                    brightness: 0.5 + CGFloat(similarity) * 0.5,
                    alpha:      0.85
                )
            case .phase2VoiceText:
                return UIColor(
                    hue:        CGFloat(0.3 + similarity * 0.3),
                    saturation: 0.9,
                    brightness: 0.8,
                    alpha:      1.0
                )
            case .phase3FullId:
                // Fully revealed — golden hue for high similarity.
                let hue: CGFloat = similarity > 0.8 ? 0.12 : 0.55
                return UIColor(hue: hue, saturation: 0.9, brightness: 1.0, alpha: 1.0)
            }
        }

        private func particleGlow(similarity: Float, phase: BlindDatePhase) -> UIColor {
            let intensity = CGFloat(similarity * 0.4)
            return UIColor(red: intensity, green: intensity * 0.5, blue: intensity * 2, alpha: 1)
        }

        // MARK: - Tap handling
        @objc func handleTap(_ recognizer: UITapGestureRecognizer) {
            guard let sceneView else { return }
            let location = recognizer.location(in: sceneView)
            let hitResults = sceneView.hitTest(location, options: [
                SCNHitTestOption.searchMode: SCNHitTestSearchMode.closest.rawValue,
            ])
            if let hit = hitResults.first, let match = matchNodes[hit.node] {
                onMatchSelected?(match)
            }
        }
    }
}

// MARK: - Preview
#Preview {
    VibeNebulaView(
        matches: [
            VibeMatchItem(id: "1", similarity: 0.9, position: SIMD3(0.1, 0.2, 0.3), phase: .phase1VibeOnly),
            VibeMatchItem(id: "2", similarity: 0.6, position: SIMD3(-0.3, 0.1, 0.5), phase: .phase1VibeOnly),
        ],
        currentPhase: .phase1VibeOnly
    )
    .ignoresSafeArea()
}

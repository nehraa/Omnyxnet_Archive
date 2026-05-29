// DreamMapView.swift — Dynamic Dream Map 3D Renderer
//
// Implements Requirement 10: Dynamic Dream Map Visualization.
//
// The Dream Map is a real-time 3D terrain that changes based on conversation
// sentiment and interaction history:
//
//   Celestial  (+0.7 to +1.0) — Peak positive / flow state
//   Forest     (+0.3 to +0.7) — Positive / bonding
//   Neutral    (-0.1 to +0.3) — Baseline
//   Wasteland  (-0.5 to -0.1) — Low-energy negative
//   Volcanic   (-1.0 to -0.5) — High-intensity negative / conflict
//
// Uses SceneKit for 3D rendering with procedural terrain mesh generation.
// Gamification elements (quests, boss battles) are triggered by the ML layer.

import SwiftUI
import SceneKit

// MARK: - DreamMapView
struct DreamMapView: UIViewRepresentable {
    let sentimentScore: Float
    let events: [DreamMapEvent]

    func makeUIView(context: Context) -> SCNView {
        let sceneView = SCNView()
        sceneView.scene = SCNScene()
        sceneView.allowsCameraControl = true
        sceneView.autoenablesDefaultLighting = true
        sceneView.backgroundColor = .black

        // Camera.
        let cameraNode = SCNNode()
        cameraNode.camera = SCNCamera()
        cameraNode.camera?.fieldOfView = 60
        cameraNode.position = SCNVector3(0, 8, 12)
        cameraNode.look(at: SCNVector3(0, 0, 0))
        sceneView.scene?.rootNode.addChildNode(cameraNode)

        // Ambient light.
        let ambientNode = SCNNode()
        ambientNode.light = SCNLight()
        ambientNode.light?.type = .ambient
        ambientNode.light?.intensity = 400
        sceneView.scene?.rootNode.addChildNode(ambientNode)

        context.coordinator.sceneView = sceneView
        context.coordinator.buildTerrain(sentiment: sentimentScore)
        return sceneView
    }

    func updateUIView(_ uiView: SCNView, context: Context) {
        context.coordinator.updateTerrain(sentiment: sentimentScore)
        context.coordinator.applyEvents(events)
    }

    func makeCoordinator() -> Coordinator {
        Coordinator()
    }

    // MARK: - Coordinator
    final class Coordinator {
        weak var sceneView: SCNView?
        private var terrainNode: SCNNode?

        // ── Terrain generation ────────────────────────────────────────────────

        func buildTerrain(sentiment: Float) {
            guard let scene = sceneView?.scene else { return }
            terrainNode?.removeFromParentNode()
            terrainNode = nil

            let node = generateTerrainNode(sentiment: sentiment)
            scene.rootNode.addChildNode(node)
            terrainNode = node
        }

        func updateTerrain(sentiment: Float) {
            guard let scene = sceneView?.scene else { return }
            terrainNode?.removeFromParentNode()
            let node = generateTerrainNode(sentiment: sentiment)
            scene.rootNode.addChildNode(node)
            terrainNode = node
        }

        // Procedural terrain mesh from a 32×32 heightmap.
        private func generateTerrainNode(sentiment: Float) -> SCNNode {
            let size  = 32
            let scale = 0.5
            let color = terrainColor(for: sentiment)

            var vertices: [SCNVector3] = []
            var indices:  [UInt16]    = []

            for row in 0..<size {
                for col in 0..<size {
                    let x = Float(col - size/2) * Float(scale)
                    let z = Float(row - size/2) * Float(scale)
                    let y = heightAt(row: row, col: col, size: size, sentiment: sentiment)
                    vertices.append(SCNVector3(x, y, z))
                }
            }
            for row in 0..<(size-1) {
                for col in 0..<(size-1) {
                    let tl = UInt16(row * size + col)
                    let tr = tl + 1
                    let bl = tl + UInt16(size)
                    let br = bl + 1
                    indices += [tl, bl, tr, tr, bl, br]
                }
            }

            let vertexSource = SCNGeometrySource(vertices: vertices)
            let element = SCNGeometryElement(
                indices: indices,
                primitiveType: .triangles
            )
            let geometry = SCNGeometry(sources: [vertexSource], elements: [element])
            let material = SCNMaterial()
            material.diffuse.contents = color
            material.isDoubleSided = true
            geometry.materials = [material]

            return SCNNode(geometry: geometry)
        }

        private func heightAt(row: Int, col: Int, size: Int, sentiment: Float) -> Float {
            let fr = Float(row) / Float(size)
            let fc = Float(col) / Float(size)
            // Base height from sine waves.
            var h = sin(fr * 6.28) * 0.5 + cos(fc * 6.28) * 0.5
            // Scale by sentiment: positive → peaks, negative → craters.
            h *= 1.0 + abs(sentiment) * 2.0
            if sentiment < 0 { h = -abs(h) }  // Craters for negative sentiment.
            return h
        }

        private func terrainColor(for sentiment: Float) -> UIColor {
            if sentiment > 0.7      { return UIColor(red: 0.6, green: 0.8, blue: 1.0, alpha: 1) }  // Celestial
            else if sentiment > 0.3 { return UIColor(red: 0.2, green: 0.7, blue: 0.3, alpha: 1) }  // Forest
            else if sentiment > -0.1 { return UIColor(red: 0.6, green: 0.6, blue: 0.5, alpha: 1) } // Neutral
            else if sentiment > -0.5 { return UIColor(red: 0.5, green: 0.4, blue: 0.3, alpha: 1) } // Wasteland
            else                    { return UIColor(red: 0.9, green: 0.2, blue: 0.1, alpha: 1) }  // Volcanic
        }

        // ── Events ────────────────────────────────────────────────────────────

        func applyEvents(_ events: [DreamMapEvent]) {
            guard let scene = sceneView?.scene else { return }
            for event in events.suffix(5) {
                spawnEventParticle(in: scene, event: event)
            }
        }

        private func spawnEventParticle(in scene: SCNScene, event: DreamMapEvent) {
            let sphere = SCNSphere(radius: 0.15)
            let material = SCNMaterial()
            material.diffuse.contents = event.eventType == "boss_spawn"
                ? UIColor.red
                : UIColor.yellow
            sphere.materials = [material]
            let node = SCNNode(geometry: sphere)
            node.position = SCNVector3(event.position.x, event.position.y + 1, event.position.z)
            scene.rootNode.addChildNode(node)

            // Animate the particle upward and fade.
            let move = SCNAction.moveBy(x: 0, y: 2, z: 0, duration: 1.5)
            let fade = SCNAction.fadeOut(duration: 1.5)
            let remove = SCNAction.removeFromParentNode()
            node.runAction(SCNAction.sequence([SCNAction.group([move, fade]), remove]))
        }
    }
}

// MARK: - Preview
#Preview {
    DreamMapView(sentimentScore: 0.6, events: [])
        .ignoresSafeArea()
}

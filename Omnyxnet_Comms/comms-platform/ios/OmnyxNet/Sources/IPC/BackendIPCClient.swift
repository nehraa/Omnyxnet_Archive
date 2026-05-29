// BackendIPCClient.swift — iOS Cap'n Proto IPC Client
//
// Communicates with the Rust Backend Core over a local Unix domain socket
// using the same simple framing protocol defined in schema/ipc.capnp:
//   [4-byte msg_type LE] [4-byte payload_len LE] [payload bytes]
//
// Responses: [4-byte resp_len LE] [1-byte ok/err] [payload]

import Foundation
import Network

// MARK: - IPC Message Types (must mirror Rust ipc/mod.rs)
private enum IPCMsgType: UInt32 {
    case allocateGhostBuffer      = 1
    case freeGhostBuffer          = 2
    case purgeAllBuffers          = 3
    case encryptData              = 6
    case decryptData              = 7
    case storeRelic               = 10
    case loadRelic                = 11
    case deleteRelic              = 12
    case listRelics               = 13
    case getLastActivity          = 16
    case updateLastActivity       = 17
    case initiateDeliquescence    = 18
    case executeDeliquescence     = 19
    case setDeliquescenceThreshold = 20
    case initiateBurn             = 21
    case confirmBurn              = 22
    case executeBurn              = 23
    // Encryption mode management (handled in-process for now)
    case setEncryptionMode        = 9
    case updateBlindDatePhase     = 30
}

// MARK: - BackendIPCClient
@MainActor
final class BackendIPCClient {
    private var connection: NWConnection?
    private var isConnected = false
    private var pendingRequests: [UInt64: CheckedContinuation<Data, Error>] = [:]
    private var requestCounter: UInt64 = 0

    private let socketPath: String

    init(socketPath: String = "/tmp/omnyxnet_backend.sock") {
        self.socketPath = socketPath
    }

    // MARK: - Connection lifecycle

    func connect() async {
        let endpoint = NWEndpoint.unix(path: socketPath)
        let params = NWParameters()
        params.allowLocalEndpointReuse = true

        connection = NWConnection(to: endpoint, using: params)
        connection?.stateUpdateHandler = { [weak self] state in
            Task { @MainActor in
                switch state {
                case .ready:
                    self?.isConnected = true
                    self?.startReceiving()
                case .failed, .cancelled:
                    self?.isConnected = false
                default:
                    break
                }
            }
        }
        connection?.start(queue: .main)
        // Wait briefly for connection to establish.
        try? await Task.sleep(nanoseconds: 200_000_000)
    }

    // MARK: - Public API

    func listRelics() async -> [RelicItem] {
        guard isConnected else { return [] }
        do {
            let resp = try await send(msgType: .listRelics, payload: Data())
            // Response is a JSON array of relic ID strings.
            let ids = try JSONDecoder().decode([String].self, from: resp)
            return ids.map {
                RelicItem(id: $0, participants: [], emotionSummary: [], createdAt: Date())
            }
        } catch {
            return []
        }
    }

    func setEncryptionMode(_ mode: EncryptionMode, dimensionId: String) async {
        // Send a control message to the Rust backend.
        var payload = Data([UInt8(mode == .fortress ? 0 : mode == .warrior ? 1 : 2)])
        payload.append(dimensionId.data(using: .utf8) ?? Data())
        _ = try? await send(msgType: .setEncryptionMode, payload: payload)
    }

    func updateBlindDatePhase(dimensionId: String, phase: BlindDatePhase, mutualAgreement: Bool) async {
        var payload = Data([UInt8(phase.rawValue), mutualAgreement ? 1 : 0])
        payload.append(dimensionId.data(using: .utf8) ?? Data())
        _ = try? await send(msgType: .updateBlindDatePhase, payload: payload)
    }

    func initiateBurn(dimensionId: String) async {
        let payload = dimensionId.data(using: .utf8) ?? Data()
        _ = try? await send(msgType: .initiateBurn, payload: payload)
    }

    func confirmBurn(dimensionId: String) async {
        let payload = dimensionId.data(using: .utf8) ?? Data()
        _ = try? await send(msgType: .confirmBurn, payload: payload)
    }

    func purgeGhostBuffers() async {
        _ = try? await send(msgType: .purgeAllBuffers, payload: Data())
    }

    /// Send a raw request to the Python AI/ML IPC server.
    /// The AI server uses a separate Unix socket path.
    func sendAIRequest(payload: Data) async -> Data? {
        // Connect to the Python AI IPC server on its socket.
        let aiSocketPath = "/tmp/omnyxnet_ai.sock"
        let aiEndpoint = NWEndpoint.unix(path: aiSocketPath)
        let params = NWParameters()
        let aiConn = NWConnection(to: aiEndpoint, using: params)
        return await withCheckedContinuation { cont in
            aiConn.stateUpdateHandler = { state in
                guard state == .ready else { return }
                // Send length-prefixed payload.
                var frame = Data(count: 4)
                frame.withUnsafeMutableBytes {
                    $0.storeBytes(of: UInt32(payload.count).littleEndian, as: UInt32.self)
                }
                frame.append(payload)
                aiConn.send(content: frame, completion: .contentProcessed { _ in
                    aiConn.receive(
                        minimumIncompleteLength: 4,
                        maximumLength: 1024 * 1024
                    ) { data, _, _, _ in
                        aiConn.cancel()
                        cont.resume(returning: data)
                    }
                })
            }
            aiConn.start(queue: .global(qos: .userInitiated))
        }
    }

    // MARK: - Transport

    private func send(msgType: IPCMsgType, payload: Data) async throws -> Data {
        guard let connection, isConnected else {
            throw IPCError.notConnected
        }

        var header = Data(count: 8)
        header.withUnsafeMutableBytes { ptr in
            ptr.storeBytes(of: UInt32(msgType.rawValue).littleEndian, as: UInt32.self)
            ptr.storeBytes(
                of: UInt32(payload.count).littleEndian,
                toByteOffset: 4,
                as: UInt32.self
            )
        }

        var frame = header
        frame.append(payload)

        try await withCheckedThrowingContinuation { (cont: CheckedContinuation<Void, Error>) in
            connection.send(content: frame, completion: .contentProcessed { error in
                if let error { cont.resume(throwing: error) }
                else { cont.resume() }
            })
        }

        return try await withCheckedThrowingContinuation { cont in
            func fail(_ error: Error) { cont.resume(throwing: error) }

            func processResponseBody(_ body: Data) {
                guard !body.isEmpty else { fail(IPCError.malformedResponse); return }
                let status = body[body.startIndex]
                let responsePayload = body.dropFirst(1)
                if status == 0 {
                    cont.resume(returning: Data(responsePayload))
                } else {
                    let msg = String(data: responsePayload, encoding: .utf8) ?? "unknown"
                    fail(IPCError.serverError(msg))
                }
            }

            // Accumulate `expectedLength` bytes of body before decoding.
            func readBody(expectedLength: Int, buffer: Data) {
                let remaining = expectedLength - buffer.count
                guard remaining > 0 else {
                    processResponseBody(buffer.prefix(expectedLength))
                    return
                }
                connection.receive(minimumIncompleteLength: 1, maximumLength: remaining) { data, _, isComplete, error in
                    if let error { fail(error); return }
                    guard let data, !data.isEmpty else { fail(IPCError.malformedResponse); return }
                    var newBuffer = buffer
                    newBuffer.append(data)
                    if newBuffer.count >= expectedLength {
                        processResponseBody(newBuffer.prefix(expectedLength))
                    } else if isComplete {
                        fail(IPCError.malformedResponse)
                    } else {
                        readBody(expectedLength: expectedLength, buffer: newBuffer)
                    }
                }
            }

            // First read: parse the 4-byte length prefix, then read that many body bytes.
            connection.receive(minimumIncompleteLength: 4, maximumLength: 4 + 1024 * 1024) { data, _, isComplete, error in
                if let error { fail(error); return }
                guard let data, data.count >= 4 else { fail(IPCError.malformedResponse); return }
                let respLen = data.withUnsafeBytes { Int(UInt32(littleEndian: $0.load(as: UInt32.self))) }
                guard respLen > 0, respLen <= 1024 * 1024 else { fail(IPCError.malformedResponse); return }
                let bodyData = Data(data.dropFirst(4))
                if bodyData.count >= respLen {
                    processResponseBody(bodyData.prefix(respLen))
                } else if isComplete {
                    fail(IPCError.malformedResponse)
                } else {
                    readBody(expectedLength: respLen, buffer: bodyData)
                }
            }
        }
    }

    private func startReceiving() {
        // Continuous receive loop not needed for request-response protocol.
    }
}

// MARK: - IPCError
enum IPCError: LocalizedError {
    case notConnected
    case malformedResponse
    case serverError(String)

    var errorDescription: String? {
        switch self {
        case .notConnected:      return "Backend IPC socket not connected"
        case .malformedResponse: return "Malformed IPC response"
        case .serverError(let m): return "Backend error: \(m)"
        }
    }
}

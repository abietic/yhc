import AppKit
import ApplicationServices
import Foundation

private let fixtureBundleID = "com.abietic.yhc.native-use-fixture"
private let fixtureWindowTitle = "YHC Native Use Fixture"
private let toggleIdentifier = "yhc-native-use-preference"
private let pauseIdentifier = "yhc-native-use-pause"
private let generationIdentifier = "yhc-native-use-generation"

private enum PilotError: Error, CustomStringConvertible {
    case accessNotAuthorized
    case fixtureNotRunning
    case fixtureNotFrontmost
    case fixtureWindowMissing
    case fixtureControlMissing
    case paused
    case unknownObservation
    case staleObservation
    case unknownOutcome
    case invalidInput(String)

    var description: String {
        switch self {
        case .accessNotAuthorized: return "Accessibility is not authorized. Grant it only to this temporary pilot binary, then retry."
        case .fixtureNotRunning: return "The YHC Native Use Fixture is not running."
        case .fixtureNotFrontmost: return "The fixture is not frontmost. Human focus changed, so observe again after returning to the fixture."
        case .fixtureWindowMissing: return "The unique expected fixture window is unavailable."
        case .fixtureControlMissing: return "A required fixture control is unavailable."
        case .paused: return "Human takeover is active. The fixture must be returned and observed again before any action."
        case .unknownObservation: return "Observation id is unknown, consumed, or belongs to another pilot process."
        case .staleObservation: return "Fixture identity or manual generation changed. Observe again before acting."
        case .unknownOutcome: return "Action outcome unknown. Observe the current checkbox before considering another change."
        case .invalidInput(let message): return message
        }
    }
}

private final class BoundObservation {
    let id = UUID().uuidString
    let pid: pid_t
    let window: AXUIElement
    let toggle: AXUIElement
    let enabled: Bool
    let manualGeneration: String

    init(pid: pid_t, window: AXUIElement, toggle: AXUIElement, enabled: Bool, manualGeneration: String) {
        self.pid = pid
        self.window = window
        self.toggle = toggle
        self.enabled = enabled
        self.manualGeneration = manualGeneration
    }
}

private final class FixturePilot {
    private let fixtureURL: URL
    private var lastObservation: BoundObservation?

    init(fixtureURL: URL) { self.fixtureURL = fixtureURL }

    func observe() throws -> [String: Any] {
        lastObservation = nil
        let current = try currentFixture()
        guard !current.paused else { throw PilotError.paused }
        let observation = BoundObservation(
            pid: current.pid,
            window: current.window,
            toggle: current.toggle,
            enabled: current.enabled,
            manualGeneration: current.manualGeneration
        )
        lastObservation = observation
        return ["observation_id": observation.id, "enabled": observation.enabled]
    }

    func setEnabled(observationID: String, desired: Bool) throws -> [String: Any] {
        guard let observation = lastObservation, observation.id == observationID else {
            throw PilotError.unknownObservation
        }
        lastObservation = nil
        let current = try currentFixture()
        guard !current.paused else { throw PilotError.paused }
        guard current.pid == observation.pid,
              CFEqual(current.window, observation.window),
              CFEqual(current.toggle, observation.toggle),
              current.manualGeneration == observation.manualGeneration,
              current.enabled == observation.enabled else {
            throw PilotError.staleObservation
        }
        if current.enabled == desired {
            return ["enabled": current.enabled, "changed": false]
        }
        guard AXUIElementPerformAction(current.toggle, kAXPressAction as CFString) == .success else {
            throw PilotError.unknownOutcome
        }
        guard let verified = try? currentFixture(), !verified.paused, verified.enabled == desired,
              verified.pid == current.pid, CFEqual(verified.window, current.window),
              CFEqual(verified.toggle, current.toggle) else { throw PilotError.unknownOutcome }
        return ["enabled": verified.enabled, "changed": true]
    }

    private func currentFixture() throws -> (pid: pid_t, window: AXUIElement, toggle: AXUIElement, enabled: Bool, paused: Bool, manualGeneration: String) {
        guard AXIsProcessTrusted() else { throw PilotError.accessNotAuthorized }
        let apps = NSRunningApplication.runningApplications(withBundleIdentifier: fixtureBundleID)
        guard apps.count == 1, let app = apps.first,
              app.bundleURL?.resolvingSymlinksInPath().standardizedFileURL.path == fixtureURL.path,
              app.executableURL?.resolvingSymlinksInPath().standardizedFileURL.path ==
                fixtureURL.appendingPathComponent("Contents/MacOS/YHCNativeUseFixture").path else {
            throw PilotError.fixtureNotRunning
        }
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier else {
            throw PilotError.fixtureNotFrontmost
        }
        let root = AXUIElementCreateApplication(app.processIdentifier)
        let windows = readElements(root, attribute: kAXWindowsAttribute as CFString) ?? []
        let matching = windows.filter { readString($0, attribute: kAXTitleAttribute as CFString) == fixtureWindowTitle }
        guard matching.count == 1, let window = matching.first else { throw PilotError.fixtureWindowMissing }
        guard let toggle = findDescendant(window, identifier: toggleIdentifier),
              let pause = findDescendant(window, identifier: pauseIdentifier),
              let generation = findDescendant(window, identifier: generationIdentifier),
              let enabled = readBool(toggle, attribute: kAXValueAttribute as CFString),
              let paused = readBool(pause, attribute: kAXValueAttribute as CFString),
              let manualGeneration = readString(generation, attribute: kAXValueAttribute as CFString) else {
            throw PilotError.fixtureControlMissing
        }
        return (app.processIdentifier, window, toggle, enabled, paused, manualGeneration)
    }
}

private func findDescendant(_ root: AXUIElement, identifier: String) -> AXUIElement? {
    for child in readElements(root, attribute: kAXChildrenAttribute as CFString) ?? [] {
        if readString(child, attribute: kAXIdentifierAttribute as CFString) == identifier { return child }
        if let found = findDescendant(child, identifier: identifier) { return found }
    }
    return nil
}

private func readElements(_ element: AXUIElement, attribute: CFString) -> [AXUIElement]? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, attribute, &value) == .success else { return nil }
    return value as? [AXUIElement]
}

private func readString(_ element: AXUIElement, attribute: CFString) -> String? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, attribute, &value) == .success else { return nil }
    return value as? String
}

private func readBool(_ element: AXUIElement, attribute: CFString) -> Bool? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, attribute, &value) == .success else { return nil }
    return (value as? NSNumber)?.boolValue
}

private final class MCPServer {
    private let pilot: FixturePilot
    init(fixtureURL: URL) { pilot = FixturePilot(fixtureURL: fixtureURL) }

    func run() {
        // NSWorkspace delivers activation and process updates on the main run loop.
        // Keep it running while the transport waits for the next request.
        let keepAlive = Port()
        RunLoop.main.add(keepAlive, forMode: .default)
        DispatchQueue.global().async {
            while let line = readLine(strippingNewline: true) {
                DispatchQueue.main.sync { self.receive(line) }
            }
            DispatchQueue.main.async { CFRunLoopStop(CFRunLoopGetMain()) }
        }
        CFRunLoopRun()
        keepAlive.invalidate()
    }

    private func receive(_ line: String) {
        guard let data = line.data(using: .utf8),
              let request = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              let id = request["id"] else { return }
        guard let method = request["method"] as? String,
              ["initialize", "ping", "tools/list", "tools/call"].contains(method) else {
            emit(["jsonrpc": "2.0", "id": id, "error": ["code": -32601, "message": "Method not found"]])
            return
        }
        emit(["jsonrpc": "2.0", "id": id, "result": handle(request)])
    }

    private func handle(_ request: [String: Any]) -> [String: Any] {
        switch request["method"] as? String {
        case "ping": return [:]
        case "initialize":
            return [
                "protocolVersion": "2025-06-18",
                "capabilities": ["tools": [:]],
                "serverInfo": ["name": "yhc-native-use-pilot", "version": "0.1"]
            ]
        case "tools/list":
            return ["tools": [
                tool(name: "observe", description: "Observe the one authorized fixture window. Refuses during human takeover.", schema: ["type": "object", "properties": [:], "additionalProperties": false]),
                tool(name: "set_enabled", description: "Set the fixture preference once using an unconsumed observation id. Refuses during takeover or after any identity change.", schema: ["type": "object", "properties": ["observation_id": ["type": "string"], "enabled": ["type": "boolean"]], "required": ["observation_id", "enabled"], "additionalProperties": false])
            ]]
        case "tools/call":
            return callTool(request["params"] as? [String: Any] ?? [:])
        default:
            return textResult("Unsupported MCP method.", isError: true)
        }
    }

    private func callTool(_ params: [String: Any]) -> [String: Any] {
        do {
            guard let name = params["name"] as? String else { throw PilotError.invalidInput("Tool name is required.") }
            let arguments = params["arguments"] as? [String: Any] ?? [:]
            let result: [String: Any]
            switch name {
            case "observe":
                guard arguments.isEmpty else { throw PilotError.invalidInput("observe accepts no arguments.") }
                result = try pilot.observe()
            case "set_enabled":
                guard arguments.count == 2, let id = arguments["observation_id"] as? String,
                      let number = arguments["enabled"] as? NSNumber, CFGetTypeID(number) == CFBooleanGetTypeID(),
                      let enabled = arguments["enabled"] as? Bool else { throw PilotError.invalidInput("set_enabled requires observation_id and enabled.") }
                result = try pilot.setEnabled(observationID: id, desired: enabled)
            default: throw PilotError.invalidInput("Unsupported tool: \(name)")
            }
            return textResult(jsonText(result), isError: false)
        } catch {
            return textResult("native-use: \(error)", isError: true)
        }
    }

    private func tool(name: String, description: String, schema: [String: Any]) -> [String: Any] {
        ["name": name, "description": description, "inputSchema": schema, "annotations": ["readOnlyHint": name == "observe", "destructiveHint": false, "openWorldHint": false]]
    }

    private func textResult(_ text: String, isError: Bool) -> [String: Any] {
        ["content": [["type": "text", "text": text]], "isError": isError]
    }

    private func jsonText(_ value: [String: Any]) -> String {
        let data = try! JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
        return String(data: data, encoding: .utf8)!
    }

    private func emit(_ response: [String: Any]) {
        if let data = try? JSONSerialization.data(withJSONObject: response, options: [.sortedKeys]),
           let line = String(data: data, encoding: .utf8) {
            print(line)
            fflush(stdout)
        }
    }
}

let args = CommandLine.arguments
guard args.count == 3, args[1] == "--fixture-app", args[2].hasPrefix("/") else {
    FileHandle.standardError.write(Data("usage: native-use-pilot --fixture-app /absolute/path/YHCNativeUseFixture.app\n".utf8))
    exit(2)
}
let fixtureURL = URL(fileURLWithPath: args[2]).resolvingSymlinksInPath().standardizedFileURL
MCPServer(fixtureURL: fixtureURL).run()

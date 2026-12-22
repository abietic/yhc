import AppKit
import ApplicationServices
import CryptoKit
import Darwin
import Foundation
import ImageIO
import ScreenCaptureKit
import UniformTypeIdentifiers
import OSLog

private let frameLog = Logger(subsystem: "com.abietic.yhc.native", category: "computer")

private let maximumRequestBytes = 32 * 1024
private let maximumNodes = 128
private let maximumStringBytes = 512
private let maximumTextBytes = 4096
private let maximumFrameBytes = 1024 * 1024
private let axSecureTextFieldSubrole = "AXSecureTextField"
private let axScrollUpAction = "AXScrollUp"
private let axScrollDownAction = "AXScrollDown"
private let axScrollLeftAction = "AXScrollLeft"
private let axScrollRightAction = "AXScrollRight"
private let axConfirmAction = "AXConfirm"
private let axCancelAction = "AXCancel"

private enum WindowError: String, Error, CustomStringConvertible {
    case access, screen, invalid, stale, window, sensitive, unsupported, unknown

    var description: String {
        switch self {
        case .access: return "Accessibility permission is unavailable."
        case .screen: return "Screen recording permission is unavailable."
        case .invalid: return "The request is invalid."
        case .stale: return "The window or observation changed. Bind and observe again."
        case .window: return "The approved window is unavailable."
        case .sensitive: return "The approved window contains sensitive input."
        case .unsupported: return "The requested operation is unsupported."
        case .unknown: return "The requested operation could not be completed. Observe before another write."
        }
    }
}

private func json(_ value: Any) -> String {
    let data = try! JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
    return String(decoding: data, as: UTF8.self)
}

private func axValue(_ element: AXUIElement, _ attribute: CFString) -> CFTypeRef? {
    AXUIElementSetMessagingTimeout(element, 1)
    var result: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, attribute, &result) == .success else { return nil }
    return result
}

private func axString(_ element: AXUIElement, _ attribute: CFString) -> String? {
    axValue(element, attribute) as? String
}

private func axElements(_ element: AXUIElement, _ attribute: CFString) -> [AXUIElement] {
    axValue(element, attribute) as? [AXUIElement] ?? []
}

private func axPoint(_ element: AXUIElement, _ attribute: CFString) -> CGPoint? {
    guard let raw = axValue(element, attribute), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    let value = unsafeBitCast(raw, to: AXValue.self)
    var result = CGPoint.zero
    return AXValueGetValue(value, .cgPoint, &result) ? result : nil
}

private func axSize(_ element: AXUIElement, _ attribute: CFString) -> CGSize? {
    guard let raw = axValue(element, attribute), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    let value = unsafeBitCast(raw, to: AXValue.self)
    var result = CGSize.zero
    return AXValueGetValue(value, .cgSize, &result) ? result : nil
}

private func bounded(_ text: String?) -> String? {
    guard let text, !text.isEmpty, text.utf8.count <= maximumStringBytes else { return nil }
    return text
}

private func processLaunchMicros(_ pid: pid_t) -> Int64? {
    var info = proc_bsdinfo()
    let count = proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, Int32(MemoryLayout<proc_bsdinfo>.size))
    guard Int(count) == MemoryLayout<proc_bsdinfo>.size, info.pbi_start_tvsec > 0, info.pbi_start_tvusec >= 0 else { return nil }
    return Int64(info.pbi_start_tvsec) * 1_000_000 + Int64(info.pbi_start_tvusec)
}

private func cgRows() -> [[String: Any]] {
    return CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
}

private func rect(_ row: [String: Any]) -> CGRect? {
    guard let dictionary = row[kCGWindowBounds as String] as? NSDictionary else { return nil }
    return CGRect(dictionaryRepresentation: dictionary)
}

private func sameRect(_ left: CGRect, _ right: CGRect) -> Bool {
    abs(left.origin.x - right.origin.x) < 1 && abs(left.origin.y - right.origin.y) < 1 &&
        abs(left.width - right.width) < 1 && abs(left.height - right.height) < 1
}

private func isExcludedApplication(_ app: NSRunningApplication, title: String) -> Bool {
    let bundle = (app.bundleIdentifier ?? "").lowercased()
    let name = app.localizedName?.lowercased() ?? ""
    let loweredTitle = title.lowercased()
    if app.activationPolicy != .regular || app.processIdentifier == getpid() || bundle == "com.abietic.yhc.desktop" { return true }
    if bundle == "com.apple.terminal" || bundle == "com.googlecode.iterm2" || name.contains("terminal") || name.contains("iterm") { return true }
    if bundle == "com.apple.loginwindow" || bundle.contains("securityagent") || bundle.contains("authenticationservices") ||
        bundle.contains("systemsettings") || bundle.contains("systempreferences") || bundle.contains("keychain") { return true }
    return ["password", "passcode", "authentication", "authorize", "security", "密码", "认证", "授权"].contains { loweredTitle.contains($0) }
}

private func containsSensitiveInput(_ root: AXUIElement) -> Bool {
    var pending = [root]
    var seen = 0
    while let element = pending.popLast() {
        seen += 1
        guard seen <= maximumNodes else { return true }
        if axString(element, kAXSubroleAttribute as CFString) == axSecureTextFieldSubrole { return true }
        pending.append(contentsOf: axElements(element, kAXChildrenAttribute as CFString))
    }
    return false
}

private func actionNames(_ element: AXUIElement) -> [String] {
    var names: CFArray?
    guard AXUIElementCopyActionNames(element, &names) == .success, let actions = names as? [String] else { return [] }
    return actions.filter { [kAXPressAction, kAXIncrementAction, kAXDecrementAction, axScrollUpAction, axScrollDownAction, axScrollLeftAction, axScrollRightAction, axConfirmAction, axCancelAction].contains($0) }
}

private func valueIsSettable(_ element: AXUIElement) -> Bool {
    var settable: DarwinBoolean = false
    return AXUIElementIsAttributeSettable(element, kAXValueAttribute as CFString, &settable) == .success && settable.boolValue
}

// Return only semantic operations this exact AX element can perform.
private func nativeActions(_ element: AXUIElement) -> [String: String] {
    let names = Set(actionNames(element))
    let role = axString(element, kAXRoleAttribute as CFString)
    var candidates = ["press": kAXPressAction, "press_key:Enter": axConfirmAction, "press_key:Escape": axCancelAction,
                      "scroll:up": axScrollUpAction, "scroll:down": axScrollDownAction,
                      "scroll:left": axScrollLeftAction, "scroll:right": axScrollRightAction]
    if role == kAXButtonRole && !names.contains(axConfirmAction) { candidates["press_key:Enter"] = kAXPressAction }
    if role == kAXScrollBarRole {
        switch axString(element, kAXOrientationAttribute as CFString) {
        case kAXVerticalOrientationValue:
            candidates["scroll:up"] = kAXDecrementAction
            candidates["scroll:down"] = kAXIncrementAction
        case kAXHorizontalOrientationValue:
            candidates["scroll:left"] = kAXDecrementAction
            candidates["scroll:right"] = kAXIncrementAction
        default: break
        }
    }
    return candidates.filter { names.contains($0.value) }
}

private func editableText(_ element: AXUIElement) -> Bool {
    guard let role = axString(element, kAXRoleAttribute as CFString),
          [kAXTextFieldRole, kAXTextAreaRole].contains(role),
          axString(element, kAXSubroleAttribute as CFString) != axSecureTextFieldSubrole else { return false }
    return valueIsSettable(element)
}

private func snapshot(_ element: AXUIElement) -> String? {
    guard let role = axString(element, kAXRoleAttribute as CFString) else { return nil }
    let title = bounded(axString(element, kAXTitleAttribute as CFString)) ?? ""
    let value = axValue(element, kAXValueAttribute as CFString).map { String(describing: $0) } ?? ""
    let position = axPoint(element, kAXPositionAttribute as CFString).map { "\($0.x),\($0.y)" } ?? ""
    let size = axSize(element, kAXSizeAttribute as CFString).map { "\($0.width),\($0.height)" } ?? ""
    return SHA256.hash(data: Data((role + "\u{0}" + title + "\u{0}" + value + "\u{0}" + position + "\u{0}" + size + "\u{0}" + actionNames(element).joined(separator: ",")).utf8)).map { String(format: "%02x", $0) }.joined()
}

private struct Token {
    let pid: pid_t
    let id: CGWindowID
    let launchMicros: Int64

    init?(_ raw: String) {
        let parts = raw.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count == 3, let pid = Int32(parts[0]), pid > 0,
              let id = UInt32(parts[1]), id > 0, let launch = Int64(parts[2]), launch > 0 else { return nil }
        self.pid = pid_t(pid); self.id = CGWindowID(id); launchMicros = launch
    }

    init(pid: pid_t, id: CGWindowID, launchMicros: Int64) {
        self.pid = pid; self.id = id; self.launchMicros = launchMicros
    }

    var raw: String { "\(pid):\(id):\(launchMicros)" }
}

private struct BoundWindow {
    let token: Token
    let window: AXUIElement
    let rect: CGRect
}

private struct Observation {
    let revision: String
    let elements: [String: (element: AXUIElement, snapshot: String)]
}

private final class ComputerWindow {
    private let token: Token
    private var bound: BoundWindow?
    private var latest: Observation?
    private var pendingWrite: (element: AXUIElement, value: String, receipt: String)?
    private var revisionCounter: UInt64 = 0

    init(_ token: Token) { self.token = token }

    static func pick() -> String? {
        guard AXIsProcessTrusted(), CGPreflightScreenCaptureAccess() else { return nil }
        let candidates = cgRows().compactMap { row -> (Token, String)? in
            guard (row[kCGWindowLayer as String] as? NSNumber)?.intValue == 0,
                  let number = row[kCGWindowNumber as String] as? NSNumber, number.uint32Value > 0,
                  let owner = row[kCGWindowOwnerPID as String] as? NSNumber, owner.int32Value > 0,
                  let title = row[kCGWindowName as String] as? String, !title.isEmpty, title.utf8.count <= maximumStringBytes,
                  let app = NSRunningApplication(processIdentifier: pid_t(owner.int32Value)), !isExcludedApplication(app, title: title),
                  let launch = processLaunchMicros(app.processIdentifier), let bounds = rect(row), bounds.width > 1, bounds.height > 1 else { return nil }
            return (Token(pid: app.processIdentifier, id: CGWindowID(number.uint32Value), launchMicros: launch), "\(app.localizedName ?? "Application") — \(title)")
        }
        let choices = Dictionary(grouping: candidates, by: { $0.1 }).values.compactMap { $0.count == 1 ? $0.first : nil }
            .sorted { $0.1.localizedStandardCompare($1.1) == .orderedAscending }
        guard !choices.isEmpty else { return nil }
        // A command-line helper must finish AppKit startup before its modal
        // window can receive accessibility events or keyboard focus.
        let application = NSApplication.shared
        application.setActivationPolicy(.accessory)
        application.finishLaunching()
        application.activate()
        let picker = NSPopUpButton(frame: NSRect(x: 0, y: 0, width: 520, height: 28), pullsDown: false)
        picker.addItem(withTitle: "Choose a window…")
        for (token, label) in choices {
            picker.addItem(withTitle: label)
            picker.lastItem?.representedObject = token.raw
        }
        let alert = NSAlert()
        alert.messageText = "Allow one application window"
        alert.informativeText = "Only the selected window can be observed or controlled in this session."
        alert.accessoryView = picker
        alert.window.level = .floating
        alert.addButton(withTitle: "Allow")
        alert.addButton(withTitle: "Cancel")
        guard alert.runModal() == .alertFirstButtonReturn else { return nil }
        return picker.selectedItem?.representedObject as? String
    }

    func bind() throws -> [String: Any] {
        guard bound == nil, AXIsProcessTrusted() else { throw WindowError.access }
        guard CGPreflightScreenCaptureAccess() else { throw WindowError.screen }
        let found = try lookup()
        bound = found
        return [:]
    }

    func observe() throws -> [String: Any] {
        let write = pendingWrite
        pendingWrite = nil
        var confirmedReceipt: String?
        let current = try currentWindow()
        guard !containsSensitiveInput(current.window) else { throw WindowError.sensitive }
        var pending = [current.window]
        var outputs = [[String: Any]]()
        var retained = [String: (element: AXUIElement, snapshot: String)]()
        var ordinal = 0
        var visited = 0
        while let element = pending.popLast() {
            visited += 1
            guard visited <= maximumNodes else { throw WindowError.stale }
            guard let role = axString(element, kAXRoleAttribute as CFString) else { throw WindowError.stale }
            if axString(element, kAXSubroleAttribute as CFString) == axSecureTextFieldSubrole { throw WindowError.sensitive }
            var verbs = nativeActions(element).keys.sorted()
            if editableText(element) { verbs.append("type_text") }
            if !verbs.isEmpty || role == kAXStaticTextRole {
                guard let state = snapshot(element) else { throw WindowError.stale }
                ordinal += 1
                let ref = "e\(ordinal)"
                retained[ref] = (element, state)
                var output: [String: Any] = ["ref": ref, "role": role, "actions": verbs]
                if let label = bounded(axString(element, kAXTitleAttribute as CFString) ?? axString(element, kAXDescriptionAttribute as CFString)) { output["label"] = label }
                if let value = bounded(axValue(element, kAXValueAttribute as CFString) as? String) { output["value"] = value }
                // Swift String equality also accepts canonically equivalent spellings.
                if let write, CFEqual(element, write.element),
                   let observed = output["value"] as? String,
                   observed.utf8.elementsEqual(write.value.utf8) {
                    confirmedReceipt = write.receipt
                }
                outputs.append(output)
            }
            pending.append(contentsOf: axElements(element, kAXChildrenAttribute as CFString).reversed())
        }
        revisionCounter += 1
        let revision = SHA256.hash(data: Data("\(token.raw):\(revisionCounter)".utf8)).map { String(format: "%02x", $0) }.joined()
        latest = Observation(revision: revision, elements: retained)
        var result: [String: Any] = ["revision": revision, "elements": outputs]
        if let confirmedReceipt { result["readbackReceipt"] = confirmedReceipt }
        return result
    }

    func perform(_ request: [String: Any]) throws -> [String: Any] {
        pendingWrite = nil
        guard let revision = request["revision"] as? String, let ref = request["ref"] as? String,
              let observation = latest, observation.revision == revision, let retained = observation.elements[ref] else { throw WindowError.stale }
        let current = try currentWindow()
        guard contains(current.window, retained.element), snapshot(retained.element) == retained.snapshot else { throw WindowError.stale }
        latest = nil
        guard let action = request["action"] as? String else { throw WindowError.invalid }
        switch action {
        case "type_text":
            guard let text = request["text"] as? String, !text.isEmpty, text.utf8.count <= maximumTextBytes, !text.utf8.contains(0),
                  editableText(retained.element),
                  AXUIElementSetAttributeValue(retained.element, kAXValueAttribute as CFString, text as CFTypeRef) == .success else { throw WindowError.unsupported }
            let receipt = UUID().uuidString
            pendingWrite = (retained.element, text, receipt)
            return ["performed": true, "writeReceipt": receipt]
        case "press", "scroll", "press_key":
            let verb: String
            switch action {
            case "scroll": verb = "scroll:" + (request["direction"] as? String ?? "")
            case "press_key": verb = "press_key:" + (request["key"] as? String ?? "")
            default: verb = "press"
            }
            guard let native = nativeActions(retained.element)[verb] else { throw WindowError.unsupported }
            guard AXUIElementPerformAction(retained.element, native as CFString) == .success else { throw WindowError.unknown }
        default: throw WindowError.invalid
        }
        return ["performed": true]
    }

    func frame() async throws -> [String: Any] {
        let current = try currentWindow()
        guard CGPreflightScreenCaptureAccess() else { throw WindowError.screen }
        let content = try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: true)
        let matches = content.windows.filter { $0.windowID == token.id && $0.owningApplication?.processID == token.pid && sameRect($0.frame, current.rect) }
        guard matches.count == 1, let window = matches.first else { throw WindowError.stale }
        let config = SCStreamConfiguration()
        let scale = min(1, min(1024 / max(window.frame.width, 1), 768 / max(window.frame.height, 1)))
        config.width = max(1, Int((window.frame.width * scale).rounded(.down)))
        config.height = max(1, Int((window.frame.height * scale).rounded(.down)))
        config.showsCursor = false; config.capturesAudio = false; config.ignoreShadowsSingleWindow = true
        if #available(macOS 14.2, *) { config.includeChildWindows = false }
        let image = try await capture(filter: SCContentFilter(desktopIndependentWindow: window), config: config)
        _ = try currentWindow()
        let bytes = try jpeg(image)
        guard bytes.count <= maximumFrameBytes else { throw WindowError.stale }
        return ["width": image.width, "height": image.height, "jpeg": bytes.base64EncodedString()]
    }

    private func lookup() throws -> BoundWindow {
        guard processLaunchMicros(token.pid) == token.launchMicros else { throw WindowError.stale }
        let rows = cgRows().filter { row in
            (row[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value == token.pid &&
                (row[kCGWindowLayer as String] as? NSNumber)?.intValue == 0
        }
        guard let row = rows.first(where: { ($0[kCGWindowNumber as String] as? NSNumber)?.uint32Value == token.id }),
              let bounds = rect(row), bounds.width > 1, bounds.height > 1,
              let title = row[kCGWindowName as String] as? String, !title.isEmpty,
              let app = NSRunningApplication(processIdentifier: token.pid), !isExcludedApplication(app, title: title) else { throw WindowError.window }
        // Public AX identifies a window by title and bounds. Require the
        // association to be unique in both the CG and AX window lists.
        let coincident = rows.filter { candidate in
            (candidate[kCGWindowName as String] as? String) == title && rect(candidate).map { sameRect($0, bounds) } == true
        }
        guard coincident.count == 1 else { throw WindowError.stale }
        let appElement = AXUIElementCreateApplication(token.pid)
        let matches = axElements(appElement, kAXWindowsAttribute as CFString).filter { item in
            guard let position = axPoint(item, kAXPositionAttribute as CFString), let size = axSize(item, kAXSizeAttribute as CFString),
                  axString(item, kAXRoleAttribute as CFString) == kAXWindowRole,
                  axString(item, kAXTitleAttribute as CFString) == title else { return false }
            return sameRect(CGRect(origin: position, size: size), bounds)
        }
        guard matches.count == 1, let window = matches.first, !containsSensitiveInput(window) else { throw WindowError.window }
        return BoundWindow(token: token, window: window, rect: bounds)
    }

    private func currentWindow() throws -> BoundWindow {
        guard let prior = bound, AXIsProcessTrusted() else { throw WindowError.access }
        let now = try lookup()
        guard CFEqual(prior.window, now.window) else { throw WindowError.stale }
        return now
    }

    private func contains(_ root: AXUIElement, _ item: AXUIElement) -> Bool {
        var pending = [root]
        var seen = 0
        while let current = pending.popLast() {
            seen += 1
            if seen > maximumNodes { return false }
            if CFEqual(current, item) { return true }
            pending.append(contentsOf: axElements(current, kAXChildrenAttribute as CFString))
        }
        return false
    }

    private func capture(filter: SCContentFilter, config: SCStreamConfiguration) async throws -> CGImage {
        try await withCheckedThrowingContinuation { continuation in
            frameLog.debug("capture")
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: config) { image, error in
                if let image { continuation.resume(returning: image) }
                else { continuation.resume(throwing: error ?? WindowError.screen) }
            }
        }
    }

    private func jpeg(_ image: CGImage) throws -> Data {
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil) else { throw WindowError.screen }
        CGImageDestinationAddImage(destination, image, [kCGImageDestinationLossyCompressionQuality: 0.62] as CFDictionary)
        guard CGImageDestinationFinalize(destination) else { throw WindowError.screen }
        return data as Data
    }
}

private final class Server {
    let window: ComputerWindow
    init(windowSelection: String) throws {
        guard let selection = Token(windowSelection) else { throw WindowError.invalid }
        window = ComputerWindow(selection)
    }

    func run() async {
        frameLog.debug("ready")
        while let line = readLine(strippingNewline: true) {
            guard line.utf8.count <= maximumRequestBytes, let data = line.data(using: .utf8),
                  let request = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let id = request["id"] as? Int else { continue }
            let reply: [String: Any]
            do {
                guard let action = request["action"] as? String else { throw WindowError.invalid }
                let value: [String: Any]
                switch action {
                case "bind": value = try window.bind()
                case "observe": value = try window.observe()
                case "press", "type_text", "scroll", "press_key": value = try window.perform(request)
                case "frame": value = try await window.frame()
                default: throw WindowError.invalid
                }
                reply = ["id": id, "ok": true, "value": value]
            } catch {
                let failure = (error as? WindowError) ?? .unknown
                reply = ["id": id, "ok": false, "code": failure.rawValue, "error": "computer-window: \(failure)"]
            }
            print(json(reply)); fflush(stdout)
        }
    }
}

@main
private struct Main {
    static func main() async {
        if CommandLine.arguments.count == 2, CommandLine.arguments[1] == "--access-status" {
            print(!AXIsProcessTrusted() ? "accessibility-required" : CGPreflightScreenCaptureAccess() ? "ready" : "screen-recording-required")
            return
        }
        if CommandLine.arguments.count == 2, CommandLine.arguments[1] == "--request-access" {
            if !AXIsProcessTrusted() {
                AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)
                print("accessibility-required")
            } else if !CGPreflightScreenCaptureAccess() {
                CGRequestScreenCaptureAccess(); print("screen-recording-required")
            } else { print("ready") }
            return
        }
        if CommandLine.arguments.count == 2, CommandLine.arguments[1] == "--pick" {
            if let selection = ComputerWindow.pick() { print(selection) }
            return
        }
        guard CommandLine.arguments.count == 3, CommandLine.arguments[1] == "--window" else {
            FileHandle.standardError.write(Data("usage: computer-window --pick | --request-access | --window pid:cgWindowID:launchMicros\n".utf8)); exit(2)
        }
        do { try await Server(windowSelection: CommandLine.arguments[2]).run() }
        catch { FileHandle.standardError.write(Data("computer-window: \(error)\n".utf8)); exit(2) }
    }
}

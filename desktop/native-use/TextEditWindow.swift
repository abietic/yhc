import AppKit
import ApplicationServices
import CryptoKit
import Foundation
import ImageIO
import ScreenCaptureKit
import UniformTypeIdentifiers
import OSLog

private let frameLog = Logger(subsystem: "com.abietic.yhc.native", category: "textedit")

private let textEditBundleID = "com.apple.TextEdit"
private let maximumDocumentBytes = 64 * 1024
private let maximumAppendBytes = 4096
private let maximumRequestBytes = maximumAppendBytes * 6 + 512

private enum PilotError: Error, CustomStringConvertible {
    case access, screen, application, document, window, editor, stale, invalid
    case outcomeUnknown

    var description: String {
        switch self {
        case .access: return "Accessibility permission is unavailable."
        case .screen: return "Screen recording permission is unavailable."
        case .application: return "The approved TextEdit application is unavailable."
        case .document: return "The approved document is unavailable."
        case .window: return "The approved TextEdit window is unavailable."
        case .editor: return "The approved TextEdit editor is unavailable."
        case .stale: return "The document changed. Bind and observe again."
        case .invalid: return "The request is invalid."
        case .outcomeUnknown: return "The text change outcome is unknown. Observe before another write."
        }
    }
}

private func value(_ element: AXUIElement, _ attribute: CFString) -> CFTypeRef? {
    AXUIElementSetMessagingTimeout(element, 1)
    var result: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, attribute, &result) == .success else { return nil }
    return result
}

private func string(_ element: AXUIElement, _ attribute: CFString) -> String? {
    value(element, attribute) as? String
}

private func elements(_ owner: AXUIElement, _ attribute: CFString) -> [AXUIElement] {
    value(owner, attribute) as? [AXUIElement] ?? []
}

private func documentEditor(in window: AXUIElement) throws -> AXUIElement {
    var pending = elements(window, kAXChildrenAttribute as CFString)
    var visited = 0
    var editor: AXUIElement?
    while let item = pending.popLast() {
        visited += 1
        guard visited + pending.count <= 512,
              let role = string(item, kAXRoleAttribute as CFString) else { throw PilotError.window }
        if [kAXSheetRole, kAXDialogSubrole, kAXTabGroupRole].contains(role) { throw PilotError.window }
        if role == kAXTextAreaRole {
            guard editor == nil else { throw PilotError.editor }
            editor = item
        } else {
            pending += elements(item, kAXChildrenAttribute as CFString)
        }
    }
    guard let editor else { throw PilotError.editor }
    return editor
}

private func digest(_ text: String) -> String {
    SHA256.hash(data: Data(text.utf8)).map { String(format: "%02x", $0) }.joined()
}

private func json(_ value: Any) -> String {
    let data = try! JSONSerialization.data(withJSONObject: value, options: [.sortedKeys])
    return String(decoding: data, as: UTF8.self)
}

private struct FileIdentity: Equatable {
    let device: dev_t
    let inode: ino_t
    let size: off_t
    let modifiedSeconds: Int
    let modifiedNanoseconds: Int

    init(_ stat: Darwin.stat) {
        device = stat.st_dev
        inode = stat.st_ino
        size = stat.st_size
        modifiedSeconds = Int(stat.st_mtimespec.tv_sec)
        modifiedNanoseconds = Int(stat.st_mtimespec.tv_nsec)
    }
}

private final class ApprovedDocument {
    let path: String
    let url: URL
    private let heldFile: FileHandle
    let identity: FileIdentity

    init(path: String) throws {
        guard path.hasPrefix("/"), path.utf8.count <= 4096 else { throw PilotError.invalid }
        let candidate = URL(fileURLWithPath: path).resolvingSymlinksInPath().standardizedFileURL
        guard candidate.pathExtension.lowercased() == "txt" else { throw PilotError.document }
        var original = Darwin.stat()
        guard lstat(path, &original) == 0, (original.st_mode & S_IFMT) == S_IFREG,
              original.st_uid == getuid(), original.st_nlink == 1, original.st_size >= 0,
              original.st_size <= maximumDocumentBytes else { throw PilotError.document }
        let fd = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        guard fd >= 0 else { throw PilotError.document }
        heldFile = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        var opened = Darwin.stat()
        guard fstat(fd, &opened) == 0, FileIdentity(original) == FileIdentity(opened) else { throw PilotError.document }
        let byteCount = Int(opened.st_size)
        var bytes = [UInt8](repeating: 0, count: byteCount)
        var offset = 0
        while offset < byteCount {
            let readCount = bytes.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress!.advanced(by: offset), byteCount - offset) }
            guard readCount > 0 else { throw PilotError.document }
            offset += readCount
        }
        var final = Darwin.stat()
        guard fstat(fd, &final) == 0, FileIdentity(opened) == FileIdentity(final),
              String(bytes: bytes, encoding: .utf8) != nil else { throw PilotError.document }
        self.path = path
        url = candidate
        identity = FileIdentity(final)
    }

    func checkStable() throws {
        var info = Darwin.stat()
        guard lstat(path, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
              info.st_uid == getuid(), info.st_nlink == 1,
              info.st_dev == identity.device, info.st_ino == identity.inode,
              info.st_size >= 0, info.st_size <= maximumDocumentBytes else { throw PilotError.stale }
    }
}

private struct BoundWindow {
    let pid: pid_t
    let window: AXUIElement
    let editor: AXUIElement
    let screenWindowID: CGWindowID
    let title: String
    let position: CGPoint
    let size: CGSize
}

private final class TextEditWindow {
    let document: ApprovedDocument
    private var bound: BoundWindow?

    init(document: ApprovedDocument) { self.document = document }

    func bind() throws -> [String: Any] {
        guard bound == nil else { throw PilotError.invalid }
        guard AXIsProcessTrusted() else { throw PilotError.access }
        guard CGPreflightScreenCaptureAccess() else { throw PilotError.screen }
        try document.checkStable()
        let found = try lookup()
        bound = found
        return [:]
    }

    func observe() throws -> [String: Any] {
        let snapshot = try current()
        guard let text = string(snapshot.editor, kAXValueAttribute as CFString), text.utf8.count <= maximumDocumentBytes else { throw PilotError.stale }
        _ = try current()
        return ["text": text, "revision": digest(text)]
    }

    func append(revision: String, text: String) throws -> [String: Any] {
        guard !text.isEmpty, text.utf8.count <= maximumAppendBytes, text.utf8.allSatisfy({ $0 != 0 }) else { throw PilotError.invalid }
        let snapshot = try current()
        guard let before = string(snapshot.editor, kAXValueAttribute as CFString), digest(before) == revision else { throw PilotError.stale }
        guard before.utf8.count <= maximumDocumentBytes - text.utf8.count else { throw PilotError.invalid }
        _ = try current()
        var requested = CFRange(location: before.utf16.count, length: 0)
        guard let requestedValue = AXValueCreate(.cfRange, &requested),
              AXUIElementSetAttributeValue(snapshot.editor, kAXSelectedTextRangeAttribute as CFString, requestedValue) == .success else {
            throw PilotError.outcomeUnknown
        }
        let rechecked = try current()
        guard let visible = string(rechecked.editor, kAXValueAttribute as CFString), visible.utf8.elementsEqual(before.utf8),
              let rangeValue = value(rechecked.editor, kAXSelectedTextRangeAttribute as CFString),
              CFGetTypeID(rangeValue) == AXValueGetTypeID() else { throw PilotError.stale }
        let selected = unsafeBitCast(rangeValue, to: AXValue.self)
        var actual = CFRange()
        guard AXValueGetValue(selected, .cfRange, &actual), actual.location == requested.location, actual.length == 0 else {
            throw PilotError.stale
        }
        try document.checkStable()
        let result = AXUIElementSetAttributeValue(rechecked.editor, kAXSelectedTextAttribute as CFString, text as CFTypeRef)
        guard result == .success else { throw PilotError.outcomeUnknown }
        guard let after = try? current(), let afterText = string(after.editor, kAXValueAttribute as CFString),
              afterText.utf8.elementsEqual((before + text).utf8) else { throw PilotError.outcomeUnknown }
        try document.checkStable()
        return ["revision": digest(afterText)]
    }

    func frame() async throws -> [String: Any] {
        _ = try current()
        guard CGPreflightScreenCaptureAccess() else { throw PilotError.screen }
        let content = try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: true)
        let latest = try current()
        let candidates = content.windows.filter { item in
            item.windowID == latest.screenWindowID && item.owningApplication?.processID == latest.pid &&
            item.title == latest.title && item.frame.equalTo(CGRect(origin: latest.position, size: latest.size))
        }
        guard candidates.count == 1, let window = candidates.first else { throw PilotError.stale }
        let filter = SCContentFilter(desktopIndependentWindow: window)
        let config = SCStreamConfiguration()
        let scale = min(1, min(1024 / max(window.frame.width, 1), 768 / max(window.frame.height, 1)))
        config.width = max(1, Int((window.frame.width * scale).rounded(.down)))
        config.height = max(1, Int((window.frame.height * scale).rounded(.down)))
        config.showsCursor = false
        config.capturesAudio = false
        config.ignoreShadowsSingleWindow = true
        if #available(macOS 14.2, *) { config.includeChildWindows = false }
        let image = try await capture(filter: filter, config: config)
        _ = try current()
        let bytes = try jpeg(image)
        guard bytes.count <= 1024 * 1024 else { throw PilotError.stale }
        return ["width": image.width, "height": image.height, "jpeg": bytes.base64EncodedString()]
    }

    private func capture(filter: SCContentFilter, config: SCStreamConfiguration) async throws -> CGImage {
        try await withCheckedThrowingContinuation { continuation in
            frameLog.debug("capture")
            SCScreenshotManager.captureImage(contentFilter: filter, configuration: config) { image, error in
                if let image { continuation.resume(returning: image) }
                else { continuation.resume(throwing: error ?? PilotError.screen) }
            }
        }
    }

    private func jpeg(_ image: CGImage) throws -> Data {
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, UTType.jpeg.identifier as CFString, 1, nil) else { throw PilotError.screen }
        CGImageDestinationAddImage(destination, image, [kCGImageDestinationLossyCompressionQuality: 0.62] as CFDictionary)
        guard CGImageDestinationFinalize(destination) else { throw PilotError.screen }
        return data as Data
    }

    private func current() throws -> BoundWindow {
        guard let prior = bound else { throw PilotError.stale }
        guard AXIsProcessTrusted() else { throw PilotError.access }
        try document.checkStable()
        let now = try lookup(previous: prior)
        guard now.pid == prior.pid, CFEqual(now.window, prior.window), CFEqual(now.editor, prior.editor),
              now.screenWindowID == prior.screenWindowID else { throw PilotError.stale }
        return now
    }

    private func lookup(previous: BoundWindow? = nil) throws -> BoundWindow {
        let apps = NSRunningApplication.runningApplications(withBundleIdentifier: textEditBundleID)
        guard apps.count == 1, let app = apps.first,
              app.bundleURL?.standardizedFileURL.path == "/System/Applications/TextEdit.app" else { throw PilotError.application }
        let window: AXUIElement
        if let previous {
            guard previous.pid == app.processIdentifier else { throw PilotError.stale }
            window = previous.window
        } else {
            let application = AXUIElementCreateApplication(app.processIdentifier)
            let matches = elements(application, kAXWindowsAttribute as CFString).filter {
                documentURL(string($0, kAXDocumentAttribute as CFString))?.path == document.url.path
            }
            guard matches.count == 1, let match = matches.first else { throw PilotError.window }
            window = match
        }
        guard documentURL(string(window, kAXDocumentAttribute as CFString))?.path == document.url.path,
              string(window, kAXRoleAttribute as CFString) == kAXWindowRole,
              !((value(window, kAXMinimizedAttribute as CFString) as? NSNumber)?.boolValue ?? false),
              let title = string(window, kAXTitleAttribute as CFString), title.utf8.count <= 512,
              let position = point(window, kAXPositionAttribute as CFString), let size = size(window, kAXSizeAttribute as CFString),
              size.width > 0, size.height > 0,
              elements(window, "AXSheets" as CFString).isEmpty else { throw PilotError.window }
        let editor = try documentEditor(in: window)
        let identifier = try screenWindowID(pid: app.processIdentifier, title: title, position: position, size: size, knownID: previous?.screenWindowID)
        return BoundWindow(pid: app.processIdentifier, window: window, editor: editor, screenWindowID: identifier, title: title, position: position, size: size)
    }

    private func screenWindowID(pid: pid_t, title: String, position: CGPoint, size: CGSize, knownID: CGWindowID?) throws -> CGWindowID {
        let options: CGWindowListOption = knownID == nil ? [.optionOnScreenOnly, .excludeDesktopElements] : [.optionIncludingWindow]
        let list = CGWindowListCopyWindowInfo(options, knownID ?? kCGNullWindowID) as? [[String: Any]] ?? []
        let ids = list.compactMap { row -> CGWindowID? in
            guard (row[kCGWindowIsOnscreen as String] as? NSNumber)?.boolValue == true,
                  (row[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value == pid,
                  (row[kCGWindowName as String] as? String) == title,
                  let number = row[kCGWindowNumber as String] as? NSNumber,
                  let bounds = row[kCGWindowBounds as String] as? NSDictionary,
                  let rect = CGRect(dictionaryRepresentation: bounds), rect.origin == position, rect.size == size else { return nil }
            return CGWindowID(number.uint32Value)
        }
        guard ids.count == 1, let id = ids.first else { throw PilotError.window }
        return id
    }
}

private func documentURL(_ raw: String?) -> URL? {
    guard let raw else { return nil }
    if let url = URL(string: raw), url.isFileURL { return url.standardizedFileURL }
    return raw.hasPrefix("/") ? URL(fileURLWithPath: raw).standardizedFileURL : nil
}

private func point(_ element: AXUIElement, _ attribute: CFString) -> CGPoint? {
    guard let raw = value(element, attribute), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    let item = unsafeBitCast(raw, to: AXValue.self)
    var result = CGPoint.zero
    return AXValueGetValue(item, .cgPoint, &result) ? result : nil
}

private func size(_ element: AXUIElement, _ attribute: CFString) -> CGSize? {
    guard let raw = value(element, attribute), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    let item = unsafeBitCast(raw, to: AXValue.self)
    var result = CGSize.zero
    return AXValueGetValue(item, .cgSize, &result) ? result : nil
}

private final class Server {
    let window: TextEditWindow
    init(path: String) throws { window = TextEditWindow(document: try ApprovedDocument(path: path)) }

    func run() async {
        frameLog.debug("ready")
        while let line = readLine(strippingNewline: true) {
            guard line.utf8.count <= maximumRequestBytes,
                  let data = line.data(using: .utf8),
                  let request = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let id = request["id"] as? Int else { continue }
            let reply: [String: Any]
            do {
                guard let action = request["action"] as? String else { throw PilotError.invalid }
                let output: [String: Any]
                switch action {
                case "bind": output = try window.bind()
                case "observe": output = try window.observe()
                case "append":
                    guard let revision = request["revision"] as? String, revision.count == 64,
                          let text = request["text"] as? String else { throw PilotError.invalid }
                    output = try window.append(revision: revision, text: text)
                case "frame": output = try await window.frame()
                default: throw PilotError.invalid
                }
                reply = ["id": id, "ok": true, "value": output]
            } catch {
                reply = ["id": id, "ok": false, "error": "textedit-window: \((error as? PilotError) ?? .window)"]
            }
            print(json(reply))
            fflush(stdout)
        }
    }
}

@main
private struct Main {
    static func main() async {
        if CommandLine.arguments.count == 2, CommandLine.arguments[1] == "--request-access" {
            if !AXIsProcessTrusted() {
                AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)
                print("accessibility-required")
            } else if !CGPreflightScreenCaptureAccess() {
                CGRequestScreenCaptureAccess()
                print("screen-recording-required")
            } else {
                print("ready")
            }
            return
        }
        guard CommandLine.arguments.count == 3, CommandLine.arguments[1] == "--document" else {
            FileHandle.standardError.write(Data("usage: textedit-window --document /absolute/plain.txt | --request-access\n".utf8))
            exit(2)
        }
        do { try await Server(path: CommandLine.arguments[2]).run() }
        catch { FileHandle.standardError.write(Data("textedit-window: \(error)\n".utf8)); exit(2) }
    }
}

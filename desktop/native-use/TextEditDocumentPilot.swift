import AppKit
import ApplicationServices
import CryptoKit
import Darwin
import Foundation

private let textEditBundleID = "com.apple.TextEdit"
private let takeoverFilename = ".yhc-textedit-takeover"
private let maximumDocumentBytes = 1 << 20

private enum PilotError: Error, CustomStringConvertible {
  case access, application, focus, window, editor, paused, stale
  case input(String)
  var description: String {
    switch self {
    case .access:
      return "Accessibility is not authorized. Grant it only to this temporary pilot binary."
    case .application: return "The system TextEdit application is not running exactly once."
    case .focus:
      return "TextEdit is not frontmost. Return to the approved document and observe again."
    case .window: return "The focused TextEdit window is not the approved temporary document."
    case .editor: return "The approved document text editor is unavailable."
    case .paused: return "Human takeover is active. Return control and observe again."
    case .stale: return "The approved document changed while it was being observed. Observe again."
    case .input(let message): return message
    }
  }
}

private struct FileIdentity: Equatable {
  let device: dev_t
  let inode: ino_t
  let size: off_t
  let links: nlink_t
  let modifiedSeconds: Int
  let modifiedNanoseconds: Int
  init(_ value: stat) {
    device = value.st_dev
    inode = value.st_ino
    size = value.st_size
    links = value.st_nlink
    modifiedSeconds = Int(value.st_mtimespec.tv_sec)
    modifiedNanoseconds = Int(value.st_mtimespec.tv_nsec)
  }
}

private final class TrustedRoot {
  let url: URL
  let fd: Int32
  init(path: String) throws {
    guard path.hasPrefix("/") else { throw PilotError.input("An absolute path is required.") }
    let candidate = URL(fileURLWithPath: path).standardizedFileURL
    let temporary = FileManager.default.temporaryDirectory.standardizedFileURL
    guard candidate.deletingLastPathComponent().path == temporary.path else {
      throw PilotError.input(
        "The private root must be a direct child of the system temporary directory.")
    }
    var before = stat()
    guard lstat(candidate.path, &before) == 0, (before.st_mode & S_IFMT) == S_IFDIR,
      before.st_uid == getuid(), (before.st_mode & 0o077) == 0
    else {
      throw PilotError.input("The private root must be a 0700 directory owned by this user.")
    }
    let opened = open(candidate.path, O_RDONLY | O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
    guard opened >= 0 else { throw PilotError.input("Cannot open the private temporary root.") }
    var after = stat()
    guard fstat(opened, &after) == 0, FileIdentity(before) == FileIdentity(after) else {
      close(opened)
      throw PilotError.input("The private temporary root changed while opening.")
    }
    url = candidate
    fd = opened
  }
  deinit { close(fd) }
  func takeoverActive() throws -> Bool {
    var info = stat()
    if fstatat(fd, takeoverFilename, &info, AT_SYMLINK_NOFOLLOW) != 0 {
      if errno == ENOENT { return false }
      throw PilotError.input("Cannot inspect takeover state.")
    }
    guard (info.st_mode & S_IFMT) == S_IFREG, info.st_uid == getuid(), (info.st_mode & 0o077) == 0,
      info.st_nlink == 1
    else { throw PilotError.input("The takeover state is invalid.") }
    return true
  }
  func pause() throws {
    if try takeoverActive() { return }
    let state = openat(
      fd, takeoverFilename, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW, 0o600)
    guard state >= 0 else { throw PilotError.input("Cannot start human takeover.") }
    defer { close(state) }
    let bytes = Array("human takeover\n".utf8)
    let written = bytes.withUnsafeBytes { write(state, $0.baseAddress, bytes.count) }
    guard written == bytes.count, fsync(state) == 0 else {
      _ = unlinkat(fd, takeoverFilename, 0)
      throw PilotError.input("Cannot record human takeover.")
    }
  }
  func resume() throws {
    guard try takeoverActive() else { return }
    guard unlinkat(fd, takeoverFilename, 0) == 0 else {
      throw PilotError.input("Cannot return control.")
    }
  }
}

private final class ApprovedDocument {
  private let root: TrustedRoot
  private let name: String
  let url: URL
  init(root: TrustedRoot, path: String) throws {
    guard path.hasPrefix("/") else { throw PilotError.input("An absolute path is required.") }
    let candidate = URL(fileURLWithPath: path).standardizedFileURL
    let basename = candidate.lastPathComponent
    guard candidate.deletingLastPathComponent().path == root.url.path, !basename.isEmpty,
      basename != ".", basename != "..", basename != takeoverFilename, !basename.contains("/")
    else {
      throw PilotError.input(
        "The approved document must be a direct child of the private temporary root.")
    }
    self.root = root
    name = basename
    url = root.url.appendingPathComponent(basename)
    _ = try read()
  }
  func read() throws -> (Data, FileIdentity) {
    let descriptor = openat(root.fd, name, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
    guard descriptor >= 0 else {
      throw PilotError.input("The approved document is unavailable or is no longer a regular file.")
    }
    defer { close(descriptor) }
    var before = stat()
    guard fstat(descriptor, &before) == 0, (before.st_mode & S_IFMT) == S_IFREG,
      before.st_uid == getuid(), before.st_nlink == 1, before.st_size >= 0,
      before.st_size <= maximumDocumentBytes
    else {
      throw PilotError.input(
        "The approved document has an unsafe type, owner, link count, or size.")
    }
    var bytes = [UInt8](repeating: 0, count: Int(before.st_size))
    var offset = 0
    while offset < bytes.count {
      let remaining = bytes.count - offset
      let count = bytes.withUnsafeMutableBytes {
        Darwin.read(descriptor, $0.baseAddress!.advanced(by: offset), remaining)
      }
      guard count > 0 else { throw PilotError.stale }
      offset += count
    }
    var after = stat()
    guard fstat(descriptor, &after) == 0, FileIdentity(before) == FileIdentity(after) else {
      throw PilotError.stale
    }
    return (Data(bytes), FileIdentity(after))
  }
}

private func axValue(_ owner: AXUIElement, _ attribute: CFString) -> CFTypeRef? {
  AXUIElementSetMessagingTimeout(owner, 1)
  var value: CFTypeRef?
  return AXUIElementCopyAttributeValue(owner, attribute, &value) == .success ? value : nil
}
private func axString(_ owner: AXUIElement, _ attribute: CFString) -> String? {
  guard let value = axValue(owner, attribute), CFGetTypeID(value) == CFStringGetTypeID() else {
    return nil
  }
  return value as? String
}
private func axElement(_ owner: AXUIElement, _ attribute: CFString) -> AXUIElement? {
  guard let value = axValue(owner, attribute), CFGetTypeID(value) == AXUIElementGetTypeID() else {
    return nil
  }
  return unsafeBitCast(value, to: AXUIElement.self)
}
private func axElements(_ owner: AXUIElement, _ attribute: CFString) -> [AXUIElement] {
  guard let value = axValue(owner, attribute), CFGetTypeID(value) == CFArrayGetTypeID(),
    let values = value as? [CFTypeRef]
  else { return [] }
  return values.compactMap {
    CFGetTypeID($0) == AXUIElementGetTypeID() ? unsafeBitCast($0, to: AXUIElement.self) : nil
  }
}
private func descendants(_ root: AXUIElement, depth: Int = 12) -> [AXUIElement] {
  guard depth > 0 else { return [] }
  let children = axElements(root, kAXChildrenAttribute as CFString)
  return children + children.flatMap { descendants($0, depth: depth - 1) }
}
private func digest(_ data: Data) -> String {
  SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
}

private final class TextEditPilot {
  private let root: TrustedRoot
  private let document: ApprovedDocument
  init(root: TrustedRoot, document: ApprovedDocument) {
    self.root = root
    self.document = document
  }
  private func documentURL(_ value: String?) -> URL? {
    guard let value else { return nil }
    if let fileURL = URL(string: value), fileURL.isFileURL { return fileURL.standardizedFileURL }
    guard value.hasPrefix("/") else { return nil }
    return URL(fileURLWithPath: value).standardizedFileURL
  }
  func observe() throws -> [String: Any] {
    guard !(try root.takeoverActive()) else { throw PilotError.paused }
    let first = try document.read()
    guard AXIsProcessTrusted() else { throw PilotError.access }
    let apps = NSRunningApplication.runningApplications(withBundleIdentifier: textEditBundleID)
    guard apps.count == 1, let app = apps.first,
      app.bundleURL?.standardizedFileURL.path == "/System/Applications/TextEdit.app"
    else { throw PilotError.application }
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier else {
      throw PilotError.focus
    }
    let application = AXUIElementCreateApplication(app.processIdentifier)
    guard let window = axElement(application, kAXFocusedWindowAttribute as CFString),
      documentURL(axString(window, kAXDocumentAttribute as CFString))?.path == document.url.path
    else { throw PilotError.window }
    let editors = descendants(window).filter {
      axString($0, kAXRoleAttribute as CFString) == kAXTextAreaRole
    }
    guard editors.count == 1, let editor = editors.first,
      let visible = axString(editor, kAXValueAttribute as CFString),
      let disk = String(data: first.0, encoding: .utf8),
      visible.utf8.elementsEqual(first.0)
        || (disk.hasSuffix("\n") && visible.utf8.elementsEqual((disk + "\n").utf8))
    else { throw PilotError.stale }
    let second = try document.read()
    guard first.0 == second.0, first.1 == second.1, !(try root.takeoverActive()),
      NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier,
      let focused = axElement(application, kAXFocusedWindowAttribute as CFString),
      CFEqual(focused, window)
    else { throw PilotError.stale }
    return ["disk_sha256": digest(second.0), "text_bytes": second.0.count]
  }
}

private final class MCPServer {
  private let pilot: TextEditPilot
  init(pilot: TextEditPilot) { self.pilot = pilot }
  func run() {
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
      let id = request["id"]
    else { return }
    guard let method = request["method"] as? String,
      ["initialize", "ping", "tools/list", "tools/call"].contains(method)
    else {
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
        "protocolVersion": "2025-06-18", "capabilities": ["tools": [:]],
        "serverInfo": ["name": "yhc-textedit-document-pilot", "version": "0.1"],
      ]
    case "tools/list":
      return [
        "tools": [
          [
            "name": "observe",
            "description": "Observe only the approved temporary TextEdit document.",
            "inputSchema": ["type": "object", "properties": [:], "additionalProperties": false],
            "annotations": [
              "readOnlyHint": true, "destructiveHint": false, "openWorldHint": false,
            ],
          ]
        ]
      ]
    case "tools/call": return call(request["params"] as? [String: Any] ?? [:])
    default: return result("Unsupported MCP method.", true)
    }
  }
  private func call(_ parameters: [String: Any]) -> [String: Any] {
    do {
      let arguments = parameters["arguments"] ?? [String: Any]()
      guard parameters["name"] as? String == "observe",
        (arguments as? [String: Any])?.isEmpty == true
      else { throw PilotError.input("observe accepts no arguments.") }
      let data = try JSONSerialization.data(withJSONObject: pilot.observe(), options: [.sortedKeys])
      return result(String(decoding: data, as: UTF8.self), false)
    } catch { return result("textedit-use: \(error)", true) }
  }
  private func result(_ text: String, _ error: Bool) -> [String: Any] {
    ["content": [["type": "text", "text": text]], "isError": error]
  }
  private func emit(_ response: [String: Any]) {
    guard let data = try? JSONSerialization.data(withJSONObject: response, options: [.sortedKeys])
    else { return }
    print(String(decoding: data, as: UTF8.self))
    fflush(stdout)
  }
}

func usage() -> Never {
  FileHandle.standardError.write(
    Data(
      "usage: textedit-document-pilot --textedit-document /absolute/file.txt --temporary-root /system/tmp/root | control --temporary-root /system/tmp/root pause|resume | validate --textedit-document /absolute/file.txt --temporary-root /system/tmp/root\n"
        .utf8))
  exit(2)
}
let arguments = CommandLine.arguments
do {
  if arguments.count == 5, arguments[1] == "control", arguments[2] == "--temporary-root",
    ["pause", "resume"].contains(arguments[4])
  {
    let root = try TrustedRoot(path: arguments[3])
    if arguments[4] == "pause" { try root.pause() } else { try root.resume() }
    print(arguments[4] == "pause" ? "paused" : "resumed")
  } else if arguments.count == 5, arguments[1] == "--textedit-document",
    arguments[3] == "--temporary-root"
  {
    let root = try TrustedRoot(path: arguments[4])
    let document = try ApprovedDocument(root: root, path: arguments[2])
    MCPServer(pilot: TextEditPilot(root: root, document: document)).run()
  } else if arguments.count == 6, arguments[1] == "validate", arguments[2] == "--textedit-document",
    arguments[4] == "--temporary-root"
  {
    let root = try TrustedRoot(path: arguments[5])
    let document = try ApprovedDocument(root: root, path: arguments[3])
    print("document=trusted bytes=\(try document.read().0.count)")
  } else {
    usage()
  }
} catch {
  FileHandle.standardError.write(Data("textedit-use: \(error)\n".utf8))
  exit(2)
}

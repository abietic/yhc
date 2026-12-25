import AppKit
import ApplicationServices

// A disposable, test-only AX target. No PID, window ID, text or command is
// accepted from the caller. Both windows belong to our own child process.
let arguments = CommandLine.arguments
guard arguments.count == 2 || (arguments.count == 3 && arguments[2] == "--fixture") else { exit(2) }
let folder = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
func file(_ name: String) -> URL { folder.appendingPathComponent(name) }
func exists(_ name: String) -> Bool { FileManager.default.fileExists(atPath: file(name).path) }
func save(_ name: String, _ body: [String: Any]) throws {
    try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]).write(to: file(name), options: .atomic)
}
let title = "YHC · Background selection"
func fixture() {
    let app = NSApplication.shared
    app.setActivationPolicy(.accessory)
    func window(_ x: Int, _ initial: String) -> (NSWindow, NSTextView) {
        let w = NSWindow(contentRect: NSRect(x: x, y: 280, width: 320, height: 145),
                         styleMask: [.titled], backing: .buffered, defer: false)
        w.title = title
        let editor = NSTextView(frame: NSRect(x: 12, y: 81, width: 296, height: 50))
        editor.isRichText = false
        editor.font = .systemFont(ofSize: 22)
        editor.string = initial
        let locked = NSTextView(frame: NSRect(x: 12, y: 42, width: 296, height: 32))
        locked.string = "read only"
        locked.isEditable = false
        let button = NSButton(title: "No selection", target: nil, action: nil)
        button.frame = NSRect(x: 12, y: 5, width: 160, height: 32)
        for view in [editor, locked, button] { w.contentView!.addSubview(view) }
        w.orderFrontRegardless()
        return (w, editor)
    }
    let (target, editor) = window(30, "abcdefg")
    let (other, sibling) = window(380, "unchanged")
    final class Recorder { var changes: [String] = [] }
    let record = Recorder()
    let token = NotificationCenter.default.addObserver(forName: NSText.didChangeNotification, object: editor, queue: .main) { _ in
        record.changes.append(editor.string)
    }
    var tick = 0
    Timer.scheduledTimer(withTimeInterval: 0.1, repeats: true) { _ in
        tick += 1
        if tick == 3 { try? save("ready", [:]) }
        if let view = target.contentView, let image = view.bitmapImageRepForCachingDisplay(in: view.bounds) {
            view.cacheDisplay(in: view.bounds, to: image)
            try? image.representation(using: .jpeg, properties: [:])?.write(to: file(String(format: "%06d.jpg", tick * 100)))
        }
        if exists("finish") || tick > 300 || getppid() == 1 {
            try? save("target.json", ["changes": record.changes, "sibling": sibling.string, "value": editor.string,
                                     "background": !target.isKeyWindow && !other.isKeyWindow && !app.isActive])
            NotificationCenter.default.removeObserver(token)
            app.terminate(nil)
        }
    }
    app.run()
}
if arguments.count == 3 { fixture(); exit(0) }
// A fresh directory keeps stale results and control files out of this run.
try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)

enum Failure: String, Error { case access, fixture, focus, unsupported, stale, readback, timeout }
func require(_ condition: Bool, _ reason: Failure) throws {
    if !condition { throw reason }
}
func wait(_ name: String) throws {
    for _ in 0..<150 {
        if exists(name) { return }
        usleep(40_000)
    }
    throw Failure.timeout
}
func read(_ name: String) throws -> [String: Any] {
    try JSONSerialization.jsonObject(with: Data(contentsOf: file(name))) as! [String: Any]
}
func get(_ node: AXUIElement, _ name: String) -> CFTypeRef? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(node, name as CFString, &value) == .success else { return nil }
    return value
}
func canSet(_ node: AXUIElement, _ name: String) -> Bool {
    var allowed: DarwinBoolean = false
    return AXUIElementIsAttributeSettable(node, name as CFString, &allowed) == .success && allowed.boolValue
}
let selection = kAXSelectedTextRangeAttribute, selected = kAXSelectedTextAttribute
func range(_ node: AXUIElement) -> CFRange? {
    var value = CFRange()
    guard let raw = get(node, selection), CFGetTypeID(raw) == AXValueGetTypeID(),
          AXValueGetValue(raw as! AXValue, .cfRange, &value) else { return nil }
    return value
}
func available(_ node: AXUIElement) -> Bool {
    get(node, kAXRoleAttribute) as? String == kAXTextAreaRole && canSet(node, kAXValueAttribute) &&
        canSet(node, selection) && canSet(node, selected) && range(node) != nil
}
var report: [String: Any] = ["passed": false]
func run() throws {
    try require(AXIsProcessTrusted(), .access)
    let own = URL(fileURLWithPath: CommandLine.arguments[0])
    let target = Process(), front = Process()
    target.executableURL = own
    target.arguments = [folder.path, "--fixture"]
    front.executableURL = own.deletingLastPathComponent().appendingPathComponent("ForegroundEditor")
    front.arguments = [folder.path]
    try target.run()
    defer {
        for (process, flag) in [(front,"stop"),(target,"finish")] where process.isRunning {
            try? save(flag, [:])
            for _ in 0..<50 where process.isRunning { usleep(20_000) }
            if process.isRunning { process.terminate() }
            process.waitUntilExit()
        }
    }
    try wait("ready")
    try front.run()
    try wait("typed")
    func checkFocus() throws {
        try require(front.isRunning && target.isRunning &&
            NSWorkspace.shared.frontmostApplication?.processIdentifier == front.processIdentifier, .focus)
    }
    try checkFocus()
    let app = AXUIElementCreateApplication(target.processIdentifier)
    AXUIElementSetMessagingTimeout(app, 1)
    func children(_ node: AXUIElement) -> [AXUIElement] {
        get(node, kAXChildrenAttribute) as? [AXUIElement] ?? []
    }
    func windows() -> [AXUIElement] {
        (get(app, kAXWindowsAttribute) as? [AXUIElement] ?? []).filter { get($0,kAXTitleAttribute) as? String == title }
    }
    let all = windows()
    try require(all.count == 2, .fixture)
    let chosen = all.filter { children($0).contains { get($0,kAXValueAttribute) as? String == "abcdefg" } }
    guard chosen.count == 1, let window = chosen.first,
          let editor = children(window).first(where: { get($0,kAXValueAttribute) as? String == "abcdefg" }),
          let locked = children(window).first(where: { get($0,kAXValueAttribute) as? String == "read only" }),
          let button = children(window).first(where: { get($0,kAXRoleAttribute) as? String == kAXButtonRole })
    else { throw Failure.fixture }
    report["sameTitleWindows"] = all.count
    report["capabilities"] = ["range": canSet(editor,selection), "text": canSet(editor,selected),
        "readOnlyRejected": !available(locked), "buttonRejected": !available(button)]
    try require(!available(locked) && !available(button) && available(editor), .unsupported)
    var observations = [[String: Any]]()
    func observe(_ expected: String, _ location: Int? = nil, _ length: Int = 0) throws {
        try checkFocus()
        try require(windows().contains { CFEqual($0, window) } && children(window).contains { CFEqual($0, editor) }, .stale)
        guard let value = get(editor,kAXValueAttribute) as? String, let r = range(editor) else { throw Failure.unsupported }
        observations.append(["value": value, "range": [r.location, r.location+r.length]])
        report["observations"] = observations
        try require(value == expected && (location == nil || (location == r.location && length == r.length)), .readback)
    }
    try observe("abcdefg")
    for (before, start, length, text, after, caret) in [
        ("abcdefg", 1, 5, "中文🙂", "a中文🙂g", 5), ("a中文🙂g", 3, 0, "Z", "a中文Z🙂g", 4)
    ] {
        var requested = CFRange(location: start, length: length)
        usleep(350_000)
        try checkFocus()
        try require(AXUIElementSetAttributeValue(editor, selection as CFString,
                    AXValueCreate(.cfRange, &requested)!) == .success, .unsupported)
        try observe(before, start, length)
        usleep(350_000)
        try checkFocus()
        guard let current = range(editor), current.location == start, current.length == length,
              get(editor,kAXValueAttribute) as? String == before, available(editor) else { throw Failure.stale }
        try require(AXUIElementSetAttributeValue(editor, selected as CFString, text as CFString) == .success, .unsupported)
        try observe(after, caret)
    }
    usleep(400_000)
}
do {
    try run()
} catch { report["failure"] = String(describing: error) }
if let target = try? read("target.json"), let focus = try? read("focus.json") {
    report["target"] = target
    report["focus"] = focus
    let sent = focus["keysSent"] as? Int ?? 0
    report["passed"] = report["failure"] == nil && target["changes"] as? [String] == ["a中文🙂g","a中文Z🙂g"] &&
        target["sibling"] as? String == "unchanged" && target["background"] as? Bool == true &&
        sent >= 10 && focus["keysReceived"] as? Int == sent && focus["outside"] as? Int == 0 &&
        focus["allExpected"] as? Bool == true
}
try save("selection.json",report)
if report["passed"] as? Bool != true { exit(1) }

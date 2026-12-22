import AppKit

let arguments = CommandLine.arguments
let directory = URL(fileURLWithPath: arguments[1], isDirectory: true)
let title = arguments[2]
let application = NSApplication.shared

let window = NSWindow(
    contentRect: NSRect(x: 120, y: 125, width: 400, height: 120),
    styleMask: [.titled, .closable],
    backing: .buffered,
    defer: false
)

final class ReceiptRecorder: NSObject {
    private let field: NSTextField
    private let file: URL
    private var values = [String]()
    private var lastValue = ""

    init(field: NSTextField, file: URL) {
        self.field = field
        self.file = file
    }

    private var ready = false

    private func write() {
        let body: [String: Any] = ["value": field.stringValue, "changes": values]
        guard let data = try? JSONSerialization.data(withJSONObject: body) else { return }
        try? data.write(to: file, options: .atomic)
    }

    @objc func sample() {
        let value = field.stringValue
        let changed = value != lastValue
        if changed {
            lastValue = value
            values.append(value)
        }
        if !ready {
            // A field notification must not bypass startup or erase an early edit.
            guard let rows = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements],
                                                        kCGNullWindowID) as? [[String: Any]],
                  receiptListed(rows, pid: getpid(), number: window.windowNumber, title: title) else { return }
            ready = true
        } else if !changed {
            return
        }
        write()
    }

    @objc func textDidChange(_ notification: Notification) {
        sample()
    }
}

// Only the opt-in ownership test creates the control file in its private root.
// Insert directly into this app's field editor. Never send global keystrokes.
final class ConcurrentEditor {
    var overlay: NSWindow?
    let editor = NSTextField(frame: NSRect(x: 12, y: 12, width: 365, height: 30))
    var expected = ""
    var pointer = NSPoint.zero
    var running = false
    var intact = true

    func inspect() -> NSTextView? {
        guard let front = overlay, front.isKeyWindow, application.isActive,
              let view = editor.currentEditor() as? NSTextView,
              front.firstResponder === view, view.string == expected,
              view.selectedRange() == NSRange(location: expected.utf16.count, length: 0),
              NSEvent.mouseLocation == pointer else {
            intact = false
            return nil
        }
        return view
    }

    func tick() {
        let request = directory.appendingPathComponent("editor-request")
        if let action = try? String(contentsOf: request, encoding: .utf8) {
            try? FileManager.default.removeItem(at: request)
            var answer = action
            switch action {
            case "cover", "replace":
                overlay?.orderOut(nil)
                let front = NSWindow(contentRect: window.contentRect(forFrameRect: window.frame),
                                     styleMask: [.titled, .closable], backing: .buffered, defer: false)
                front.isReleasedWhenClosed = false
                front.title = action == "replace" ? title : "YHC Concurrent Input"
                front.contentView!.addSubview(editor)
                editor.setAccessibilityLabel("编号")
                overlay = front
                if action == "replace" {
                    window.orderOut(nil)
                    editor.stringValue = ""
                }
                front.makeKeyAndOrderFront(nil)
                application.activate(ignoringOtherApps: true)
                front.makeFirstResponder(editor)
            case "start":
                pointer = NSEvent.mouseLocation
                running = true
            case "stop":
                running = false
                answer = inspect() != nil && intact && expected.count >= 3 ? String(expected.count) : "failed"
            case "verify":
                if editor.stringValue != "" || overlay?.title != title || window.isVisible { answer = "failed" }
            default: answer = "failed"
            }
            try? answer.write(to: directory.appendingPathComponent("editor-result"), atomically: true, encoding: .utf8)
        }
        if running, let view = inspect() {
            view.insertText("甲", replacementRange: view.selectedRange())
            expected.append("甲")
        }
    }
}

@main
struct ReceiptWindow {
    static func main() {
        guard arguments.count == 3 else { exit(64) }
        application.setActivationPolicy(.regular)
        window.title = title
        window.isReleasedWhenClosed = false

        let label = NSTextField(labelWithString: "编号")
        label.frame = NSRect(x: 18, y: 78, width: 350, height: 24)
        let field = NSTextField(frame: NSRect(x: 18, y: 28, width: 350, height: 33))
        field.setAccessibilityLabel("编号")
        window.contentView!.addSubview(label)
        window.contentView!.addSubview(field)

        application.finishLaunching()
        window.makeKeyAndOrderFront(nil)
        application.activate(ignoringOtherApps: true)
        window.makeFirstResponder(nil)
        let recorder = ReceiptRecorder(field: field, file: directory.appendingPathComponent("receipt-window.json"))
        recorder.sample()
        NotificationCenter.default.addObserver(recorder, selector: #selector(ReceiptRecorder.textDidChange(_:)), name: NSControl.textDidChangeNotification, object: field)
        Timer.scheduledTimer(timeInterval: 0.02, target: recorder, selector: #selector(ReceiptRecorder.sample), userInfo: nil, repeats: true)

        if FileManager.default.fileExists(atPath: directory.appendingPathComponent("enable-concurrent-editor").path) {
            let concurrent = ConcurrentEditor()
            Timer.scheduledTimer(withTimeInterval: 0.045, repeats: true) { _ in concurrent.tick() }
        }

        application.run()
    }
}

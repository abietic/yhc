import AppKit

let arguments = CommandLine.arguments
guard arguments.count == 3 else { exit(64) }

let directory = URL(fileURLWithPath: arguments[1], isDirectory: true)
let title = arguments[2]
let file = directory.appendingPathComponent("receipt-window.json")
let application = NSApplication.shared
// ComputerWindow.pick deliberately accepts only .regular applications.
application.setActivationPolicy(.regular)

let window = NSWindow(
    contentRect: NSRect(x: 120, y: 125, width: 400, height: 120),
    styleMask: [.titled, .closable],
    backing: .buffered,
    defer: false
)
window.title = title
window.isReleasedWhenClosed = false

let label = NSTextField(labelWithString: "编号")
label.frame = NSRect(x: 18, y: 78, width: 350, height: 24)
let field = NSTextField(frame: NSRect(x: 18, y: 28, width: 350, height: 33))
field.setAccessibilityLabel("编号")
window.contentView!.addSubview(label)
window.contentView!.addSubview(field)

final class ReceiptRecorder: NSObject {
    private let field: NSTextField
    private let file: URL
    private var values = [String]()
    private var lastValue = ""

    init(field: NSTextField, file: URL) {
        self.field = field
        self.file = file
    }

    func write() {
        let body: [String: Any] = ["value": field.stringValue, "changes": values]
        guard let data = try? JSONSerialization.data(withJSONObject: body) else { return }
        try? data.write(to: file, options: .atomic)
    }

    @objc func sample() {
        let value = field.stringValue
        guard value != lastValue else { return }
        lastValue = value
        values.append(value)
        write()
    }

    @objc func textDidChange(_ notification: Notification) {
        sample()
    }
}

application.finishLaunching()
window.makeKeyAndOrderFront(nil)
application.activate(ignoringOtherApps: true)
window.makeFirstResponder(nil)
let recorder = ReceiptRecorder(field: field, file: file)
recorder.write()
NotificationCenter.default.addObserver(recorder, selector: #selector(ReceiptRecorder.textDidChange(_:)), name: NSControl.textDidChangeNotification, object: field)
Timer.scheduledTimer(timeInterval: 0.02, target: recorder, selector: #selector(ReceiptRecorder.sample), userInfo: nil, repeats: true)

application.run()

import AppKit
import CoreGraphics

// Test keystrokes are addressed to this process and never to the global keyboard.
let eventTag: Int64 = 37957
final class TypingView: NSTextView {
    var received = 0

    override func keyDown(with event: NSEvent) {
        guard event.cgEvent?.getIntegerValueField(.eventSourceUserData) == eventTag else { return }
        received += 1
        if event.characters == "x" { insertText("x", replacementRange: selectedRange()) }
    }
}

let directory = URL(fileURLWithPath: CommandLine.arguments[1], isDirectory: true)
func writeEvidence(_ name: String, _ data: Data = Data()) {
    do { try data.write(to: directory.appendingPathComponent(name), options: .atomic) }
    catch { exit(2) }
}

let application = NSApplication.shared
application.setActivationPolicy(.regular)
let window = NSWindow(contentRect: NSRect(x: 40, y: 50, width: 280, height: 110),
                      styleMask: [.titled], backing: .buffered, defer: false)
window.title = "YHC acceptance · Foreground typing"
let editor = TypingView(frame: NSRect(x: 0, y: 0, width: 280, height: 110))
window.contentView = editor
editor.isEditable = true
editor.isAutomaticTextReplacementEnabled = false
let pid = ProcessInfo.processInfo.processIdentifier
var armed = false
var samples = 0
var outside = 0
var sent = 0

Timer.scheduledTimer(withTimeInterval: 0.025, repeats: true) { timer in
    let foreground = NSWorkspace.shared.frontmostApplication?.processIdentifier == pid
    let ownsInput = foreground && window.isKeyWindow && window.firstResponder === editor
    if !armed {
        if !ownsInput {
            window.makeKeyAndOrderFront(nil)
            window.makeFirstResponder(editor)
            application.activate(ignoringOtherApps: true)
            return
        }
        armed = true
        writeEvidence("armed")
    }

    samples += 1
    if !ownsInput { outside += 1 }
    if ownsInput && samples % 4 == 0 {
        for down in [true, false] {
            guard let event = CGEvent(keyboardEventSource: nil, virtualKey: 7, keyDown: down) else { exit(3) }
            var character = UniChar(120)
            event.keyboardSetUnicodeString(stringLength: 1, unicodeString: &character)
            event.setIntegerValueField(.eventSourceUserData, value: eventTag)
            event.flags = []
            event.postToPid(pid)
        }
        sent += 1
    }
    if editor.received == 10 { writeEvidence("typed") }
    if FileManager.default.fileExists(atPath: directory.appendingPathComponent("stop").path) {
        timer.invalidate()
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            let report: [String: Any] = ["samples": samples, "outside": outside, "keysSent": sent,
                "keysReceived": editor.received, "editorBytes": editor.string.utf8.count,
                "allExpected": editor.string == String(repeating: "x", count: sent)]
            guard let data = try? JSONSerialization.data(withJSONObject: report) else { exit(4) }
            writeEvidence("focus.json", data)
            application.terminate(nil)
        }
    }
}
application.run()

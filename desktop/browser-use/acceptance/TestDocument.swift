import AppKit
import ApplicationServices

// The test owns exactly one plain-text document. No keystrokes, edits, process
// termination or action on other documents. Close only its unmodified window.
let args = CommandLine.arguments
guard args.count == 3, ["check", "close"].contains(args[1]),
      args[2].range(of: #"^/private/tmp/yhc-xw-[a-zA-Z0-9]+/case-[a-zA-Z0-9]+/joint-[a-f0-9-]+\.txt$"#, options: .regularExpression) != nil,
      try String(contentsOfFile: args[2], encoding:.utf8) == "YHC isolated desktop test\n",
      AXIsProcessTrusted() else { exit(2) }
func attr(_ x: AXUIElement, _ name: String) -> CFTypeRef? {
    var value: CFTypeRef?
    return AXUIElementCopyAttributeValue(x, name as CFString, &value) == .success ? value : nil
}
func owned() -> [AXUIElement] {
    let apps = NSRunningApplication.runningApplications(withBundleIdentifier:"com.apple.TextEdit")
    guard apps.count == 1, let app = apps.first, app.bundleURL?.standardizedFileURL.path == "/System/Applications/TextEdit.app" else { return [] }
    let ax = AXUIElementCreateApplication(app.processIdentifier)
    return (attr(ax, kAXWindowsAttribute) as? [AXUIElement] ?? []).filter {
        guard let s = attr($0, kAXDocumentAttribute) as? String else { return false }
        let path = s.hasPrefix("file:") ? URL(string:s)?.standardizedFileURL.path : s
        guard let file = path else {return false}
        return URL(fileURLWithPath:file).resolvingSymlinksInPath().standardizedFileURL.path == URL(fileURLWithPath:args[2]).resolvingSymlinksInPath().standardizedFileURL.path
    }
}
for _ in 0..<130 {
    if owned().count == 1 { break }
    RunLoop.current.run(until:Date(timeIntervalSinceNow:0.1))
}
let windows=owned()
guard windows.count == 1, let window=windows.first,
      (attr(window, kAXEditedAttribute) as? Bool) != true else {exit(3)}
if args[1]=="check" {exit(0)}
guard let button=attr(window,kAXCloseButtonAttribute), CFGetTypeID(button) == AXUIElementGetTypeID() else {exit(4)}
guard AXUIElementPerformAction(unsafeBitCast(button,to: AXUIElement.self),kAXPressAction as CFString) == .success else {exit(5)}
for _ in 0..<130 {
    if owned().isEmpty {exit(0)}
    RunLoop.current.run(until:Date(timeIntervalSinceNow:0.1))
}
exit(6)

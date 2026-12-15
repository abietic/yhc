import AppKit
import ApplicationServices
import Darwin
import Foundation

private enum Failure: Error, CustomStringConvertible {
    case usage, access, app, window, process
    var description: String {
        switch self {
        case .usage: return "usage: packaged-native-window token|close --pid PID --document /absolute/file.txt"
        case .access: return "Accessibility permission is unavailable."
        case .app: return "The supplied PID is not TextEdit."
        case .window: return "The exact test document window is unavailable."
        case .process: return "The supplied PID does not have a stable launch time."
        }
    }
}

private func value(_ element: AXUIElement, _ attribute: CFString) -> CFTypeRef? {
    AXUIElementSetMessagingTimeout(element, 1)
    var result: CFTypeRef?
    return AXUIElementCopyAttributeValue(element, attribute, &result) == .success ? result : nil
}

private func string(_ element: AXUIElement, _ attribute: CFString) -> String? { value(element, attribute) as? String }
private func windows(_ element: AXUIElement) -> [AXUIElement] { value(element, kAXWindowsAttribute as CFString) as? [AXUIElement] ?? [] }

private func point(_ element: AXUIElement) -> CGPoint? {
    guard let raw = value(element, kAXPositionAttribute as CFString), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    var result = CGPoint.zero
    return AXValueGetValue(unsafeBitCast(raw, to: AXValue.self), .cgPoint, &result) ? result : nil
}

private func size(_ element: AXUIElement) -> CGSize? {
    guard let raw = value(element, kAXSizeAttribute as CFString), CFGetTypeID(raw) == AXValueGetTypeID() else { return nil }
    var result = CGSize.zero
    return AXValueGetValue(unsafeBitCast(raw, to: AXValue.self), .cgSize, &result) ? result : nil
}

private func documentURL(_ raw: String?) -> URL? {
    guard let raw else { return nil }
    if let url = URL(string: raw), url.isFileURL { return url.standardizedFileURL }
    return raw.hasPrefix("/") ? URL(fileURLWithPath: raw).standardizedFileURL : nil
}

private func launchMicros(_ pid: pid_t) -> Int64? {
    var info = proc_bsdinfo()
    guard Int(proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, Int32(MemoryLayout<proc_bsdinfo>.size))) == MemoryLayout<proc_bsdinfo>.size, info.pbi_start_tvsec > 0, info.pbi_start_tvusec >= 0 else { return nil }
    return Int64(info.pbi_start_tvsec) * 1_000_000 + Int64(info.pbi_start_tvusec)
}

private func rect(_ row: [String: Any]) -> CGRect? { (row[kCGWindowBounds as String] as? NSDictionary).flatMap(CGRect.init(dictionaryRepresentation:)) }
private func sameRect(_ a: CGRect, _ b: CGRect) -> Bool { abs(a.origin.x-b.origin.x) < 1 && abs(a.origin.y-b.origin.y) < 1 && abs(a.width-b.width) < 1 && abs(a.height-b.height) < 1 }

private func arguments() throws -> (String, pid_t, URL) {
    let a = CommandLine.arguments
    guard a.count == 6, ["token", "close", "ready", "closed"].contains(a[1]), a[2] == "--pid", let raw = Int32(a[3]), raw > 0, a[4] == "--document", a[5].hasPrefix("/") else { throw Failure.usage }
    return (a[1], pid_t(raw), URL(fileURLWithPath: a[5]).resolvingSymlinksInPath().standardizedFileURL)
}

private func exactWindow(pid: pid_t, document: URL) throws -> AXUIElement {
    guard AXIsProcessTrusted() else { throw Failure.access }
    guard let app = NSRunningApplication(processIdentifier: pid), app.bundleIdentifier == "com.apple.TextEdit" else { throw Failure.app }
    let matches = windows(AXUIElementCreateApplication(pid)).filter { documentURL(string($0, kAXDocumentAttribute as CFString))?.path == document.path }
    guard matches.count == 1, let window = matches.first else { throw Failure.window }
    return window
}

private func token(pid: pid_t, window: AXUIElement) throws -> String {
    guard let title = string(window, kAXTitleAttribute as CFString), let position = point(window), let dimensions = size(window), let launch = launchMicros(pid) else { throw Failure.process }
    let expected = CGRect(origin: position, size: dimensions)
    let rows = (CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []).filter {
        ($0[kCGWindowOwnerPID as String] as? NSNumber)?.int32Value == pid &&
        ($0[kCGWindowLayer as String] as? NSNumber)?.intValue == 0 &&
        ($0[kCGWindowName as String] as? String) == title && rect($0).map { sameRect($0, expected) } == true
    }
    guard rows.count == 1, let number = rows[0][kCGWindowNumber as String] as? NSNumber, number.uint32Value > 0 else { throw Failure.window }
    return "\(pid):\(number.uint32Value):\(launch)"
}

// Launch Services reports the actual instance that received this document.
private func openDocument(_ file: URL) throws -> Never {
    let target = URL(fileURLWithPath: "/System/Applications/TextEdit.app")
    let apps = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.TextEdit")
    guard apps.count <= 1 else { throw Failure.app }
    let owned = apps.isEmpty
    let config = NSWorkspace.OpenConfiguration()
    config.createsNewApplicationInstance = owned
    config.activates = true
    if owned { config.arguments = ["-ApplePersistenceIgnoreState", "YES"] }
    NSWorkspace.shared.open([file], withApplicationAt: target, configuration: config) { app, error in
        guard error == nil, let app, app.bundleURL?.standardizedFileURL.path == target.standardizedFileURL.path,
              let start = launchMicros(app.processIdentifier) else {
            FileHandle.standardError.write(Data("Launch Services did not open the synthetic document.\n".utf8))
            exit(2)
        }
        let data = try! JSONSerialization.data(withJSONObject: [
            "pid": Int(app.processIdentifier), "owned": owned, "start": String(start),
        ])
        print(String(decoding: data, as: UTF8.self))
        exit(0)
    }
    RunLoop.main.run()
    exit(2)
}

do {
    let args = CommandLine.arguments
    if args.count == 3 && args[1] == "open" {
        try openDocument(URL(fileURLWithPath: args[2]))
    }
    if args.count == 4 && args[1] == "terminate-owned" {
        guard let pid = Int32(args[2]), let start = Int64(args[3]) else { throw Failure.usage }
        if launchMicros(pid) == start {
            guard let app = NSRunningApplication(processIdentifier: pid), app.bundleIdentifier == "com.apple.TextEdit",
                  app.forceTerminate() else { throw Failure.app }
        }
        exit(0)
    }
    let (action, pid, document) = try arguments()
    if action == "closed" {
        guard AXIsProcessTrusted() else { throw Failure.access }
        let remaining = windows(AXUIElementCreateApplication(pid)).contains {
            documentURL(string($0, kAXDocumentAttribute as CFString))?.path == document.path
        }
        print(remaining ? "{\"closed\":false}" : "{\"closed\":true}")
        exit(0)
    }
    let window = try exactWindow(pid: pid, document: document)
    if action == "close" {
        guard let raw = value(window, kAXCloseButtonAttribute as CFString),
              CFGetTypeID(raw) == AXUIElementGetTypeID(),
              AXUIElementPerformAction(unsafeBitCast(raw, to: AXUIElement.self), kAXPressAction as CFString) == .success else { throw Failure.window }
        print("{\"closed\":true}")
    } else {
        let data = try JSONSerialization.data(withJSONObject: ["pid": Int(pid), "token": try token(pid: pid, window: window)], options: [.sortedKeys])
        print(String(decoding: data, as: UTF8.self))
    }
} catch {
    FileHandle.standardError.write(Data((String(describing: error) + "\n").utf8))
    exit(2)
}

import AppKit
import ApplicationServices
import Foundation

private let fixtureBundleID = "com.abietic.yhc.native-use-fixture"
private let pauseIdentifier = "yhc-native-use-pause"

enum DriverError: Error, CustomStringConvertible {
    case usage
    case accessibility
    case fixture
    case focus
    case pauseControl

    var description: String {
        switch self {
        case .usage: return "usage: native-use-fixture-driver --fixture-app /absolute/path/YHCNativeUseFixture.app pause|resume"
        case .accessibility: return "Accessibility is not authorized for this temporary physical-test driver."
        case .fixture: return "The exact fixture app is not running."
        case .focus: return "The exact fixture app is not frontmost."
        case .pauseControl: return "The exact fixture pause control is unavailable."
        }
    }
}

func descendants(_ root: AXUIElement) -> [AXUIElement] {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(root, kAXChildrenAttribute as CFString, &value) == .success,
          let children = value as? [AXUIElement] else { return [] }
    return children + children.flatMap(descendants)
}

func identifier(_ element: AXUIElement) -> String? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, kAXIdentifierAttribute as CFString, &value) == .success else { return nil }
    return value as? String
}

func boolValue(_ element: AXUIElement) -> Bool? {
    var value: CFTypeRef?
    guard AXUIElementCopyAttributeValue(element, kAXValueAttribute as CFString, &value) == .success else { return nil }
    return (value as? NSNumber)?.boolValue
}

func run() throws {
    let arguments = CommandLine.arguments
    guard arguments.count == 4, arguments[1] == "--fixture-app",
          arguments[2].hasPrefix("/"), ["pause", "resume"].contains(arguments[3]) else {
        throw DriverError.usage
    }
    guard AXIsProcessTrusted() else { throw DriverError.accessibility }
    let fixtureURL = URL(fileURLWithPath: arguments[2]).resolvingSymlinksInPath().standardizedFileURL
    let desired = arguments[3] == "pause"
    let apps = NSRunningApplication.runningApplications(withBundleIdentifier: fixtureBundleID)
    guard apps.count == 1, let app = apps.first,
          app.bundleURL?.resolvingSymlinksInPath().standardizedFileURL.path == fixtureURL.path,
          app.executableURL?.resolvingSymlinksInPath().standardizedFileURL.path ==
              fixtureURL.appendingPathComponent("Contents/MacOS/YHCNativeUseFixture").path else {
        throw DriverError.fixture
    }
    guard NSWorkspace.shared.frontmostApplication?.processIdentifier == app.processIdentifier else {
        throw DriverError.focus
    }
    let root = AXUIElementCreateApplication(app.processIdentifier)
    guard let pause = descendants(root).first(where: { identifier($0) == pauseIdentifier }),
          let before = boolValue(pause) else {
        throw DriverError.pauseControl
    }
    if before != desired, AXUIElementPerformAction(pause, kAXPressAction as CFString) != .success {
        throw DriverError.pauseControl
    }
    guard boolValue(pause) == desired else { throw DriverError.pauseControl }
    print("fixture_bound=true paused=\(desired)")
}

do {
    try run()
} catch {
    FileHandle.standardError.write(Data((String(describing: error) + "\n").utf8))
    exit(2)
}

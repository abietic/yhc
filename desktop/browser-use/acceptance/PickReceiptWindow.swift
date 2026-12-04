import AppKit
import ApplicationServices

guard CommandLine.arguments.count == 3, let pid = Int32(CommandLine.arguments[1]) else { exit(64) }
let wantedTitle = CommandLine.arguments[2]
let root = AXUIElementCreateApplication(pid)
let deadline = Date().addingTimeInterval(25)

func attribute(_ element: AXUIElement, _ name: String) -> CFTypeRef? {
    var value: CFTypeRef?
    return AXUIElementCopyAttributeValue(element, name as CFString, &value) == .success ? value : nil
}

func descendants(_ element: AXUIElement, role: String, depth: Int = 0) -> [AXUIElement] {
    guard depth <= 12 else { return [] }
    var values = (attribute(element, "AXRole") as? String) == role ? [element] : []
    for child in attribute(element, "AXChildren") as? [AXUIElement] ?? [] {
        values += descendants(child, role: role, depth: depth + 1)
    }
    return values
}

func waitFor<T>(_ action: () -> T?) -> T {
    while Date() < deadline {
        if let result = action() { return result }
        Thread.sleep(forTimeInterval: 0.12)
    }
    exit(2)
}

func press(_ element: AXUIElement) {
    guard AXUIElementPerformAction(element, "AXPress" as CFString) == .success else { exit(3) }
}

let popup = waitFor { descendants(root, role: "AXPopUpButton").first }
press(popup)
let item = waitFor {
    let menu = descendants(popup, role: "AXMenuItem")
    let items = menu.isEmpty ? descendants(root, role: "AXMenuItem") : menu
    let matches = items.filter {
        let label = attribute($0, "AXTitle") as? String
        return label == wantedTitle || label?.components(separatedBy: " — ").last == wantedTitle
    }
    return matches.count == 1 ? matches[0] : nil
}
press(item)
Thread.sleep(forTimeInterval: 0.35)
let selectedTitle = attribute(popup, "AXValue") as? String ?? ""
guard selectedTitle == wantedTitle || selectedTitle.components(separatedBy: " — ").last == wantedTitle else { exit(5) }
let allow = waitFor {
    let matches = descendants(root, role: "AXButton").filter {
        (attribute($0, "AXTitle") as? String) == "Allow"
    }
    return matches.count == 1 ? matches[0] : nil
}
press(allow)

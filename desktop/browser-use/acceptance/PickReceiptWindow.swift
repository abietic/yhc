import AppKit
import ApplicationServices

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

@main
struct PickReceiptWindow {
    static func main() {
        guard CommandLine.arguments.count == 3, let pid = Int32(CommandLine.arguments[1]) else { exit(64) }
        let title = CommandLine.arguments[2]
        let root = AXUIElementCreateApplication(pid)
        let start = DispatchTime.now().uptimeNanoseconds
        func elapsed() -> Int { Int((DispatchTime.now().uptimeNanoseconds - start) / 1_000_000) }
        func matchesTitle(_ label: String?) -> Bool {
            label == title || label?.components(separatedBy: " — ").last == title
        }
        let status = selectReceipt(
            popup: { descendants(root, role: "AXPopUpButton") },
            menu: { popup in
                let items = descendants(popup, role: "AXMenuItem")
                return items.isEmpty ? descendants(root, role: "AXMenuItem") : items
            },
            matches: { matchesTitle(attribute($0, "AXTitle") as? String) },
            selected: { matchesTitle(attribute($0, "AXValue") as? String) },
            allow: {
                descendants(root, role: "AXButton").filter {
                    (attribute($0, "AXTitle") as? String) == "Allow"
                }
            },
            press: { AXUIElementPerformAction($0, "AXPress" as CFString) == .success },
            elapsed: elapsed,
            sleep: { Thread.sleep(forTimeInterval: Double($0) / 1000) },
            record: { stage, result in
                FileHandle.standardOutput.write(Data("\(stage) \(result) \(elapsed())\n".utf8))
            })
        exit(status)
    }
}

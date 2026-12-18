// Shared by the macOS acceptance driver and a deterministic clock/AX test.
// Never pass labels or AX values to record. All waits share the original 25s.
func selectReceipt<Element>(
    popup: () -> [Element], menu: (Element) -> [Element], matches: (Element) -> Bool,
    selected: (Element) -> Bool, allow: () -> [Element], press: (Element) -> Bool,
    elapsed: () -> Int, sleep: (Int) -> Void, record: (String, String) -> Void
) -> Int32 {
    func waitFor(_ stage: String, _ candidates: () -> [Element]) -> Element? {
        var reason = "missing"
        while elapsed() < 25_000 {
            let all = candidates()
            let found = stage == "target" ? all.filter(matches) : all
            if found.count > 1 {
                reason = "multiple"
                break
            }
            if let item = found.first { return item }
            if stage == "target" { reason = all.isEmpty ? "empty" : "missing" }
            sleep(120)
        }
        record(stage, reason)
        return nil
    }
    func click(_ stage: String, _ item: Element) -> Bool {
        let ok = press(item)
        record(stage, ok ? "one" : "pressFailed")
        return ok
    }
    guard let button = waitFor("popup", popup) else { return 2 }
    guard click("popup", button) else { return 3 }
    guard let item = waitFor("target", { menu(button) }) else { return 2 }
    guard click("target", item) else { return 3 }
    sleep(350)
    guard selected(button) else {
        record("selection", "mismatch")
        return 5
    }
    record("selection", "one")
    guard let confirm = waitFor("allow", allow) else { return 2 }
    return click("allow", confirm) ? 0 : 3
}

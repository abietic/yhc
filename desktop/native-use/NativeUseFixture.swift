import AppKit

enum NativeUseFixture {
    static let preferenceKey = "enabled"
    static let fixtureWindowTitle = "YHC Native Use Fixture"
    static let toggleIdentifier = NSUserInterfaceItemIdentifier("yhc-native-use-preference")
    static let pauseIdentifier = NSUserInterfaceItemIdentifier("yhc-native-use-pause")
    static let generationIdentifier = NSUserInterfaceItemIdentifier("yhc-native-use-generation")

    static func main() {
        let defaults = UserDefaults.standard
        switch CommandLine.arguments.dropFirst().first {
        case "--reset":
            defaults.set(false, forKey: NativeUseFixture.preferenceKey)
            print("disabled")
        case "--status":
            print(defaults.bool(forKey: NativeUseFixture.preferenceKey) ? "enabled" : "disabled")
        default:
            let app = NSApplication.shared
            app.setActivationPolicy(.regular)
            let controller = FixtureWindowController(defaults: defaults)
            controller.showWindow(nil)
            app.activate(ignoringOtherApps: true)
            app.run()
        }
    }
}

private final class FixtureWindowController: NSWindowController {
    private let defaults: UserDefaults
    private let toggle = NSButton(checkboxWithTitle: "Enable reversible fixture preference", target: nil, action: nil)
    private let pause = NSButton(checkboxWithTitle: "Pause pilot for human takeover", target: nil, action: nil)
    private let generation = NSTextField(labelWithString: "")
    private var manualGeneration = 0

    init(defaults: UserDefaults) {
        self.defaults = defaults
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 480, height: 180),
            styleMask: [.titled, .closable],
            backing: .buffered,
            defer: false
        )
        window.title = NativeUseFixture.fixtureWindowTitle
        window.isReleasedWhenClosed = false
        super.init(window: window)

        let label = NSTextField(labelWithString: "This is the only application and preference the pilot may control.")
        label.translatesAutoresizingMaskIntoConstraints = false
        toggle.identifier = NativeUseFixture.toggleIdentifier
        toggle.translatesAutoresizingMaskIntoConstraints = false
        toggle.target = self
        toggle.action = #selector(togglePreference)
        toggle.state = defaults.bool(forKey: NativeUseFixture.preferenceKey) ? .on : .off
        pause.identifier = NativeUseFixture.pauseIdentifier
        pause.translatesAutoresizingMaskIntoConstraints = false
        pause.target = self
        pause.action = #selector(togglePause)
        generation.identifier = NativeUseFixture.generationIdentifier
        generation.translatesAutoresizingMaskIntoConstraints = false
        refreshManualState()
        NotificationCenter.default.addObserver(self, selector: #selector(invalidateObservation),
            name: NSApplication.didResignActiveNotification, object: nil)

        let content = window.contentView!
        content.addSubview(label)
        content.addSubview(toggle)
        content.addSubview(pause)
        content.addSubview(generation)
        NSLayoutConstraint.activate([
            label.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 24),
            label.trailingAnchor.constraint(equalTo: content.trailingAnchor, constant: -24),
            label.topAnchor.constraint(equalTo: content.topAnchor, constant: 38),
            toggle.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 24),
            toggle.topAnchor.constraint(equalTo: label.bottomAnchor, constant: 22),
            pause.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 24),
            pause.topAnchor.constraint(equalTo: toggle.bottomAnchor, constant: 14),
            generation.leadingAnchor.constraint(equalTo: content.leadingAnchor, constant: 24),
            generation.topAnchor.constraint(equalTo: pause.bottomAnchor, constant: 14)
        ])
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("Fixture is created programmatically") }

    @objc private func togglePreference() {
        guard pause.state != .on else {
            toggle.state = defaults.bool(forKey: NativeUseFixture.preferenceKey) ? .on : .off
            return
        }
        defaults.set(toggle.state == .on, forKey: NativeUseFixture.preferenceKey)
        invalidateObservation()
    }

    @objc private func togglePause() {
        invalidateObservation()
    }

    @objc private func invalidateObservation() {
        manualGeneration += 1
        refreshManualState()
    }

    private func refreshManualState() {
        toggle.isEnabled = pause.state != .on
        generation.stringValue = "Manual generation: \(manualGeneration)"
    }
}

NativeUseFixture.main()

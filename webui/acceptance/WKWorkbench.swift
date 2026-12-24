// Compile with swiftc -parse-as-library WKWorkbench.swift -o /tmp/wk-workbench.
// The local paired URL is passed through stdin and stays inside this process.
import AppKit
import Foundation
import WebKit

@main
final class Runner: NSObject, NSApplicationDelegate, WKNavigationDelegate {
    private var window: NSWindow!
    private var view: WKWebView!
    private var config = [String: String]()
    private var theme = ""
    private var finished = false

    static func main() {
        let app = NSApplication.shared
        let runner = Runner()
        app.delegate = runner
        withExtendedLifetime(runner) { app.run() }
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        do {
            config = try JSONDecoder().decode([String: String].self, from: FileHandle.standardInput.readDataToEndOfFile())
            guard let start = URL(string: config["url"] ?? ""), start.scheme == "http",
                  start.host == "127.0.0.1", let initScript = config["init"], config["expression"] != nil else { exit(2) }
            theme = CommandLine.arguments.last ?? "light"
            NSApp.appearance = NSAppearance(named: theme == "dark" ? .darkAqua : .aqua)
            let conf = WKWebViewConfiguration()
            conf.websiteDataStore = .nonPersistent()
            conf.userContentController.addUserScript(WKUserScript(source: initScript, injectionTime: .atDocumentStart, forMainFrameOnly: true))
            window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 960, height: 680), styleMask: [.titled], backing: .buffered, defer: false)
            view = WKWebView(frame: window.contentView!.bounds, configuration: conf)
            view.navigationDelegate = self
            window.contentView = view
            window.orderFrontRegardless()
            view.load(URLRequest(url: start))
            DispatchQueue.main.asyncAfter(deadline: .now() + 40) { self.finish(["passed": false, "error": "WKWebView timeout"]) }
        } catch { exit(2) }
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        let script = """
        const deadline = Date.now() + 10000;
        while(document.documentElement.dataset.yhcBootstrap !== 'ready' && Date.now() < deadline)
            await new Promise(r => setTimeout(r, 50));
        const bootstrap = document.documentElement.dataset.yhcBootstrap;
        const result = await \(config["expression"]!);
        result.bootstrap = bootstrap || 'missing';
        result.pairedWebStatus = (await fetch('/v1/sessions')).status;
        // WKWebView rich rendering and its loopback cookie support have separate receipts.
        result.csp = window.richViolations;
        return result;
        """
        webView.callAsyncJavaScript(script, arguments: [:], in: nil, in: .page) { result in
            switch result {
            case .success(let value): self.finish(value as? [String: Any] ?? ["passed": false])
            case .failure(let error): self.finish(["passed": false, "error": error.localizedDescription])
            }
        }
    }

    private func finish(_ report: [String: Any]) {
        if finished { return }
        finished = true
        var result = report
        result["theme"] = theme
        if let json = try? JSONSerialization.data(withJSONObject: result) {
            FileHandle.standardOutput.write(json)
        }
        NSApp.terminate(nil)
    }
}

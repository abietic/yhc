# Shared workbench rich text

Electron loads the static workbench from its resources and the paired Web client loads the same files from the app-server. The Go module embeds the checked-in production build in `internal/webui/assets/rich/`. Rebuild from the lockfile after editing the TypeScript, CSS, fonts or Vite configuration.

```sh
cd webui
npm ci
npm run build
```

The ordinary message renderer keeps Markdown as DOM nodes. It loads React and the appropriate rich renderer when a message contains fenced code or math. Shiki uses JavaScript regexes and CSS classes. KaTeX uses local WOFF2 fonts. Flowcharts and sequence diagrams use beautiful-mermaid for layout and copy approved SVG geometry into the page. Unsupported diagrams remain readable and copyable as source.

The production transport owns clipboard access. Images embedded as PNG, JPEG, GIF or WebP data can be previewed locally. External image references display their alt text.

For macOS acceptance, build the desktop backend and install desktop's locked dependencies, then run the following from the repository root. Pass actual executable paths for Electron and Chrome. The native probe uses an ephemeral WKWebView store. Each Web launch pairs with a fresh backend and exits after its receipt.

```sh
swiftc -parse-as-library webui/acceptance/WKWorkbench.swift -o /tmp/yhc-wk-workbench
node webui/acceptance/workbench.cjs build/desktop/darwin-arm64/yhc "$ELECTRON" "$CHROME" /tmp/yhc-wk-workbench
```

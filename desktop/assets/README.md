# Desktop icon provenance

`icon.svg` is a project-owned YHC vector drawn in this directory. `icon.png` is a
1024px PNG rendered locally from that SVG with macOS `sips`; no upstream product or
third-party product logo is reused. Keep the workbench mark byte-identical.

From the repository root, run

```sh
sips -s format png desktop/assets/icon.svg --out desktop/assets/icon.png
cp desktop/assets/icon.svg internal/webui/assets/yhc.svg
```

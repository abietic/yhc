import { copyFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

// Create a local package with the absolute interpreter path required by stdio MCP.
const destination = process.argv[2];
if (!destination) throw new Error("Usage: node prepare.mjs <new-package-directory>");
mkdirSync(destination);
copyFileSync(new URL("server.mjs", import.meta.url), join(destination, "server.mjs"));
const manifest = {
  name: "catalog",
  version: "1.0.0",
  description: "A read-only MCP catalog example.",
  mcpServers: [{ name: "ref", command: process.execPath, args: ["server.mjs"] }],
};
writeFileSync(join(destination, "plugin.json"), JSON.stringify(manifest, null, 2) + "\n");

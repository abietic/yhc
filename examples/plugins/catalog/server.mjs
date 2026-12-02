import { createInterface } from "node:readline";

function reply(id, result) {
  process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", id, result })}\n`);
}

const input = createInterface({ input: process.stdin, crlfDelay: Infinity });
input.on("line", (line) => {
  let request;
  try {
    request = JSON.parse(line);
  } catch {
    return;
  }
  if (request.id === undefined || request.id === null) return;

  switch (request.method) {
    case "initialize":
      reply(request.id, {
        protocolVersion: request.params?.protocolVersion ?? "2025-06-18",
        capabilities: { tools: {} },
        serverInfo: { name: "catalog", version: "1.0.0" },
      });
      return;
    case "tools/list":
      reply(request.id, {
        tools: [{
          name: "lookup",
          description: "Look up a static catalog reference by key.",
          inputSchema: {
            type: "object",
            properties: { key: { type: "string", description: "Catalog key" } },
            required: ["key"],
          },
          annotations: { readOnlyHint: true, destructiveHint: false, openWorldHint: false },
        }],
      });
      return;
    case "tools/call": {
      const key = request.params?.arguments?.key;
      if (request.params?.name !== "lookup" || typeof key !== "string") {
        reply(request.id, {
          content: [{ type: "text", text: "Expected lookup with a string key" }],
          isError: true,
        });
        return;
      }
      reply(request.id, {
        content: [{ type: "text", text: `catalog:${key}` }],
        isError: false,
      });
      return;
    }
    case "ping":
      reply(request.id, {});
      return;
    default:
      process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", id: request.id, error: { code: -32601, message: "method not found" } })}\n`);
  }
});

input.on("close", () => process.exit(0));

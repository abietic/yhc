# Extensions: MCP, Skills, and Plugins

**Status:** current
**Last verified:** 2026-09-05

> **Ownership:** supported extension setup and the boundary between active and loader-only capabilities

These are three different extension paths. MCP adds external tools/resources,
skills add reusable prompts, and packages add commands, skills, hooks and MCP
servers. Linked Go modules can contribute trusted in-process tools.

## Connect MCP servers to conversations

Prefer a project-root `.mcp.json`:

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "."],
      "env": {
        "EXAMPLE_TOKEN": "${EXAMPLE_TOKEN}"
      },
      "timeout": 60
    }
  }
}
```

The loader merges, from low to high precedence:

1. `~/.claude/mcp_servers.json`
2. `<project>/.claude/mcp_servers.json` (legacy project path)
3. the first `.mcp.json` found while walking from the current directory upward

All three use the top-level key `mcpServers`, not `mcp_servers`. `$VAR` and
`${VAR}` references are expanded in commands, arguments, environment values,
CWD, and headers.

On engine startup, enabled servers are connected independently. One failed
server does not prevent other servers or the agent from starting. Successfully
discovered tools are registered as `mcp__SERVER__TOOL` and pass through normal
permission checks. A server `tools/list_changed` notification replaces that
server's complete registered tool set atomically. Disconnect or invalid refresh
removes only that server's tools; reconnect publishes a new exact connection
generation. The next model round sees the settled set.

Operate MCP interactively:

```text
/mcp
/mcp filesystem
```

This surface is read-only manager inspection and reports its current generation,
source, health, bounded connection diagnostics, and tools. `/mcp add`,
`/mcp restart`, and `/mcp remove` are unavailable: editing persisted config,
changing the manager, and rollback are not one user-facing configuration
transaction. Runtime lifecycle changes for an already configured server do
keep manager and registry state synchronized, but configuration mutation does
not. Edit the owning MCP configuration and restart the runtime to add, remove,
or repair a server that remains failed.

Inspect configured MCP without starting a conversation or connecting a server:

```bash
yhc mcp list
yhc mcp get filesystem --output-format json
```

This reports configuration-sourced `configured`/`disabled` state with
`unprobed` health. It intentionally omits commands, URLs, arguments,
environment values, and headers. It is not the live runtime inventory shown by
slash `/mcp`.

## Expose YHC tools as an MCP server

```bash
MCP_PERMISSION_MODE=strict go run ./cmd/yhc serve mcp
```

This is a separate stdio tools server over the built-in registry. It does not
load a model, construct `QueryEngine`, connect configured outbound MCP servers,
persist a transcript, or run slash commands. The default policy is `open`; only
exact lowercase `strict` blocks non-read-only tools.

## Add a skill

Create `<project>/.agents/skills/review-package/SKILL.md` using the example below.
User skills can live under `~/.agents/skills/`; `.claude/skills` and flat `.md`
files remain supported. Project skills take precedence over user skills, and
`.agents/skills` takes precedence over `.claude/skills` within the same scope.
Support files inside a skill bundle are available to the skill without becoming
commands of their own.

```markdown
---
name: review-package
description: Review one Go package
argument-hint: <package>
args:
  - name: package
    description: Package path
    required: true
---
Review {{package}} for correctness, concurrency, and missing tests.
```

After restarting YHC, type `/review-package` and press Tab to complete the
command. The gray `<package>` hint shows what to enter; use
`/review-package engine/commands` to run it. The qualified form
`/skill:review-package engine/commands` remains available when the short name
conflicts with a built-in or plugin command. Ctrl+K also finds skills and stages
the selected command for editing.

`/skills` lists/searches the loaded registry with source, health, and malformed
source diagnostics. Declared `args` bind positionally and substitute `{{name}}`;
quote a value containing spaces. For a free-form request, put `$ARGUMENTS` in the
skill body or let YHC append the arguments. `user-invocable: false` hides direct
commands; `disable-model-invocation: true` reserves a skill for explicit user
invocation. See the [skill contract](../architecture/capabilities/skills.md).

Restart or resume into a reloaded engine after adding or editing files; there
is no general skill-reload slash command.

A storage package can supply an out-of-process session backend. See the [SQLite installation example and protocol](../architecture/runtime/installed-session-storage.md).

## Install a package that contributes an MCP tool

The catalog example exposes one external lookup tool. From the repository
root, prepare a new local package directory using your Node.js executable.
Keep that directory available while the package is installed.

```sh
node examples/plugins/catalog/prepare.mjs ./catalog-local
yhc plugins install ./catalog-local
yhc plugins validate --output-format json
yhc exec "look up the catalog item build-cache"
```

The package's `plugin.json` uses `mcpServers`, and its server name is qualified
as `catalog-ref`. Its published tool is therefore
`mcp__catalog-ref__lookup`. `/mcp catalog-ref` reports the live connection after
a conversation starts. `yhc plugins disable catalog` or `uninstall catalog`
changes the next host. The currently running conversation keeps its own
connection until it closes.

To reproduce the full install, lookup and uninstall sequence with a local
scripted provider, run `go test ./scripts/e2e -run '^TestInstalledCatalog' -count=1`.

```json
{
  "name": "catalog",
  "mcpServers": [{
    "name": "ref",
    "command": "/absolute/path/to/node",
    "args": ["server.mjs"]
  }]
}
```

The manifest cannot declare an arbitrary in-process tool handler. Use a linked
Go module for that case. Its `RuntimeModule.Tools` callback returns one batch of
`tools.ToolImpl`; the module name owns that batch. Two owners with the same
canonical name or alias are rejected before either batch changes the registry.
Package tools also cannot replace built-ins or publish `mcp__` names directly.

## Add a plugin prompt command

Place a directory containing `plugin.json` under `~/.claude/plugins/` or
`<project>/.claude/plugins/`:

```json
{
  "name": "quality",
  "version": "1.0.0",
  "commands": [
    {
      "name": "review",
      "description": "Review current changes",
      "filePath": "commands/review.md"
    }
  ]
}
```

The `skill:` prefix is reserved for skills; choose another plugin name.
The command becomes `/quality:review [arguments]`; its Markdown body is injected
as a model prompt. Run `/reload-plugins` after changing a manifest or prompt.
Reload validates the versioned bundled workflow pack together with every
configured source and command, reports the accepted
revision/digest/source/trust health, and commits the complete generation
atomically. Any malformed bundle, invalid configured source, or
core/name/alias collision retains the previous live generation. Configured
plugin names remain qualified and cannot replace unqualified core or bundled
commands.

Use the provider-free administration projection when you only need source and
generation evidence:

```bash
yhc plugins list
yhc plugins validate --output-format json
yhc plugins reload
```

Validation builds and collision-checks the whole bundled/configured candidate
without replacing it. Reload uses the same atomic registry replacement, but
only inside the short-lived inspection process; it does not signal another
running agent. Install, uninstall, enable and disable update the local host
profile for subsequent launches.

Installed packages wire declared commands, skills, hooks and `mcpServers` into
new hosts. The normal package configuration and the standalone MCP server are
separate surfaces. The standalone server keeps its explicit Task/Todo allowlist
and does not publish installed package tools.

The configured plugin-root path may itself be a symlink. Once opened, that
target is the authority for the whole candidate: child plugin directories must
be real enumerated directories, manifests and prompt files must resolve beneath
their child root, and command bytes are materialized before publication.
Relative contained links work. Absolute, broken, outside-root, drive-qualified,
UNC, parent-escaping, NUL-containing, and invalid paths fail validation or
reload; backslash relatives are normalized like slash relatives. A rejected
candidate leaves the previous complete revision and prompt bytes live.

This is containment, not content trust. Installing a plugin still authorizes
its in-root prompt text to reach the model. If an existing plugin used a link
to content outside its directory, copy that content into the plugin root or
replace the link with a contained relative link, then run
`yhc plugins validate` before reloading.

## Maintainer reference

| Concern | Source |
|---|---|
| MCP config/client | [`config.go`](../../engine/mcp/config.go), [`mcp_tool.go`](../../tools/mcp_tool.go) |
| Skills | [`skills.go`](../../engine/skills/skills.go), [`skill.go`](../../tools/skill.go) |
| Plugin command bootstrap | [`loader.go`](../../engine/plugins/loader.go), [`session_prompt_commands.go`](../../engine/session_prompt_commands.go) |
| Standalone MCP | [`server.go`](../../server/mcp/server.go) |
| Architecture | [Capabilities](../architecture/capabilities/README.md) |

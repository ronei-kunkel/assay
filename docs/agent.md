# Agent surface: skill and MCP

Two layers, different jobs.

| Layer | Job | Failure mode it prevents |
|---|---|---|
| skill | discovery: the agent knows assay exists | agent never calls `next` |
| MCP server | capability: native tools, no shell | agent cannot run the CLI |
| CLI + gate | enforcement | agent skips the workflow |

Enforcement is still the CLI and the CI gate. The skill and the MCP server only
make reaching them likely.

## Skill

```sh
assay init --agent opencode     # or claude, cursor, agents
```

| Harness | Path |
|---|---|
| opencode | `.opencode/skills/assay/SKILL.md` |
| claude | `.claude/skills/assay/SKILL.md` |
| agents | `.agents/skills/assay/SKILL.md` |
| cursor | `.cursor/rules/assay.mdc` |

To install elsewhere: `assay skill --out <path> --harness <id>`.

The frontmatter `description` is the trigger; without it the harness does not
advertise the skill. The body is short on purpose and delegates the full rules to
`assay instructions`.

The installer never overwrites a file it did not create (`assay-managed skill`
marker) unless `--force` is passed. The committed copy is tested against the
binary, so the two cannot drift.

## MCP server

```sh
assay mcp        # JSON-RPC 2.0 over stdio, started from the repository root
```

### Tools

| Tool | Arguments | Runs |
|---|---|---|
| `next` | `contract?` | `assay next --json` |
| `validate` | — | `assay contract validate --all --json` |
| `select` | `base?` | `assay select --base <base> --json` |
| `test` | `base?` | `assay test --base <base> --json` |
| `contracts` | `state?` | `assay contracts --json` |
| `gate` | — | `assay gate --all --json` |

There is deliberately **no** tool for `approve`, `decide`, `raise`, `state`,
`waive` or `verify`. Approval and state transitions are human actions; `verify`
is expensive and writes evidence. An agent that cannot call them cannot skip
them.

Each tool builds an argv array — never a shell string — and rejects values that
start with `-`, so a path cannot masquerade as a flag. Results are the CLI's own
JSON, so there is one contract to test.

### Protocol

- Classic handshake (`initialize`), revisions `2024-11-05` through `2025-11-25`.
- `server/discover` (the 2026-07-28 probe) is answered with `-32601`, so the
  client falls back immediately instead of waiting for a timeout.
- On OpenCode, set `"protocol": "legacy"` to skip the probe entirely.
- `initialize` returns an `instructions` string; OpenCode injects it into the
  system prompt.

### OpenCode

```jsonc
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "assay": {
        "type": "local",
        "command": ["/abs/path/to/assay", "mcp"],
        "protocol": "legacy"
      }
    }
  }
}
```

### Claude Code and Cursor

```json
{
  "mcpServers": {
    "assay": { "command": "/abs/path/to/assay", "args": ["mcp"] }
  }
}
```

Claude Code reads `.mcp.json`; Cursor reads `.cursor/mcp.json`.

## What this does not do

- No HTTP transport and no OAuth; local stdio only.
- No MCP resources or prompts, only tools.
- No tool for the human actions, by design.
- The 2026-07-28 revision is not implemented; use the legacy handshake.

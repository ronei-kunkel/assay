# The workflow as an API

Status: **draft**. This document is normative for M6.

## 1. Why it is an API

A prompt cannot enforce a process. A tool can. `assay next` exposes the state
machine as data so that any harness — a chat agent, a CLI agent, a CI bot, a
human with `jq` — can ask the same question and get the same answer:

> What is legal right now, and what exactly do I run?

## 2. Output

```json
{
  "contract": "chg-0001-discount",
  "state": "in_review",
  "summary": "in review: a human must judge the declaration",
  "required": [
    { "action": "decide", "command": "assay contract decide … --id D1 --choose \"<option>\" --by <human>",
      "reason": "Does a retry after a PSP timeout count as a duplicate?" },
    { "action": "approve", "command": "assay contract approve … --actor <human> --all-must",
      "reason": "every decision is answered; the meaning is ready to sign" }
  ],
  "allowed":  [ { "action": "raise", "command": "…" } ],
  "blocked":  [ { "action": "implement", "reason": "no human approval exists yet" } ]
}
```

- `required` — what must happen before the change can advance.
- `allowed` — legal but optional.
- `blocked` — illegal right now, with the reason. Never silent.

Exit code is `0` whenever the state was read successfully. The caller decides
what to do with `blocked`; a query failing with an error would make agents retry
instead of reasoning.

## 3. The state machine

| State | Required | Allowed | Blocked |
|---|---|---|---|
| none | `contract:new` | — | everything else |
| `draft` | `ai-attest` | `raise`, `diff` | `approve`, `implement` |
| `in_review` | one `decide` per open decision, then `approve` | `raise`, `diff` | `implement`, `verify` |
| `approved` | `state:implementing` once evidence exists | `verify`, `state:implementing`, `diff` | `state:verified` |
| `implementing` | `verify` when no passing evidence exists | `verify`, `waive`, `state:approved`, `gate` | — |
| `verified` | — | `gate`, `state:reconciled` | — |
| `reconciled` | — | `state:merged` | — |
| `merged`, `abandoned` | — | — | — |

An invalid contract short-circuits everything: only `validate` and `diff` are
offered until the findings are fixed.

## 4. Enforcement layers

| Layer | What it guarantees |
|---|---|
| `assay next` | the harness is told the truth about what is legal |
| the CLI itself | every command refuses an illegal transition, with or without `next` |
| `assay gate` in CI | the committed tree is judged again, outside the harness |

The first two are guidance; the third is the guarantee. A harness that ignores
`next` still cannot merge a contract that fails the gate, because the gate reads
the artifacts, not the harness's claims.

## 5. Runtime edges

`assay graph refresh` runs each test package with `-coverpkg=./...` and records
which packages each test package actually executed:

```json
{
  "tree": "git:…",
  "dirty": false,
  "changes_digest": "sha256:…",
  "generated_at": "…",
  "edges": { "example.com/m/core": ["example.com/m/app"] }
}
```

`assay select` merges these edges when the recorded fingerprint matches the
current tree, and marks the resulting selections `via: dynamic`. When the
fingerprint differs, the graph is ignored with a warning on stderr.

Why this exists: imports are static. Reflection, `init()` side effects and
plugin wiring create dependencies the compiler never records. Runtime edges
close that gap for observed behaviour — and only for observed behaviour, which
is why the fingerprint binding matters.

## 6. Limitations

- Runtime edges describe the last full run. Code paths never executed produce no
  edge, by definition.
- `graph refresh` requires a green suite; a runtime graph over a failing suite is
  not trustworthy and is refused.
- The state machine is per contract. It does not know about branch protection,
  review threads or merge queues; those stay in the platform and call `gate`.

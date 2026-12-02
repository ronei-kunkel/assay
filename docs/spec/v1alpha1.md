# Change Contract — specification `assay.dev/v1alpha1`

Status: **draft**. This document is normative for M1.

## 1. Purpose

A change contract is the declarative artifact that represents a changeset. It is
the unit of review. It exists so that a reviewer can judge *what* a change
promises and *how strongly* that promise is demonstrated, without reconstructing
the implementation.

A contract MUST NOT describe implementation detail. If a sentence in a contract
would change when the implementation is refactored without changing behaviour,
that sentence belongs in code, not in the contract.

## 2. Field classification

This is the central rule of the format.

| Class | Fields |
|---|---|
| **semantic** | `id`, `title`, `risk.tier`, `risk.dimensions`, `intent.*`, `invariants[*]`, `decisions[*]` |
| **mechanical** | `surfaces.*`, `obligations[*]`, `verification.*`, `approval.*`, `meta.*`, `state` |

Semantic fields require a human approval bound to their hash. Mechanical fields
are produced or reverified by the machine and never require human signature.

A change to any semantic field MUST invalidate the human approval. A change to a
mechanical field MUST NOT.

## 3. Document

```yaml
apiVersion: assay.dev/v1alpha1
kind: ChangeContract
```

Unknown fields are a hard error. A single file MUST contain exactly one YAML
document.

### 3.1 Identity

```yaml
id: chg-0001-add-retry        # kebab-case, unique in the registry
title: "Retry transient capture timeouts"
```

When the file lives in the contract registry directory, its name MUST be
`<id>.yaml`.

### 3.2 Risk

```yaml
risk:
  tier: low | medium | high
  dimensions: [money, data-integrity, pii, availability, security]
```

`tier` drives the evidence required by policy. `dimensions` explain why.

### 3.3 Intent

```yaml
intent:
  problem: one paragraph
  expected_behavior: [observable statement, ...]
  non_goals: [explicit exclusion, ...]
```

- `problem` MUST be non-empty.
- `expected_behavior` MUST contain at least one statement, each written so a
  reviewer can decide whether it is satisfied.
- `non_goals` SHOULD be present for any tier above `low`.

### 3.4 Invariants

```yaml
invariants:
  - id: I1
    criticality: must | should
    statement: "Total captured never exceeds the authorized amount."
    rationale: optional
```

An invariant is a proposition. It MUST be falsifiable.

- `must` invariants MUST have at least one obligation. Missing evidence is an
  error.
- `should` invariants without obligations are a warning.
- A statement containing an unresolved placeholder (`TODO`, `FIXME`, `TBD`,
  `XXX`) is an error.

### 3.5 Obligations

```yaml
obligations:
  - id: O1
    invariant: I1
    level: unit | integration | contract | e2e | security | performance | manual
    scenario: "Two captures after a timeout still charge once."
  - id: O2
    invariant: I1
    level: contract
    scenario: "..."
```

The unit of evidence is the obligation, not the test. One obligation MAY be
demonstrated by several tests at different levels.

- `invariant` MUST reference an existing invariant id.
- `scenario` MUST be concrete enough to become a test.
- Every obligation MUST be bound to at least one test (see §5).

### 3.6 Decisions

A decision is a product question only a human may answer.

```yaml
decisions:
  - id: D1
    question: "Does a retry after a PSP timeout count as a duplicate?"
    options: ["counts as duplicate", "counts as new"]
    chosen: "counts as duplicate"
    raised_by: ai
    raised_at: 2026-12-02T09:00:00Z
    answered_by: ronei
    answered_at: 2026-12-02T10:14:00Z
    consequence: "O3 added"
```

- A contract at `approved` or later MUST NOT contain an unanswered decision.
- At `in_review`, an unanswered decision is a warning; below that it is allowed.
- `chosen` MUST be one of `options` when options are given.
- `raised_by`/`raised_at` and `answered_by`/`answered_at` are provenance. They are
  **not** part of the semantic digest; `question`, `options` and `chosen` are.
- Answering a decision therefore changes the semantic content and invalidates any
  existing approval.
- The AI raises decisions (`assay contract raise`); only a human answers them
  (`assay contract decide --by <human>`).
- Raising or answering while the contract is `approved` or later MUST be refused;
  the contract must be reopened first. A silent edit would extend or rewrite a
  signature that no longer applies.

### 3.7 Verification

Mechanical. Written by `assay verify`.

```yaml
verification:
  policy: high
  verdict: pass
  coverage: { changed_lines: 0.86, source: go test -coverprofile }
  mutation: { scope: changed_lines, score: 0.92, killed: 23, survived: 2, justified: 2 }
  checks:
    - { name: go vet, status: pass }
    - { name: gofmt, status: pass }
  evidence: { bundle: .assay/evidence/<id>.json, digest: "sha256:…", tree: "git:…" }
```

- `verdict` MUST be `pass` for the contract to reach `verified`; a `fail` is
  recorded and blocks.
- `checks[].name` MUST be the tool that ran. Categories that were not executed
  (SAST, SCA, secrets) MUST NOT appear.
- `evidence.digest` is the digest of the bundle; `evidence.tree` is the tree the
  evidence measured.

### 3.8 Waivers

A waiver accepts evidence that was not obtained. It is semantic content.

```yaml
waivers:
  - id: W1
    location: pricing/pricing.go:6
    reason: "equivalent: totals are integers and the boundary is unreachable here"
    by: ronei
    at: 2026-12-02T10:00:00Z
```

- `location` MUST look like `path/to/file.go:<line>` and covers every surviving
  mutant on that line.
- `reason` and `by` are required; a waiver without a reason is rejected.
- Waivers are part of the semantic digest: adding one invalidates an existing
  approval.
- A waiver that matches no surviving mutant is reported as `W_UNUSED_WAIVER`.

## 4. Approval

```yaml
approval:
  ai:
    actor: "harness/model@revision"
    at: 2026-12-02T10:00:00Z
    attestation: "impact: 3 packages; adversary: 5 invariants, 2 gaps closed (O7, O8)"
    digest: "sha256:…"
  human:
    actor: ronei
    at: 2026-12-02T10:14:00Z
    affirmed: [I1, I3]
    digest: "sha256:…"
```

### 4.1 The semantic digest

The human `digest` is:

```
sha256: hex(sha256(canonical_json(semantic_projection)))
```

where `semantic_projection` is exactly:

```
{
  "id":         string,
  "title":      string,
  "risk":       { "tier": string, "dimensions": [string] },
  "intent":     { "problem": string, "expected_behavior": [string], "non_goals": [string] },
  "invariants": [ { "id", "criticality", "statement", "rationale" } ],
  "decisions":  [ { "id", "question", "options", "chosen" } ],
  "waivers":    [ { "id", "location", "reason" } ]
}
```

Rules:

- `invariants` and `decisions` are sorted by `id` before hashing, so reordering
  the file never invalidates an approval.
- `decisions` are normalised to `id`, `question`, `options`, `chosen`; provenance
  (`answered_by`, `answered_at`) is not hashed.
- `waivers` are sorted by `location` then `id` and normalised to `id`,
  `location`, `reason`; `by` and `at` are not hashed.
- Obligations, surfaces, verification, approval and state are **not** hashed.

The digest MUST be computed by the tool, never by hand.

### 4.2 Required approvals by state

| State | Requires |
|---|---|
| `draft` | nothing |
| `in_review` | `approval.ai` |
| `approved` | `approval.ai` and `approval.human` with a current digest and at least one affirmed invariant |
| `implementing` … `merged` | the same, and the digest MUST remain current |

Approving with a stale digest is an error `E_APPROVAL_STALE`.

### 4.3 What an approval must contain

- `actor` MUST be present. An anonymous approval is not an approval.
- `affirmed` MUST be non-empty.
- `affirmed` MUST include **every** invariant with `criticality: must`. A `must`
  invariant nobody affirmed was never judged by a human, which is the exact
  failure this format exists to prevent (`E_MUST_NOT_AFFIRMED`).
- The contract MUST have no unanswered decision.
- The digest MUST equal the digest of the semantic content at the moment of
  signing.

### 4.4 Rubber-stamp detection

The approval window is `approval.human.at - approval.ai.at`, both timestamps
recorded by the tool. The heuristic threshold is:

```
max(review_floor_seconds, items * review_seconds_per_item)
items = len(invariants) + len(decisions) + len(expected_behavior)
```

A shorter window emits `W_RUBBER_STAMP`. Defaults are 10 seconds per item and a
30-second floor, configurable in `.assay/config.yaml`; setting
`review_seconds_per_item: 0` disables it.

This is a heuristic over timestamps the tool cannot authenticate. It raises the
cost of a rubber stamp; it does not make one impossible, and it does not pretend
otherwise.

## 5. State machine

```
draft ──► in_review ──► approved ──► implementing ──► verified ──► reconciled ──► merged
            │             │              │               │
            ▼             ▼              ▼               ▼
          draft       in_review      in_review        in_review
```

Every state is a claim. A claim is only allowed when the artifact that justifies
it already exists:

| Transition | Guard |
|---|---|
| `draft → in_review` | `approval.ai` present |
| `in_review → approved` | `approval.ai` and a current `approval.human`; no open decisions |
| `approved → implementing` | current human approval |
| `implementing → verified` | current human approval, an evidence digest, and `verification.verdict: pass` |
| `verified → reconciled` | evidence digest and a passing verdict |
| `reconciled → merged` | — |
| any → `in_review` | revokes `approval.human`, keeps `approval.ai` |
| any → `draft` | clears all approval |
| any → `abandoned` | requires a reason |

There is no force flag. A refused transition MUST NOT modify the contract.

## 6. Binding protocol

Bindings live in the code, not in the contract.

```
Go:   // assay:obligation O1
      func TestX(t *testing.T) { ... }
```

- The annotation is only scanned in `_test.go` files.
- Multiple ids are allowed: `// assay:obligation O1, O2`.
- Directories `.git`, `.assay`, `vendor`, `node_modules`, `testdata` are skipped.
- An obligation declared by **any** contract in the registry is not an orphan.
- Obligation ids are **global** across the registry. A duplicate declaration is
  `E_REGISTRY_OBLIGATION_DUP`, because a binding must resolve to exactly one
  declaration for selection to be sound. Convention: prefix with the contract
  suffix, e.g. `M1-O1`.

Two checks are mandatory when binding enforcement is on:

| Condition | Code | Severity |
|---|---|---|
| declared obligation with no binding | `E_OBLIGATION_UNBOUND` | error |
| binding to an id declared by no contract | `E_BINDING_ORPHAN` | error |
| obligation id declared by two contracts | `E_REGISTRY_OBLIGATION_DUP` | error |
| duplicate binding | `W_BINDING_DUP` | warning |
| no scanner for the repository languages | `W_BINDINGS_UNCHECKED` | warning |

## 7. The declarative delta

`assay contract diff --base <ref>` compares two contracts and reports only the
declarative difference: state, tier, intent, invariants, obligations, surfaces and
decisions. It never reads the code diff.

The delta MUST report an invalidated human approval when the head contract carries
a digest that does not match its semantic content.

## 8. What this version does not do

- No impact graph, no test selection. `surfaces` is declared, not derived.
- No mutation testing.
- No signed evidence bundle.
- No merge gate beyond contract validation.
- No cryptographic signature on approvals: identity and timestamps are
  self-declared. The digest makes tampering evident, not impossible.
- No cryptographic signature on evidence bundles: the digest is tamper-evident,
  not tamper-proof. Sigstore is a later milestone.
- Static checks are only what actually ran (`go vet`, `gofmt`). SAST, SCA and
  secret scanning are not wired, and are not pretended to be.
- Go is the only binding scanner, the only impact provider and the only mutation
  target.

These are M3–M6. Until then the contract is a validated, signed declaration with a
verified link to tests — not yet a proof of non-regression.

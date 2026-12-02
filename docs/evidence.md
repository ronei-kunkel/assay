# Evidence and the gate — normative model

Status: **draft**. This document is normative for M5.

## 1. Purpose

Numbers are worthless if they describe a tree that no longer exists, or if the
contract can claim a verdict nobody can reproduce. `assay verify` produces an
artifact that answers, without re-running anything:

1. what was measured,
2. over which tree,
3. against which policy,
4. for which meaning of the contract.

## 2. The bundle

Written to `.assay/evidence/<contract-id>.json` by default.

```json
{
  "schemaVersion": "assay.dev/evidence/v1alpha1",
  "contract": { "id": "chg-1", "semantic_digest": "sha256:…", "path": "changes/chg-1.yaml" },
  "fingerprint": { "tree": "git:…", "dirty": false, "changes_digest": "sha256:…" },
  "base": "HEAD~1",
  "tool": { "version": "…", "commit": "…" },
  "policy": { "tier": "high", "digest": "sha256:…" },
  "selection": { "…": "the full impact report" },
  "tests": { "packages": ["…"], "passed": true },
  "coverage": { "changed_lines": 0.83, "covered_lines": 5, "total_lines": 6 },
  "mutation": { "score": 0.75, "killed": 3, "survived": 1, "…": "…" },
  "checks": [{ "name": "go vet", "status": "pass" }],
  "created_at": "…",
  "digest": "sha256:…"
}
```

`digest` is the sha256 of the canonical JSON with `digest` empty. Any edit to any
field changes it.

## 3. Binding

The bundle is bound to three things:

| Binding | What it proves |
|---|---|
| its own digest | the evidence was not edited after being produced |
| `contract.semantic_digest` | the evidence supports this meaning, not an older one |
| `fingerprint` | the evidence measured this tree, not another |

The contract is bound by **meaning**, not bytes. `state` and `verification` are
mechanical and change after evidence exists; binding to file bytes would make
every state transition invalidate its own proof.

### 3.1 Fingerprint scope

`tree` is `git:<HEAD tree sha>`. `changes_digest` covers `git diff HEAD` plus the
content of every untracked file. `dirty` reports whether either is non-empty.

Excluded from the fingerprint:

- everything under `.assay/` — the tool's own output;
- the contract file — mechanical fields change after a run, and its meaning is
  bound by digest.

Without those exclusions, writing evidence would invalidate the evidence.

## 4. Policy

`.assay/policy.yaml`, with built-in defaults when absent.

```yaml
apiVersion: assay.dev/v1alpha1
kind: Policy
tiers:
  low:
    coverage_min: 0
  medium:
    coverage_min: 0.70
    mutation_min: 0.70
    require_checks: [go vet]
  high:
    coverage_min: 0.80
    mutation_min: 0.90
    require_checks: [go vet, gofmt]
    require_waivers: true
    forbid_widened: true
```

A tier that sets `mutation_min` without measured mutation **fails**; silence is
not evidence. `require_checks` names checks that must be present and passing.

Checks are named after the tool that ran (`go vet`, `gofmt`), never after a
category it does not implement. Calling `go vet` a SAST would be a lie.

## 5. Verdict

`assay verify` evaluates the policy and records `verification.verdict` in the
contract:

| Verdict | Meaning |
|---|---|
| `pass` | no policy error |
| `fail` | at least one policy error |

A failing verdict is still recorded: evidence of failure is evidence. The state
machine refuses `verified` unless the verdict is `pass`.

## 6. Gate

`assay gate` evaluates only contracts that claim readiness:

| Contract state | Gate result |
|---|---|
| `draft`, `in_review` | `pending` — not a failure |
| `approved`, `implementing`, `verified`, `reconciled` | `pass` or `BLOCK` |
| `merged`, `abandoned` | not evaluated |

Blocking conditions, in order:

1. no readable bundle (`E_NO_EVIDENCE`);
2. bundle digest mismatch (`E_BUNDLE_TAMPERED`);
3. bundle belongs to another contract (`E_BUNDLE_CONTRACT`);
4. semantic digest differs from the contract (`E_CONTRACT_CHANGED`);
5. fingerprint differs from the current tree (`E_EVIDENCE_STALE`);
6. any policy error (coverage, mutation, checks, waivers, widening, approval).

Integrity failures stop evaluation: judging a bundle that cannot be trusted is
worse than refusing to judge it.

## 7. Waivers

A surviving mutant can be accepted, but accepting missing evidence is a
judgement and therefore semantic content:

```yaml
waivers:
  - id: W1
    location: pricing/pricing.go:6
    reason: "equivalent: totals are integers and the boundary is unreachable here"
    by: ronei
    at: 2026-12-02T10:00:00Z
```

- `location` covers every surviving mutant on that line.
- `reason` and `by` are mandatory; a waiver without a reason is rejected.
- Adding a waiver changes the semantic digest and therefore invalidates the
  approval until it is renewed.
- A waiver that no longer matches a survivor is reported (`W_UNUSED_WAIVER`), so
  a moved change cannot keep an old excuse.

## 8. What this does not do

- **No cryptographic signature.** The digest is tamper-evident, not
  tamper-proof: anyone who can rewrite the bundle can recompute the digest. A
  signature (sigstore) is a later milestone.
- **Checks are only what ran.** `go vet` and `gofmt` are real but weak; SAST,
  SCA and secret scanning are not wired yet, and are not pretended to be.
- **Coverage is line-based.** It measures execution, not assertion quality.
  Mutation is what measures sensitivity.
- **Only the selected packages are instrumented.** A changed package that no test
  imports has 0% covered lines, by design.

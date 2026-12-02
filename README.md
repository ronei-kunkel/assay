# assay

**Review the declaration, not the implementation.**

`assay` turns a changeset into a declarative artifact — a *change contract* — that
carries its own evidence: stated intent, invariants that must never stop being
true, and the obligations that demonstrate them. Reviewers read the contract
delta. The machine proves the rest.

```
Humans approve intent and invariants. Machines prove implementation and behaviour.
```

---

## The problem

Reviewing a diff does not scale. The reviewer has to reconstruct why the change
exists, guess whether the tests are sufficient, and mentally simulate the blast
radius — all from the implementation. That is the bottleneck, and it is the wrong
place to spend human attention.

Moving the review to a spec does not help on its own either. A prose spec drifts
from the code, and nothing stops a machine from writing code that ignores it.

`assay` addresses the gap in both directions:

- the contract is **versioned next to the code**, so it cannot drift silently;
- it is **mechanically validated**, so it cannot be empty or self-contradictory;
- obligations are **bound to real tests**, so a promise without evidence is an error;
- the human signature is **bound to a content hash of the semantic fields only**, so
  a signature can never be silently extended to text nobody read.

## The model that makes it work

Every field is classified, and the classification is enforced:

| Class | Fields | Who decides | How it is trusted |
|---|---|---|---|
| **semantic** | `intent`, `invariants`, `risk.tier`, `decisions` | AI proposes, **human signs** | `approval.human.digest` = sha256 of the semantic projection |
| **mechanical** | `surfaces`, `obligations`, `verification` | AI fills, **machine reverifies** | recomputed from the repository and the test run |

Consequences that fall out of that one rule:

- Editing an obligation scenario after approval **keeps** the human signature.
- Editing a single word of an invariant **invalidates** it, automatically.
- A human cannot approve a contract with an open decision.
- An invariant of criticality `must` with no obligation is an error, not a warning.
- A declared obligation with no test is an error. A test that claims an obligation
  nobody declared is also an error.

## Quickstart

```sh
go build -o bin/assay ./cmd/assay

bin/assay init
bin/assay contract new --id chg-0001-add-retry --title "Retry transient capture timeouts"
$EDITOR changes/chg-0001-add-retry.yaml

bin/assay contract validate --all --strict
bin/assay contract diff --base origin/main --all
```

`init` writes `.assay/config.yaml` and `.assay/schema.json`. The schema is embedded
in the binary, so contracts get editor autocomplete and inline validation offline.

## Binding an obligation to a test

The contract declares *what* must hold. The code declares *where* it is checked:

```go
// assay:obligation O1
func TestCaptureOnceAfterTimeout(t *testing.T) { ... }
```

```yaml
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: "Two captures after a timeout still charge once."
```

Two kinds of drift become mechanical failures: an obligation with no test, and a
test bound to an obligation that no contract declares.

The link lives in the code on purpose. Renaming or moving a test does not touch the
contract, and the contract stays short enough to review.

## Cooperative approval

The AI proposes. The human signs. The machine enforces that the human only ever
signs meaning it actually saw.

```sh
assay contract decisions changes/chg-0001-add-retry.yaml
```

```text
chg-0001-add-retry · in_review · 1 open decision(s)

  [open    ] D1 (raised by ai, 2h ago)
      Does a retry after a PSP timeout count as a duplicate?
      options: counts as duplicate | counts as new
      consequence: adds O3 (concurrency obligation) if duplicates
      → assay contract decide --id D1 --choose "<option>"
```

The full flow:

```sh
assay contract ai-attest --actor "harness/model@rev" --attestation "impact: 3 packages; adversary closed 2 gaps"
assay contract decide   --id D1 --choose "counts as duplicate" --by ronei
assay contract approve  --actor ronei --all-must
assay contract state    --to implementing
```

What the guards refuse, on purpose:

- `approve` **fails** while any decision is open.
- `approve` **fails** unless every `must` invariant is explicitly affirmed.
- `state --to implemented`-style leaps **fail**; `verified` requires an evidence
  digest that does not exist yet (that is M5).
- `verified` without evidence is refused rather than assumed.
- Editing intent, an invariant, risk or a decision after approval produces
  `E_APPROVAL_STALE`; the only way forward is an explicit reopen, which revokes
  the signature.
- Approving seconds after the attestation emits `W_RUBBER_STAMP`, computed from
  the two real timestamps — not from a self-reported timer.

Editing through the CLI preserves the file: comments, the `$schema` header and
key order survive. Contract files are read by humans; the tool does not rewrite
them into something else.

## Which tests run

Selection comes from the Go package graph, not from a heuristic on filenames.

```text
test selection · base origin/main · module example.com/shop

changed
  · money/money.go

selected 3 of 5 test package(s) · 41 test function(s)
  ✓ example.com/shop/money   changed
  ✓ example.com/shop/refund  example.com/shop/money → example.com/shop/refund
  ✓ example.com/shop/api     example.com/shop/money → example.com/shop/refund → example.com/shop/api

skipped (no path to the change)
  · example.com/shop/util
  · example.com/shop/report
```

The rule is **fail-closed**:

| Situation | Result |
|---|---|
| file inside a package | that package and every transitive importer with tests |
| file inside `testdata/` | the nearest ancestor package |
| `go.mod`, `go.sum`, `go.work` | the whole module suite |
| file outside any package | the whole module suite, with the reason named |
| a package deleted entirely | the whole module suite |
| docs, `changes/`, `.assay/`, `.github/`, images | ignored |
| changed package with no tests | reported explicitly, never silently dropped |

`--json` for machines, `--md` for a PR body, `--run-regex` for `go test -run`.

The honest limit: the graph is static. Edges created by reflection, `init()`
side effects or config-driven wiring are invisible, so a change can be attributed
too narrowly. Coverage-based dynamic edges are the next step; until then, treat
the selection as a lower bound that a full-suite run in CI still backstops.

## Measuring the tests

Selecting says *what* to run. Mutation says whether running it proves anything.

```text
$ assay mutate --base origin/main

mutation · base origin/main · 2 package(s)

  killed    23
  survived  2
  timeout   0
  invalid   1
  score     92.0% (23/25)

survivors
  ! internal/pricing/pricing.go:42  * → /
  ! internal/pricing/pricing.go:42  2 → 0
```

Faults are injected **only on the lines the changeset touched**, one at a time,
and the tests selected for that changeset are run against each one:

| Operator | Injected fault |
|---|---|
| `== ↔ !=`, `< ↔ <=`, `> ↔ >=` | boundary and equality faults |
| `+ ↔ -`, `* ↔ /`, `% → /` | arithmetic faults |
| `&& ↔ ||`, `& ↔ \|`, `<< ↔ >>` | logical faults |
| `!x → x` | dropped negation |
| literal → `0` or `""`, `true ↔ false` | constant faults |
| statement → deleted | dropped side effect |

Mutants are applied with `go test -overlay`. Nothing is written to your working
tree — verified in the test suite by comparing `git status --porcelain` before and
after a run.

The score is `killed / (killed + survived + timeout)`. Mutants that do not
compile are reported as `invalid` and excluded: a compile error is not evidence
that the tests detect faults. A timeout counts *against* the score. A red baseline
aborts the run instead of producing a number that would mean the opposite.

`--fail-under 0.9` turns the measurement into a check; `--max-mutants` and
`--timeout` bound the cost, and a truncated sample is declared in the report.

## Evidence and the gate

`assay verify` runs the tier policy and writes a self-contained bundle bound to
the tree and to the contract's meaning.

```text
verification · chg-0001-discount · tier high

  tests     pass (1 package(s))
  coverage  83% (5/6 changed lines)
  mutation  75% (3 killed, 1 survived, 0 timeout, 0 invalid)
  checks    go vet pass · gofmt pass

  verdict   FAIL
  bundle    .assay/evidence/chg-0001-discount.json (sha256:b65117e3…)

  error   E_MUTATION_SCORE      mutation score 75% is below the required 90% (3/4 killed)
  error   E_UNWAIVED_SURVIVOR   mutant survived at pricing/pricing.go:6 (> → >=) and no waiver accepts it
```

That block is not hypothetical: the high tier caught an untested boundary.

The policy is declarative and per tier:

| Tier | Requires |
|---|---|
| `low` | approved contract, selected tests pass, approval still current |
| `medium` | + changed-line coverage ≥ 70%, mutation score ≥ 70%, `go vet` |
| `high` | + coverage ≥ 80%, mutation ≥ 90%, `gofmt`, every survivor waived, no widened selection |

`assay gate` judges only contracts that claim readiness. A draft is `pending`,
never `BLOCK` — a gate that blocks drafts teaches people to ignore it.

```text
$ assay gate --all

  chg-0001-discount   approved   BLOCK
      error E_MUTATION_SCORE     mutation score 75% is below the required 90%
      error E_UNWAIVED_SURVIVOR  mutant survived at pricing/pricing.go:6 (> → >=)
```

A surviving mutant can be accepted, but only explicitly and by a person:

```sh
assay contract waive --at pricing/pricing.go:6 \
  --reason "equivalent: totals are integers and the boundary is unreachable here" \
  --by ronei
```

Waiving is semantic content, so it invalidates the approval until it is renewed.

`assay evidence verify <bundle>` recomputes the digest and rechecks the binding
without running anything — evidence can be audited from a CI artifact.

The bundle deliberately excludes `.assay/` and the contract file from its tree
fingerprint: writing evidence must not invalidate the evidence. It binds the
contract by **semantic digest**, so mechanical changes (`state`, `verification`)
are allowed while any change in meaning breaks the binding.

## Driving an agent

The workflow is a state machine with an API. Any harness, any model, asks the
same question:

```json
$ assay next changes/chg-0001-discount.yaml --json
{
  "contract": "chg-0001-discount",
  "state": "approved",
  "summary": "approved: the meaning is signed, the evidence is not",
  "allowed": [
    { "action": "state:implementing", "command": "assay contract state … --to implementing",
      "reason": "start the implementation" },
    { "action": "verify", "command": "assay verify …", "reason": "measure the selected tests" }
  ],
  "blocked": [
    { "action": "state:verified", "reason": "approved → implementing → verified" }
  ]
}
```

Every offered action is legal at that instant; every blocked action carries the
reason. The harness never has to know the CLI, and the CLI refuses illegal steps
even when the harness tries. Prompts are advisory; this is enforcement.

With no contract, `next` answers `contract:new`: a change starts with a
declaration, never with code.

### Agents

Two integrations, neither of which replaces enforcement:

```sh
assay init --agent opencode    # or claude, cursor, agents
assay mcp                      # MCP server over stdio
```

The **skill** makes the workflow discoverable: the harness advertises it when a
repository has `.assay/`, and the agent learns to ask `next`. The **MCP server**
exposes `next`, `validate`, `select`, `test`, `contracts` and `gate` as native
tools. There is deliberately no tool for `approve`, `decide`, `state`, `waive` or
`verify` — an agent that cannot call them cannot skip the human step.

See `docs/agent.md` for the per-harness paths and configuration.

The CI check is the backstop: whatever the harness did, `.github/workflows/assay.yml`
re-runs validation and the gate on the committed tree.

## From local to merge

| Layer | Command | Can be skipped? |
|---|---|---|
| pre-push | `base=$(assay base)` · `validate --all` · `test --base "$base"` | yes (`--no-verify`), and it buys nothing |
| CI | `validate --all` · `test` · `verify` · `gate --all` | only by a repo admin |
| server (self-hosted) | `examples/git/pre-receive`: validate · test · verify · gate | only by a server admin |

`assay test` **requires an approved contract** that authorises the change, and
there is no flag to disable that. The only exemption is a change that is pure
documentation: it authorises no code, so it needs no declaration.

`--no-verify` skips local feedback only. The CI re-runs `verify` on the pushed
tree, so a skipped hook produces no artifact the gate will accept.

The prepush hook is installed with `assay init --hooks`; the server-side hook is
`examples/git/pre-receive`. See `docs/ci.md` for the required-check setup and
`docs/harness.md` for what the agent is allowed to do.

## Languages

Selection is language-agnostic in shape and language-specific in the adapter.

| Language | Graph | Bindings | Execution | Coverage | Mutation |
|---|---|---|---|---|---|
| Go | package | yes | `go test` | yes | yes |
| TypeScript | file | yes | `vitest` / `jest` | yes | yes |

TypeScript coverage comes from the runner's istanbul report and mutation from a
textual scanner that skips strings and comments; mutants run in a temporary copy,
never in the working tree. See `docs/typescript.md`.

### Workspaces

A repository with more than one language module declares them explicitly:

```yaml
# assay.workspace.yaml
modules:
  - id: backend
    root: backend
    language: go
  - id: frontend
    root: frontend
    language: typescript
```

`assay workspace init` discovers the module roots and scaffolds `.assay/` +
`changes/` in each. Every module is a full assay root, with its own contracts,
policy and evidence; commands at the workspace root run per module and **fail if
any module fails**. A change that spans modules needs one contract per module,
and the workspace gate ANDs them.

A non-documentation file outside every module (a root `Makefile`, CI, compose)
implicates all of them: each runs its full suite and needs a contract. Expensive
on purpose — nothing is left unowned. See `docs/workspace.md`.

## Commands

| Command | Purpose |
|---|---|
| `assay init` | Scaffold `.assay/`, detect languages, write the editor schema |
| `assay contract new` | Create a draft contract that fails validation until filled |
| `assay contract validate --all --strict` | Structural, semantic and binding checks |
| `assay contract diff --base <ref>` | Declarative delta, designed for a PR body |
| `assay contract decisions` | The queue of product questions a human must answer |
| `assay contract raise` | The AI adds a question for the human |
| `assay contract decide` | The human answers one question |
| `assay contract ai-attest` | The machine records what it derived and falsified |
| `assay contract approve` | The human signs the semantic digest |
| `assay contract state --to` | Guarded lifecycle transitions |
| `assay select` | Fail-closed test selection from the package graph |
| `assay mutate` | Diff-scoped mutation score for the changed lines |
| `assay verify` | Run the tier policy and write a hash-bound evidence bundle |
| `assay gate` | Judge approved contracts against their evidence |
| `assay evidence verify` | Recompute a bundle's digest and bindings |
| `assay workspace init` | Discover module roots and scaffold each one |
| `assay base` | Merge-base with the default branch — the one definition of "this change" |
| `assay test` | Run the selected tests for the contract that authorises the change |
| `assay contracts` | List contracts, optionally filtered by state |
| `assay graph refresh` | Record runtime edges (which tests executed which packages) |
| `assay next` | The next legal action, with a ready-to-run command |
| `assay instructions` | The harness pack: rules and loop, embedded in the binary |
| `assay skill` | The discoverable harness skill, per harness |
| `assay mcp` | MCP server exposing the read side of the workflow |
| `assay schema` | Print the JSON Schema |

Exit codes: `0` ok, `1` findings, `2` usage error.

## Reviewing with it

`assay contract diff` produces the artifact a reviewer actually reads:

```markdown
## Declarative delta — `chg-0001-add-retry`

**What moved:** 1 obligation(s) changed · risk `medium` → `high`

### Obligations

- `~` **O1**
  - level: "unit" → "contract"
```

No implementation is shown. If the delta does not describe the change you want,
the change is wrong — and you can say so without reading a line of code.

## Trust model (read this before trusting it)

`assay` does not claim to prove the absence of regression. It claims something
narrower and checkable:

1. **Fail closed.** An artifact the tool cannot account for widens the scope
   instead of being skipped. Unknown is never "probably fine".
2. **Two-way binding.** Declarations and code must agree in both directions, or
   the gate fails.
3. **Semantic signatures.** A human signs meaning, not bytes. Mechanical edits do
   not extend the signature; semantic edits revoke it.
4. **No unmarked placeholders.** `TODO` in a semantic field is an error, so an
   unfinished contract can never be approved.
5. **No open questions at approval.** A contract with an unanswered decision
   cannot be approved, so nobody signs an unresolved product question.
6. **Rubber stamps are visible.** An approval that follows the machine attestation
   faster than the contract can plausibly be read is flagged, using real
   timestamps.
7. **Selection fails closed.** A change the impact graph cannot account for widens
   to the whole module suite. Nothing is skipped silently.
8. **Sensitivity is measured, not assumed.** Mutation faults are injected on the
   changed lines and the selected tests are checked for noticing them. The result
   is a number with a list of survivors, not a claim.
9. **Evidence is bound and tamper-evident.** A bundle carries a digest over its
   own content, the contract's semantic digest, and a fingerprint of the tree it
   measured. Editing the evidence, the meaning, or the code breaks the binding.
10. **Illegal steps are refused by the tool, not by the prompt.** Any harness can
    ask `next` what is legal; none can approve, verify or advance state without
    the artifacts that justify it.

The remaining gap is cryptographic, not procedural: digests are tamper-evident
but not tamper-proof. Sigstore-signed bundles and approvals are the next step,
along with adapters for other languages.

## Roadmap

| Milestone | State |
|---|---|
| M1 — contract, validation, digest, bindings, delta | done |
| M2 — cooperative approval, decision queue, state machine | done |
| M3 — impact graph and fail-closed test selection | done |
| M4 — diff-scoped mutation testing | done |
| M5 — evidence bundle, tier policy, contract gate | done |
| M6 — `next --json`, runtime edges, CI gate | done |
| M7 — required contract, `base`, `test`, hooks, harness pack | done |
| M8 — TypeScript adapter: graph, bindings, execution | done |
| M9 — TypeScript coverage and mutation | done |
| M10 — workspace of module roots, one contract per module | done |
| M11 — agent skill and read-only MCP server | done |

Beyond M11: cryptographic signatures (sigstore), the 2026-07-28 MCP revision,
and adapters for more languages. The protocol is language-agnostic; only the
graph, runner and mutator adapters are not.

## Development

```sh
make check     # vet + tests + the repository's own gate
```

The repository validates itself: `changes/` holds the contracts for the tool, and
`make gate` runs the same command the tool imposes on any other project.

## License

Not yet chosen.

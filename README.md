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

What is still ahead (tracked in the roadmap): recording the evidence in the
contract, tier policy, signed bundles and the CI gate. Until those land, `assay`
validates, approves, diffs, selects and measures — the numbers are real, but they
are not yet bound to the tree under review.

## Roadmap

| Milestone | State |
|---|---|
| M1 — contract, validation, digest, bindings, delta | done |
| M2 — cooperative approval, decision queue, state machine | done |
| M3 — impact graph and fail-closed test selection | done |
| M4 — diff-scoped mutation testing | done |
| M5 — evidence bundle, tier policy, contract gate | next |
| M6 — coverage edges, `next --json`, CI gate | planned |

## Development

```sh
make check     # vet + tests + the repository's own gate
```

The repository validates itself: `changes/` holds the contracts for the tool, and
`make gate` runs the same command the tool imposes on any other project.

## License

Not yet chosen.

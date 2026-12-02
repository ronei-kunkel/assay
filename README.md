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

## Commands

| Command | Purpose |
|---|---|
| `assay init` | Scaffold `.assay/`, detect languages, write the editor schema |
| `assay contract new` | Create a draft contract that fails validation until filled |
| `assay contract validate --all --strict` | Structural, semantic and binding checks |
| `assay contract diff --base <ref>` | Declarative delta, designed for a PR body |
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

What is still ahead (tracked in the roadmap): impact-graph test selection,
diff-scoped mutation testing, signed evidence bundles, and the state machine that
blocks implementation before approval. Until those land, `assay` validates and
diffs declarations — it does not yet gate a merge.

## Roadmap

| Milestone | State |
|---|---|
| M1 — contract, validation, digest, bindings, delta | done |
| M2 — cooperative approval, decision queue | next |
| M3 — impact graph and fail-closed test selection | planned |
| M4 — diff-scoped mutation testing | planned |
| M5 — hash-bound evidence, tier policy, gate | planned |
| M6 — state machine, CI gate, `next --json` | planned |

## Development

```sh
make check     # vet + tests + the repository's own gate
```

The repository validates itself: `changes/` holds the contracts for the tool, and
`make gate` runs the same command the tool imposes on any other project.

## License

Not yet chosen.

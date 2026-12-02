# Mutation — measurement model

Status: **draft**. This document is normative for M4.

## 1. Purpose

Test selection answers *what* to run. Mutation answers whether running it
**notices** anything. The output is not a coverage percentage; it is the list of
faults the selected tests failed to detect.

```
score = killed / (killed + survived + timeout)
```

## 2. Scope

Mutants are generated only for lines the changeset added or modified, taken from
the new side of `git diff -U0 <base>`. A file with no hunks against the base is
treated as entirely new and mutated in full.

Never mutated:

- `_test.go` files — mutating the test measures the test, not the code;
- files whose header declares `// Code generated … DO NOT EDIT.`.

## 3. Operators

| Operator | Replacement |
|---|---|
| `==` | `!=` |
| `!=` | `==` |
| `<` / `<=` | `<=` / `<` |
| `>` / `>=` | `>=` / `>` |
| `+` / `-` | `-` / `+` |
| `*` / `/` | `/` / `*` |
| `%` | `/` |
| `&&` / `\|\|` | `\|\|` / `&&` |
| `&` / `\|` | `\|` / `&` |
| `<<` / `>>` | `>>` / `<<` |
| `!x` | `x` |
| int or float literal | `0` |
| string literal | `""` |
| `true` / `false` | `false` / `true` |
| expression statement | deleted line |

A literal that is already `0` or `""` is left alone: mutating a value to itself
measures nothing. Mutants are deduplicated by resulting source content, so a
truncated run is reproducible.

## 4. Isolation

Each mutant is written to a temporary file and applied through
`go test -overlay`. The working tree is never modified. The test suite asserts
this by comparing `git status --porcelain` before and after a run.

## 5. Outcomes

| Outcome | Meaning | Counted in the score |
|---|---|---|
| `killed` | tests failed with the fault in place | yes, as success |
| `survived` | tests passed with the fault in place | yes, as failure |
| `timeout` | suite hung | yes, as failure |
| `invalid` | mutant did not compile | no |

`invalid` is detected by the `[build failed]` marker. A compile error is not
evidence that the tests detect faults, so including it would inflate the score.

## 6. Baseline

Before mutating, the unmutated selected suite must pass. If it does not, the run
aborts with an error. With a red baseline every mutant appears killed, which
would invert the meaning of the number.

## 7. Cost

`--max-mutants` (default 30) and `--timeout` (default 60s per mutant) bound the
run. When the cap truncates the sample, the report says so and keeps both the
generated count and the executed count.

## 8. `--fail-under`

`--fail-under <fraction>` exits non-zero when the score is below the threshold.
This is the primitive the tier policy in M5 builds on; it is not yet wired into
the contract or the merge gate.

## 9. Limitations

- **Equivalent mutants.** Some injected faults are semantically identical to the
  original (for example, deleting a log statement). They cannot be killed and
  will depress the score. M5 adds an explicit, reviewed justification mechanism.
- **Operator set.** The operators catch boundary, arithmetic, logical, constant
  and dropped-side-effect faults. They do not model concurrency, serialization,
  permissions or resource leaks.
- **Changed lines only.** The score describes the changeset, never the repository.
- **Flakiness.** Each mutant runs once with `-count=1`. A flaky test makes the
  score noisy; flakiness tracking is a later milestone.
- **Build tags.** A mutated file that is not compiled under the active tags
  produces an `invalid` mutant, not a kill.

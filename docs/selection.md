# Test selection — model and guarantees

Status: **draft**. This document is normative for M3.

## 1. Purpose

`assay select` answers one question: *which test packages can this changeset
possibly affect?* It exists to make "we ran the relevant tests" an auditable
statement instead of a judgement call.

The design principle is single:

> Selecting too much costs time. Selecting too little hides regressions.
> Therefore every ambiguity resolves toward running more.

## 2. Inputs

- Changed paths: `git diff --name-only --no-renames <base>` against the working
  tree, plus untracked files (`git ls-files --others --exclude-standard`).
- The package graph: `go list -json ./...` in the module root.

Both are required. If `go list` fails, the command fails — it never returns a
partial selection as if it were complete.

## 3. Attribution

Each changed file is mapped to a package:

| Path | Attribution |
|---|---|
| `<dir>/foo.go` where `<dir>` is a package | that package |
| `<dir>/<sub>/foo.json` under a package | the nearest ancestor package |
| `<dir>/testdata/…` | the nearest ancestor package |
| `go.mod`, `go.sum`, `go.work` at the module root | **widen** |
| `.git/`, `changes/`, `.assay/`, `docs/`, `.github/` | ignored |
| `.md`, `.txt`, and common image extensions | ignored |
| anything else | **widen** |

A deleted file whose package directory no longer exists is attributed to an
ancestor package by naive directory walking, which is the wrong blast radius. It
therefore **widens** instead.

## 4. Closure

Reverse edges are built from imports. For a package `P`, the edge `I → P` exists
when `P` imports `I`, including `TestImports` and `XTestImports` — a test that
imports a package must rerun when that package changes.

A multi-source breadth-first search starts at every changed package and walks
reverse edges. Every reached package with tests is selected. The search records a
predecessor for each node, producing a witness chain:

```
changed package → importer → … → selected package
```

That chain is part of the output. A selection without a reason is a bug.

## 4.1 Runtime edges

Static imports are not the whole graph. Reflection, `init()` side effects and
plugin wiring create dependencies the compiler never records.

`assay graph refresh` runs every test package with `-coverpkg=./...` and records
`exercised package -> test packages that executed it`. `assay select` merges
those edges when the recorded fingerprint matches the current tree, and marks
the selection `via: dynamic`. Otherwise the graph is ignored with a warning.

A dynamic edge can only *expand* the selection — it never removes a static edge.
It is attributed as `_runtime_` in the report, so the reviewer can tell why a
package was selected without an import.

## 5. Widening

Widening selects **every test package in the module** and lists each reason.
Widening is triggered by:

- a module manifest change;
- a file that belongs to no package;
- a deleted package directory.

Widening never hides the reason. A widened report with no reasons is a bug.

## 6. Output

```go
type Report struct {
    Base            string
    Module          string
    RootDir         string
    ChangedFiles    []string
    ChangedPackages []string
    Widened         bool
    WidenReasons    []string
    Selected        []Selection   // Package, Dir, Reason, Path, Tests
    Skipped         []Selection
    Untested        []string      // changed packages with no test files
}
```

All slices are sorted. Two runs over the same inputs produce byte-identical
output.

`--json` emits the struct, `--md` renders the review-facing report, and
`--run-regex` prints a `^(TestA|TestB)$` expression covering every selected test
function for `go test -run`.

## 7. What is guaranteed, and what is not

Guaranteed:

- Every selected package has a recorded path from a changed package.
- Anything unattributable widens the scope.
- The output is deterministic and reproducible from the same inputs.

Not guaranteed:

- **Completeness of the graph.** Imports are static. Reflection, `init()` side
  effects, config-driven wiring, plugin loading and generated code create edges
  the compiler never sees.
- **Sufficiency of the selection.** This milestone decides *what to run*, not
  whether what ran is enough. That is M4 (diff-scoped mutation) and M5 (recorded
  obligations). Until then, treat the selection as a lower bound and keep a full
  run in CI.

This limitation is not a footnote — it is the reason the next milestone exists.

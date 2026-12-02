# TypeScript adapter

Status: **draft**. Selection, bindings, execution, coverage and mutation are
implemented. `medium` and `high` are usable with real measurements.

## Capabilities

| Capability | Status |
|---|---|
| file-level import graph | yes |
| reverse closure selection | yes |
| fail-closed widening | yes |
| `// assay:obligation` bindings | yes |
| test execution (vitest, jest) | yes |
| coverage of changed lines | yes, istanbul JSON from the runner |
| mutation on changed lines | yes, textual with strings/comments skipped |
| static checks | no |

## Configuration

`assay init` detects `package.json` and writes `languages: [typescript]`. The
adapter is chosen from `languages` first, then from `go.mod`/`package.json`. In a
polyglot repository, configuration wins.

## The graph

Nodes are **files**: a TypeScript directory holds many modules, so a
package-per-directory model would attribute a change to unrelated siblings.

Imports are found from `import … from`, bare `import`, `export … from`,
`require(…)` and dynamic `import(…)`. Only relative specifiers are resolved
(`.ts`, `.tsx`, `.mts`, `.cts`, `.d.ts`, `.js`, `.jsx`, `.mjs`, `.cjs`, and
`index.*`). Package imports are outside the module graph; `tsconfig` path aliases
are not resolved yet.

Skipped: `node_modules`, `dist`, `build`, `coverage`, `.next`, `out`, `.git`,
`.assay`, `vendor`.

A change to a file that is not a source node (`package.json`, a workflow, a
Makefile) widens the selection to every test file, with the reason listed.

## Test files and bindings

A file is a test when its name contains `.test.` or `.spec.`, or when it lives
under `__tests__`.

```ts
// assay:obligation O1
test('refund is idempotent', () => { ... })
```

The annotation binds to the next `test(` / `it(` call in the same file. An
annotation with no following test still produces a binding (to `file::?`), so the
drift check reports it instead of dropping the declaration.

## Running tests

1. `node_modules/.bin/vitest` → `vitest run <files…>`
2. `node_modules/.bin/jest` → `jest <files…>`

No runner is an error, never a silent success. Whole files are passed: table
driven and generated tests are not reliably addressable by name.

## Coverage

The adapter asks the runner for an istanbul report:

| Runner | Flags |
|---|---|
| vitest | `--coverage.enabled=true --coverage.reporter=json --coverage.reportsDirectory=<dir>` |
| jest | `--coverage --coverageReporters=json --coverageDirectory=<dir>` |

`coverage-final.json` is parsed into executed lines per file, and only the
substantive lines the changeset touched are counted. A statement that did not
execute never counts as covered.

If the runner cannot produce the report, coverage is recorded as zero rather than
guessed — and the tier policy decides whether zero is enough.

## Mutation

Mutants are generated only on the lines the changeset touched, with a textual
scanner that understands strings and comments:

| Operator | Injected fault |
|---|---|
| `=== ↔ !==`, `== ↔ !=` | equality |
| `< ↔ <=`, `> ↔ >=` | boundary |
| `+ ↔ -`, `* ↔ /` | arithmetic |
| `&& ↔ \|\|` | logical |
| `!x → x` | dropped negation |
| `true ↔ false`, number → `0`, string → `""` | constants |

Never mutated: comments, string contents (the string itself becomes `""`),
template literals, `=>`, `**`, `++`, `--`.

### Isolation

Each mutant runs in a **temporary copy** of the project with `node_modules`
symlinked, so the working tree is never modified. A killed process can only leave
a discarded copy behind. This is verified by an end-to-end test that compares the
source file before and after a mutation run.

### Limits

The scanner does not tokenise regex literals or JSX. A mutation there can produce
code that does not compile; those mutants are reported as `invalid` and excluded
from the score, exactly as in Go. Template literals are skipped entirely.

## Tiers

| Tier | Requires |
|---|---|
| `low` | selected tests pass |
| `medium` | + changed-line coverage ≥ 70%, mutation ≥ 70% |
| `high` | + coverage ≥ 80%, mutation ≥ 90%, waivers for survivors, no widening |

Checks are not required for TypeScript because none are wired: asking for a check
that cannot run would make the tier unachievable for the wrong reason.

## Adding another runner

Implement `lang.Adapter` (`Graph`, `Bindings`, `TestCommand`, `Checks`) and, for
measurement, `lang.Coverer` and `lang.Mutator`. File-level languages populate
`impact.Package.Files` so a file is attributed to its exact node.

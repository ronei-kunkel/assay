# TypeScript adapter

Status: **draft**. Covers selection, bindings and execution. Mutation and
coverage are not implemented, and the adapter says so instead of pretending.

## What works

| Capability | Status |
|---|---|
| file-level import graph | yes |
| reverse closure selection | yes |
| fail-closed widening | yes |
| `// assay:obligation` bindings | yes |
| test execution (vitest, jest) | yes |
| `assay test` | yes |
| `assay verify` at tier `low` | yes, tests-only evidence |
| coverage | no |
| mutation | no |
| static checks | no |

`assay mutate` on a TypeScript repository fails with a clear message. A tier that
requires mutation (`medium`, `high`) therefore blocks on `E_MUTATION_MISSING`
rather than passing without a measurement.

## Configuration

`assay init` detects `package.json` and writes:

```yaml
languages: [typescript]
```

The adapter is chosen from `languages` first, then from `go.mod`/`package.json`.
In a polyglot repository, configuration wins — there is no guessing.

## The graph

Nodes are **files**, not directories: in TypeScript a directory holds many
modules, so a package-per-directory model would attribute a change to unrelated
siblings.

Imports are found from:

```ts
import { x } from './x'
import './side-effect'
export { y } from './y'
const z = require('./z')
const w = await import('./w')
```

Only relative specifiers are resolved (`.ts`, `.tsx`, `.mts`, `.cts`, `.d.ts`,
`.js`, `.jsx`, `.mjs`, `.cjs`, and `index.*`). Package imports are outside the
module graph. `tsconfig` path aliases are **not** resolved yet.

Skipped directories: `node_modules`, `dist`, `build`, `coverage`, `.next`, `out`,
`.git`, `.assay`, `vendor`.

A change to a file that is not a source node (`package.json`, a CI workflow, a
Makefile) widens the selection to every test file, with the reason listed.

## Test files

A file is a test when its name contains `.test.` or `.spec.`, or when it lives
under a `__tests__` directory.

Test names are read for the report only; execution passes whole files to the
runner, because table-driven and generated tests are not reliably addressable by
name.

## Bindings

```ts
// assay:obligation O1
test('refund is idempotent', () => { ... })
```

The annotation binds to the next `test(` / `it(` call in the same file. An
annotation with no following test still produces a binding (to `file::?`), so the
drift check reports it instead of silently dropping the declaration.

Obligation ids are global across the registry; prefix with the contract suffix,
e.g. `M8-O1`.

## Running tests

The adapter uses the project's runner:

1. `node_modules/.bin/vitest` → `vitest run <files…>`
2. `node_modules/.bin/jest` → `jest <files…>`

If neither exists, the command fails with an instruction to install one. A
missing runner never becomes a silent success.

## Tiers

| Tier | Usable? |
|---|---|
| `low` | yes — tests must pass, evidence records the executed files |
| `medium` | no — requires coverage and mutation |
| `high` | no — requires coverage, mutation and waivers |

This is deliberate. The alternative — reporting a score that was never measured —
is the failure mode the project exists to prevent.

## Adding another runner

The adapter seam is `internal/lang.Adapter`. A runner needs to implement
`TestCommand` (and optionally `Checks`, `SupportsCoverage`, `SupportsMutation`).
A graph needs to return an `impact.Graph`; for file-level languages, populate
`Package.Files` so the graph can attribute a file to its exact node.

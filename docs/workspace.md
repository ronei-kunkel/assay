# Workspaces

A repository with more than one language module: Go in `backend/`, TypeScript in
`frontend/`. Each module is a **full assay root**; the workspace only decides
which module a change belongs to and runs the per-module pipeline.

## Why not one root with both languages

`assay` chooses one adapter per root. Listing `[go, typescript]` picks the first
and silently leaves the other side unmeasured — and a change in the ignored side
becomes "unattributable", which widens the other language's suite. That is worse
than not supporting it.

## The manifest

```yaml
# assay.workspace.yaml
apiVersion: assay.dev/v1alpha1
kind: Workspace
modules:
  - id: backend
    root: backend
    language: go
  - id: frontend
    root: frontend
    language: typescript
```

Rules, all enforced by `workspace.Validate`:

- ids are unique and kebab-case;
- roots are relative, exist, and do not overlap — **nested modules are rejected**,
  because attribution would be ambiguous;
- language is explicit: in a polyglot repository, guessing is a bug.

## Scaffolding

```sh
assay workspace init
```

It finds directories with `go.mod` or `package.json`, writes the manifest, and
scaffolds `.assay/` + `changes/` in every module. A directory with both markers is
an error: declare it manually.

Running `assay init` at a root with no marker but modules below it suggests the
workspace command instead of creating a root that owns nothing.

## Commands at the workspace root

| Command | Behaviour |
|---|---|
| `test` | runs each touched module; **fails if any fails** |
| `select` | per module, grouped output |
| `mutate` | per module |
| `gate --all` | per module, **AND** |
| `verify --all` | every approved contract of every module |
| `contracts` | aggregated, with a module column |
| `contract`, `next`, `verify <path>` | resolved to the module that owns the path |
| `base` | unchanged: the repository merge-base |

`contract new` requires `--module <id>` at the workspace root.

## Attribution

| Changed path | Module |
|---|---|
| `backend/…` | backend |
| `frontend/…` | frontend |
| `README.md`, `docs/`, `*.md` | none (ignored) |
| `Makefile`, `.github/…`, `docker-compose.yml`, `go.work` | **all** modules |

A non-documentation file outside every module implicates all of them: each
module runs with `--base root` (its full suite) and must have an approved
contract. It is expensive, and it is the price of not inventing an owner.

## Contracts per module

One contract per module. A change that spans both needs two contracts and two
evidence bundles; the workspace gate ANDs them, so one side cannot merge
unverified. Obligation ids are global **within** a module's registry.

## Hooks

```sh
assay workspace init --hooks
```

installs one `pre-push` at the workspace root:

```sh
base=$(assay base --remote origin)
assay test --base "$base"
```

The pre-receive example runs from the workspace root too: `test`,
`verify --all`, `gate`.

## Limits

- No nested modules.
- No Go and TypeScript in the same directory.
- One policy per module; there is no workspace-level policy yet.
- A root-level change is covered by requiring contracts and running full suites;
  there is no contract that declares a root-level obligation.

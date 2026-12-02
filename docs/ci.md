# CI integration

Two lanes: a fast one on every push, and an evidence one once a contract claims
readiness.

## The required check

Branch protection should require the `assay / gate` job. That job reads
artifacts, never the agent's claims.

## The base

Both the pre-push hook and CI must use the same definition of "the base of this
change". That is what `assay base` is for:

```sh
base=$(assay base --remote origin)
```

It resolves `origin/HEAD`, then `origin/main`, `origin/master`, `origin/develop`
or `origin/trunk`, and prints the merge-base with `HEAD`. When it cannot resolve
one, it fails with `git fetch origin` instead of guessing. A first push has no
base; the server-side hook uses `--base root`, which means "the whole tree".

## The workflow

```yaml
name: assay
on: [pull_request]

permissions:
  contents: read

jobs:
  gate:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0        # without this, there is no merge-base

      - uses: actions/setup-go@v5
        with:
          go-version-file: go.mod

      - run: go build -o bin/assay ./cmd/assay

      - name: contracts
        run: ./bin/assay contract validate --all

      - name: fast lane
        run: ./bin/assay test --base "$(./bin/assay base --remote origin)"

      - name: evidence lane
        run: |
          base="$(./bin/assay base --remote origin)"
          for c in $(./bin/assay contracts --state approved,implementing --paths); do
            ./bin/assay verify "$c" --base "$base"
          done
          ./bin/assay gate --all
```

A ready copy lives at `examples/github/assay.yml`.

### Why `verify` runs in CI

`gate` judges a bundle, not a claim. A bundle produced on a developer machine is
tamper-evident, not proven: anyone who can rewrite it can recompute the digest.
Until bundles are signed, the evidence must be produced **in the same trusted
run** that judges it. That is why the evidence lane runs `verify` before `gate`.

After signatures land, `gate` can accept a signed bundle from another machine.

## Pre-push

`assay init --hooks` installs `.git/hooks/pre-push`:

```sh
base=$(assay base --remote origin)
assay contract validate --all
assay test --base "$base"
```

This is fast feedback, not the gate. A developer can always use `--no-verify`.
What they cannot do is merge without the required check, because the CI re-runs
the verification on the pushed tree.

## Server-side enforcement

If a push must be refused before it reaches the branch, use the pre-receive hook
at `examples/git/pre-receive`. It runs on the remote, checks out the pushed
commit, validates, runs the selected tests, verifies and gates. Unlike a client
hook, it cannot be bypassed by the author of the push.

It needs the assay binary and a Go toolchain on the server:

```sh
cp examples/git/pre-receive <repo>.git/hooks/pre-receive
chmod +x <repo>.git/hooks/pre-receive
# ASSAY_BIN=/usr/local/bin/assay
```

## Notes

- `contract validate --all` does not use `--strict` in the gate. `--strict`
  promotes warnings to failures, including the rubber-stamp heuristic; a merge
  gate should block on errors, not on a heuristic that a product decision may
  still turn into a block.
- A repository with no contracts passes `contract validate --all`. That is not a
  hole: `assay test` refuses to run code without a contract, so a code change is
  still caught.
- Evidence bundles and the runtime graph are gitignored: they bind to a tree and
  are regenerated, not committed.

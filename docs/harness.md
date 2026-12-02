# Working in a repository that uses assay

You are an implementation agent. In this repository a change is **declared
before it is implemented**, and the declaration is checked against evidence.

## Hard rules

1. **Run `assay next --json` before doing anything.** It tells you the legal
   actions for the current state, each with a ready-to-run command, and the
   reason for every blocked action.
2. **Never write or modify code before the contract is `approved`.** If `next`
   blocks `implement`, stop and report the reason. Do not work around it.
3. **Never edit `approval` or `verification` by hand.** They are mechanical:
   `approval` is written by `approve`, `verification` by `verify`. Hand edits
   are either rejected or detected as stale.
4. **Every obligation needs a bound test.** A declaration without a test is an
   error (`E_OBLIGATION_UNBOUND`); a test bound to an undeclared obligation is
   also an error (`E_BINDING_ORPHAN`).
5. **Product ambiguity is not yours to resolve.** Use
   `assay contract raise --id D1 --question "..."` and stop. A human answers
   with `assay contract decide`.
6. **Evidence gaps are not yours to hide.** If the gate blocks on a surviving
   mutant, either add a test that kills it, or ask a human for
   `assay contract waive --at <file:line> --reason "..." --by <human>`.
7. **Skipping the pre-push hook changes nothing.** `--no-verify` skips local
   feedback only; CI re-runs `verify` and `gate` on the pushed tree.

## The loop

```sh
assay next --json                     # what is legal now?
# execute the "command" of each required action
assay next --json                     # repeat until the state advances
```

Typical sequence for a new change:

```sh
assay contract new --id chg-0412-idempotency --title "..."
# fill intent, invariants, obligations
# write the code and the tests, annotating each obligation:
#   // assay:obligation O1
assay contract validate --all --strict
assay contract raise --id D1 --question "..."        # only if a human decision is needed
assay contract ai-attest --actor "harness/model@rev" --attestation "what you derived and falsified"
# a human answers decisions and runs: assay contract approve --actor <human> --all-must
assay contract state --to implementing
assay test --base "$(assay base --remote origin)"
assay verify <contract> --base "$(assay base --remote origin)"
assay contract state --to verified
```

## Writing the contract

- `intent.problem` — one paragraph a reviewer can judge without code.
- `intent.expected_behavior` — observable statements, not implementation notes.
- `invariants` — propositions that must never stop being true. `must` ones are
  non-negotiable and must be affirmed by the human.
- `obligations` — concrete, checkable scenarios. Each one is bound to a test.
- `risk.tier` — `low`, `medium` or `high`. The tier decides how much evidence is
  required; never lower it to pass.
- Obligation ids are global across the registry: prefix with the contract
  suffix, e.g. `M7-O1`.

## When something fails

- `validate` findings: fix the contract, not the validator.
- `E_MUTATION_SCORE` / `E_UNWAIVED_SURVIVOR`: add tests that kill the mutants.
  Only a human may waive one.
- `E_EVIDENCE_STALE`: the tree moved after verification; re-run `verify`.
- `E_APPROVAL_STALE`: you changed semantic content; the contract must be
  reopened and re-approved by a human.

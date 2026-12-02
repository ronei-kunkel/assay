---
name: Assay Change Workflow
description: Use when a repository has .assay/ or assay.workspace.yaml and a change must be implemented. Declares the change before coding, binds tests to obligations, and runs only the selected tests.
---

<!-- assay-managed skill: regenerate with `assay skill --harness opencode --force` -->

# Assay

A change is declared before it is implemented.

## Hard rules

1. Run `assay next --json` before anything else. Execute the `required`
   commands; treat `blocked` as final.
2. Never write or modify code before the contract is `approved`.
3. Never edit `approval` or `verification` by hand.
4. Every obligation needs a bound test, annotated above the test:

   ```
   // assay:obligation O1
   ```

5. Product ambiguity goes to a human: `assay contract raise`, then stop.
6. Evidence gaps are closed with a test. Only a human may waive a surviving
   mutant.
7. Skipping the pre-push hook changes nothing: CI re-runs `verify` and `gate`.

## The loop

```sh
assay next --json
```

Execute the commands it lists, then ask again. Each state transition is gated by
an artifact that must exist first.

Full rules: `assay instructions`.

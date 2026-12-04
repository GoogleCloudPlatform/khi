# `test_redundancy`

- **Category**: Dynamic Advisory (`ADVISORY`, runs in `qa-slow-advisory`)
- **Scope**: Touched Go `Test*` functions/subtests and TypeScript `*.spec.ts` specs
- **Threshold / Trigger**: Subtests or specs classified as `SAME PATH` (identical branch-polarity path with kills subsumed by another test) or `NO OUTPUT CHECK` (error-nil-only test with zero kills on an already-covered path)

## What This Rule Checks

Compares branch-polarity traces and mutant kills across sibling tests to surface duplicate equivalence-class cases or tests whose assertions are too weak to distinguish behavior from a sibling test.

## General Remediation Techniques

1. **Strengthen weak assertions (`NO OUTPUT CHECK` / `SAME PATH`)**: Upgrade `err == nil` or `toBeTruthy()` checks to assert concrete return values with `cmp.Diff(tc.want, got)` (Go) or `toEqual(...)` (TypeScript) so each case verifies distinct behavior and kills unique mutants.
2. **Consolidate duplicates introduced in the current change**: Merge or remove pure equivalence-class duplicates newly added in this PR (such as boilerplate `it('should create', ...)` specs already covered by behavior specs or repeated identical branches).
3. **Group same-polarity pre-existing inputs inside one `t.Run` case**: Keep multiple pre-existing boundary vectors in an `inputs` or `queries` slice evaluated together and verified via `cmp.Diff(tc.want, got)` so every pre-existing vector stays tested.
4. **Compose stdlib helpers or inject minimal collaborator stubs**: Replace trivial wrapper loops in production code with stdlib helpers (`slices.Sort`, `slices.Compact`, `slices.Equal`, `cmp.Or`), or stub collaborator helpers in caller unit tests so caller tests focus on caller behavior rather than mirroring helper internals.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Keep a flagged subtest unchanged when it guards a distinct regression axis that differential branch-polarity tracing leaves unmutated (for example, cross-function baseline isolation or a regression test guarding untouched helper logic), and record the guarded invariant concisely for review.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Whenever resolving a redundancy finding would delete a pre-existing test case or narrow a pre-existing assertion from `main`, pause and ask the user for explicit approval first.

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go CODEQUALITY_MAX=0` and `go test -race -count=1 ./<pkg>/...`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts CODEQUALITY_MAX=0` and `make test-web`.

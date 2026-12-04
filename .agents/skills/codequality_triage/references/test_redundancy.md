# `test_redundancy`

## Why This Rule Exists

Subtests or specs that execute the exact same branch path without killing unique mutants (`SAME PATH`) or check only `err == nil` (`NO OUTPUT CHECK`) slow down the suite without adding regression protection.

## Common Causes and How to Respond

### Weak assertions (`NO OUTPUT CHECK` or `SAME PATH`)

Upgrade `err == nil` or `toBeTruthy()` assertions to verify concrete outputs with `cmp.Diff(tc.want, got)` (Go) or `expect(got).toEqual(want)` (TypeScript) so each case kills unique mutants and proves distinct behavior.

### Duplicate test case newly added in the current PR

Consolidate or remove pure equivalence-class duplicates introduced in the current change (for example, a boilerplate `it('should create', ...)` spec already covered by behavioral specs).

### Multiple pre-existing same-polarity inputs

Group pre-existing boundary vectors into a single `t.Run` case (evaluating an `inputs` slice and comparing with `cmp.Diff`) so every pre-existing vector stays verified, or replace trivial production wrapper loops with standard library helpers (`slices.Sort`, `slices.Compact`, `cmp.Or`).

### Subtest guards a distinct invariant outside differential mutation

When the flagged case verifies cross-function baseline isolation or an untouched helper invariant that differential mutation leaves unmutated, **Retain** it unchanged and explain the guarded invariant briefly for reviewers.

### Resolving redundancy requires deleting a pre-existing test case from `main`

Because removing a pre-existing test from `main` carries high risk of dropping regression protection, pause and **Ask User** for explicit approval before deleting or narrowing any pre-existing test.

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go CODEQUALITY_MAX=0` and `go test -race -count=1 ./<pkg>/...`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts CODEQUALITY_MAX=0` and `make test-web`.

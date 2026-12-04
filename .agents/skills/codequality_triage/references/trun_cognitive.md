# `trun_cognitive`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go `t.Run` and `b.Run` subtest closure bodies in `*_test.go`
- **Threshold / Trigger**: Cognitive complexity `<= 11` per subtest body (legacy subtests above `11` enforce `after <= before`)

## What This Rule Checks

Measures cognitive complexity inside each `t.Run` or `b.Run` closure body. Keeping subtest bodies linear ensures test expectations are explicit literals rather than re-implemented production branching.

## General Remediation Techniques

1. **Declare explicit literal `want` values in `testCases`**: Compute expected outputs statically in the table and verify them with a single `cmp.Diff(tc.want, got)` for structs, slices, maps, or multiline strings and `==`/`!=` for scalars.
2. **Give each method or contract its own `Test*` function**: Split multi-behavior tables that rely on many optional `if tc.checkX` flags into dedicated `Test*` functions where every table field applies to every case.
3. **Separate error and success verification cleanly**: Group happy-path cases and error-path cases into focused `Test*` functions when their assertion shapes diverge significantly.
4. **Keep assertions linear and independent**: Write one `if` statement per independent check (`err`, return value, recorded side effects) and guard optional `cmp.Diff` checks cleanly (`if tc.wantEvents != nil { ... }`).

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant subtests to `<= 11` and legacy subtests to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external protocol harness mandates richer subtest branching. Legacy `RATCHET_REGRESSION` findings always require `after <= before`.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Ask the user before deleting any pre-existing test case or narrowing pre-existing assertions from `main`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

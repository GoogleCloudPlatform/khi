# `test_helper_cognitive`

## Why This Rule Exists

Complex helper functions inside `*_test.go` turn into untested production code that can hide fixture bugs and make test failures difficult to diagnose.

## Common Causes and How to Respond

### Long sequence of fallible setup calls

Replace repeated `if err != nil { t.Fatalf(...) }` blocks with a small error-latching builder struct or a concise helper method (`mustWriteFile`) that fails immediately on the first error.

### One helper handles many optional modes via flags

Split the multi-mode helper into small, single-purpose builders named after the exact fixture state each one creates (for example, `newEmptyStore`, `newPopulatedStore`).

### Reusable test infrastructure grew genuinely complex

Move reusable harnesses or fakes into a dedicated tested package (such as `pkg/testutil/...`) and add unit tests verifying the helper's own edge cases.

### External protocol or harness constraint

When an external protocol requires a complex test harness and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(test_helper_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

# `test_helper_cognitive`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Non-entry helper functions in Go `*_test.go` files
- **Threshold / Trigger**: Cognitive complexity `<= 15` per test helper (legacy helpers above `15` enforce `after <= before`)

## What This Rule Checks

Measures cognitive complexity in helper functions inside `*_test.go` files. Keeping test helpers simple prevents complex, untested logic from accumulating inside test suites.

## General Remediation Techniques

1. **Use an error-latching builder or recorder struct**: For sequential fallible fixture setup, wrap repeated `if err != nil { t.Fatalf(...) }` steps in small methods on a fixture builder struct (`b.writeFile(...)`, `b.runCmd(...)`).
2. **Drive setup from declarative tables**: Replace conditional fixture branches with a `[]struct{...}` spec slice iterated by a short loop.
3. **Split setup and assertion helpers by responsibility**: Separate environment construction (`newTestRepo`) from result verification (`assertTimelineState`) so each helper stays concise and reusable across sibling tests.
4. **Promote shared complex harnesses into tested test packages**: Move substantial reusable test infrastructure into a dedicated package under `pkg/testutil/...` with its own unit tests.

## When to Retain or Escalate

- **Blocking resolution**: Simplify compliant test helpers to `<= 15` and legacy helpers to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external test protocol requires a richer helper. Legacy `RATCHET_REGRESSION` findings always require `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

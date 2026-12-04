# `closure_slice_indirection`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go production and test files (`*.go`, `*_test.go`)
- **Threshold / Trigger**: Newly added slice or array literal containing 4 or more inline function literals (`[]func(){...}`) exceeding the per-function base count

## What This Rule Checks

Detects newly added slices or arrays of 4 or more inline closures. Packing sequential fallible steps into a slice of closures obscures control flow and often arises while trying to work around `func_cognitive` or `test_helper_cognitive`.

## General Remediation Techniques

1. **Use an error-latching builder or recorder struct**: For sequential fallible setup or pipeline steps, define a small struct that stores the first `err` and runs each named method cleanly:

   ```go
   type setupSteps struct {
     err error
   }

   func (s *setupSteps) run(step func() error) {
     if s.err == nil {
       s.err = step()
     }
   }
   ```

2. **Use a declarative `[]struct{...}` data table**: When the closures share uniform logic parameterized by inputs and expected values, replace the closure slice with a plain data table and a clean loop.
3. **Extract named cohesive functions or methods**: Give each substantial phase a descriptive function name so stack traces and code navigation stay clear.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a genuine domain strategy table or middleware pipeline naturally stores heterogeneous callbacks (such as a hook registry or ordered cleanup chain) and note that architectural role briefly.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

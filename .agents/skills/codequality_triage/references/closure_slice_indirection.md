# `closure_slice_indirection`

## Why This Rule Exists

Packing sequential steps into `[]func() error{...}` hides control flow and stack frames, and commonly appears as a workaround for complexity budgets.

## Common Causes and How to Respond

### Sequential fallible setup or assertions in `*_test.go`

Simple single-condition `if ... { t.Fatalf/Errorf(...) }` guards in `*_test.go` already incur **zero** cognitive complexity, so wrapping them in closure slices, `must*` wrappers, or single-caller stateful error-latching `*Harness` / `*Builder` structs is unnecessary and **prohibited** (Goodharting).

Write the setup -> act -> assert story linearly inside the test function using plain `if ... { t.Fatalf/Errorf(...) }` guards, reserving `t.Helper()` functions for stateless helpers shared across multiple tests (or moving genuinely reusable fixtures to `pkg/testutil/...`).

### Sequential fallible setup or pipeline steps in production code

In production functions, replace the closure slice with cohesive domain helpers, a declarative `[]struct{...}` table, or (for long sequential `if err != nil { return err }` chains) a small error-latching builder or recorder struct that stores the first error and runs named steps cleanly:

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

### Uniform steps differing only in input data

Replace the closure slice with a declarative `[]struct{...}` data table driven by a single readable loop, or extract substantial stages into named domain functions.

### Genuine heterogeneous callback registry, hook list, or middleware chain

When the domain genuinely requires an ordered list of heterogeneous callbacks (such as a hook pipeline or cleanup registry), **Retain** the structure unchanged and note its architectural role briefly for reviewers.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

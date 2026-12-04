# `closure_slice_indirection`

## Why This Rule Exists

Packing sequential steps into `[]func() error{...}` hides control flow and stack frames, and commonly appears as a workaround for complexity budgets.

## Common Causes and How to Respond

### Sequential fallible setup or pipeline steps

Replace the closure slice with a small error-latching builder or recorder struct that stores the first error and runs named steps cleanly:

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

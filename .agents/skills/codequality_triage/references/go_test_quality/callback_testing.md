# `go_test_quality/callback_testing`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_test_quality.yaml`)
- **Scope**: Touched Go unit test functions (`changed_go_test_funcs`)
- **Threshold / Trigger**: Evaluated as `assertion_inside_callback` or `unverified_callback_invocation`

## What This Rule Checks

Verifies that callbacks, closures, listeners, or progress hooks passed to the system under test record invocations and arguments into local test state during Arrange, and that all assertions run outside the callback in Assert (preventing silent passes when the callback receives zero invocations).

## General Remediation Techniques

1. **Record callback invocations in Arrange and assert outside in Assert (`assertion_inside_callback`)**:

   ```go
   var gotProgress []float64
   recordProgress := func(pct float64) {
     gotProgress = append(gotProgress, pct)
   }

   err := Export(items, recordProgress)

   if err != nil {
     t.Fatalf("Export() unexpected error: %v", err)
   }
   if diff := cmp.Diff([]float64{0.5, 1.0}, gotProgress); diff != "" {
     t.Errorf("progress mismatch (-want +got):\n%s", diff)
   }
   ```

2. **Use thread-safe recording for concurrent callbacks**: Guard recorded slices or counters with a `sync.Mutex`, `atomic`, or buffered channel when the system under test invokes callbacks from background goroutines.
3. **Assert recorded counts or arguments explicitly (`unverified_callback_invocation`)**: When testing callback-driven behavior, verify both that the callback ran the expected number of times and that it received the expected arguments.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the closure is a pure test-framework hook (`t.Run`, `t.Cleanup`, `f.Fuzz`) or a passive dependency stub whose invocation is orthogonal to the behavior under test.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

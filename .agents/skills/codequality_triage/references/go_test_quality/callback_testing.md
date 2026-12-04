# `go_test_quality/callback_testing`

## Why This Rule Exists

Placing `t.Errorf`, `t.Fatalf`, or `cmp.Diff` inside a callback allows the test to pass silently whenever the callback is skipped or fails to run.

## Common Causes and How to Respond

### Assertions inside a synchronous callback

Record calls and arguments into a local slice during Arrange, invoke the target in Act, and assert the recorded slice in Assert with `cmp.Diff`:

```go
var gotEvents []string
onEvent := func(name string) {
  gotEvents = append(gotEvents, name)
}

runPipeline(onEvent)

if diff := cmp.Diff(tc.wantEvents, gotEvents); diff != "" {
  t.Errorf("events mismatch (-want +got):\n%s", diff)
}
```

### Assertions inside a concurrent or goroutine callback

Protect recorded calls with a `sync.Mutex`, `atomic`, or buffered channel in Arrange, synchronize completion deterministically (`testing/synctest` or channels), and assert outside after Act.

### Standard `testing` harness callbacks (`t.Run`, `t.Cleanup`, `f.Fuzz`)

Assertions inside `t.Run`, `t.Cleanup`, or `f.Fuzz` are standard harness usage; **Retain** if flagged on those framework callbacks.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

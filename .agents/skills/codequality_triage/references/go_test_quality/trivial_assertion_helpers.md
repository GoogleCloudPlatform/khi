# `go_test_quality/trivial_assertion_helpers`

## Why This Rule Exists

Extracting a few lines of `for` + `if ... { t.Errorf(...) }` or a thin `cmp.Diff` wrapper into a `t.Helper()` function forces readers to jump away from `t.Run` just to see what a test asserts, and `bool`-flag polarity parameters (`wantMatch bool`) hide the expected outcome behind indirect phrasing. Because simple single-condition `if ... { t.Errorf/t.Fatalf(...) }` guards already incur zero cognitive complexity, keeping straightforward assertions inline (DAMP over DRY) makes test failures and diffs easier to read.

## Common Causes and How to Respond

### Short assertion loop or `bool`-flag polarity helper

Inline the loop directly inside the calling `t.Run` body and write explicit positive and negative checks with literal expected values instead of passing a `wantMatch bool` flag (even when repeated across two or more tests):

```go
for _, sample := range tc.matches {
  if !re.MatchString(sample) {
    t.Errorf("MatchString(%q) = false, want true", sample)
  }
}
for _, sample := range tc.misses {
  if re.MatchString(sample) {
    t.Errorf("MatchString(%q) = true, want false", sample)
  }
}
```

### Thin wrapper around `cmp.Diff`, `errors.Is`, or scalar equality

Remove wrappers such as `mustEqual`, `assertNoErr`, or `assertDiff` and write the standard `if err != nil { t.Fatalf(...) }` or `if diff := cmp.Diff(tc.want, got); diff != "" { t.Errorf(...) }` check directly in the test body.

### Non-trivial fixture setup or structural comparison helper

When the flagged `t.Helper()` builds substantial test fixtures (servers, workbenches, archives, fakes), orchestrates concurrency, or performs multi-step structural normalization before asserting (or is an untouched pre-existing helper outside the current diff), **Retain** it unchanged and explain its substantive responsibility in one sentence for reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

# `go_test_quality/mirror_tests`

## Why This Rule Exists

When a test computes `want` by copying the production formula, branches, or formatting logic—or checks a function against itself or the same constant it returns—a bug in production is reproduced inside the test and still passes. Independent, concrete expectations verify the external contract instead of echoing the implementation.

## Common Causes and How to Respond

### Expected value re-implements production logic

Replace expressions copied from the companion `.go` file (formulas, `if`/`switch` branches, loops, regexes, or string formatting) with explicit, hand-written literal `want` values in `testCases` or the assertion:

```go
// Avoid: mirrors strings.ToLower(ns + "/" + name) from production.
// want := strings.ToLower(tc.ns + "/" + tc.name)

// Prefer: independent concrete literal expectation.
if got := cacheKey("Default", "Pod-A"); got != "default/pod-a" {
  t.Errorf("cacheKey() = %q, want %q", got, "default/pod-a")
}
```

### Tautological assertion or constant echo

When a test calls the same production function on the same input to compute `want`, asserts an unbranched getter directly against the exact same production constant it returns (for example `DefaultTimeout() != defaultTimeout`), or reads back a value just assigned to a stub without exercising production logic, replace the expectation with a literal contract value or observable behavior check (or remove the redundant check if the constant is already pinned to a literal elsewhere).

### Valid dynamic, oracle, sentinel, or interaction checks

If the flagged test checks a genuinely valid pattern—such as `filepath.Join(tmpDir, "a")`, `runtime.NumCPU()`, pinning a constant to a literal (`DefaultModel != "gemini-decision-2"`), verifying branch selection via a sentinel/enum/default constant (`errors.Is(err, ErrNotFound)` or empty override selecting `DefaultModel`), an independent brute-force oracle for an optimized algorithm, an explicit idempotency/round-trip property (`decode(encode(x)) == x`), or mock/stub/spy call checks—**Retain** the test and state that invariant in one sentence for reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

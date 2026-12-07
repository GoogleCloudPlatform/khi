# `compound_test_assert`

## Why This Rule Exists

Combining four or more failure checks with `||` in a single `if ... { t.Errorf(...) }` statement hides which specific field or invariant drifted when the test fails.

## Common Causes and How to Respond

### Checking multiple fields of a returned struct, slice, or map

Declare a single literal `want` struct in `testCases` and compare with `cmp.Diff(tc.want, got)` so failures display every mismatched field in context:

```go
if diff := cmp.Diff(tc.want, got); diff != "" {
  t.Errorf("Parse() mismatch (-want +got):\n%s", diff)
}
```

### Checking several independent outputs (error, return value, side effects)

Write one focused `if` statement per independent contract check so each failure message names the exact mismatch, guarding optional assertions explicitly before calling `cmp.Diff` (for example, `if tc.wantRequests != nil { ... }`). When one subtest checks many unrelated contracts, split each contract into its own `Test<Subject><Behavior>` function.

### Single atomic range or membership invariant over one value

When every `||` disjunct validates the same property on a single value and the failure message prints that full value, **Retain** the assertion and note the invariant briefly for reviewers.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

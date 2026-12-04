# `exported-member-doc`

## Why This Rule Exists

Exported struct fields and interface methods are part of the package's public contract. Missing or unpunctuated comments leave callers guessing about units, defaults, and semantics.

## Common Causes and How to Respond

### Missing GoDoc on an exported struct field or interface method

Add a concise comment starting with the exact symbol name and a third-person singular verb, ending with a period:

```go
type RetryPolicy struct {
  // MaxAttempts sets the total number of request attempts before failing.
  MaxAttempts int
}
```

### Existing comment omits the symbol prefix or trailing period

Revise the first sentence so it begins with the exact exported identifier and ends with a period.

### Field or method is strictly package-internal

If external packages have zero reason to access the field or method, unexport it (lowercase first letter) and update package references directly.

## Verification

- Run `make lint-go LINT_PKGS=./<pkg>/...` or `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

# `test_trun_shell_wrapper`

## Why This Rule Exists

Wrapping independent `t.Run("...", func(t *testing.T) { ... })` blocks (or a single `t.Run`) inside a `Test*` function that declares no shared setup and runs no table loop adds indentation and hides independent contracts behind a Jasmine-style `describe` shell. It also bypasses `test_entry_cognitive` accounting because nested `t.Run` bodies are skipped when scoring the enclosing `Test*` entry.

## Common Causes and How to Respond

### Independent scenarios grouped in a shell `Test*` for naming alone

Promote each standalone `t.Run` block into its own top-level `Test<Subject>_<Behavior>(t *testing.T)` function with a concise preceding `// ... .` doc comment:

```go
// TestCache_HitsExistingKey returns the stored value when the key is present.
func TestCache_HitsExistingKey(t *testing.T) { ... }

// TestCache_MissesAbsentKey reports not found when the key is absent.
func TestCache_MissesAbsentKey(t *testing.T) { ... }
```

### Single-case `t.Run` wrapping the entire test body

Remove the outer `t.Run` closure and place its body directly inside the `Test*` function.

### Uniform scenarios that actually belong in a table-driven test

When the subtests share the same Arrange -> Act -> Assert structure and differ only in inputs and expected outputs, consolidate them into a declarative `testCases := []struct{...}` slice driven by a single `for _, tc := range testCases { t.Run(tc.name, ...) }` loop.

### Expensive fixture genuinely shared across subtests

Hoist the shared setup (such as constructing a temporary archive, server, or index) above the `t.Run` calls inside the `Test*` function so it runs once and clearly justifies subtest grouping.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

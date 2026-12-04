# `aaa_phase_comment`

## Why This Rule Exists

Standalone `// Arrange`, `// Act`, and `// Assert` comments add repetitive clutter to test bodies because blank lines already separate the three phases cleanly.

## Common Causes and How to Respond

### Structural phase-label comments inside Go or TypeScript tests

Remove the standalone label line and keep one blank line separating Arrange, Act, and Assert:

```go
cache := NewCache()
cache.Add("k", "v")

cache.Clear()

if got := cache.Len(); got != 0 {
  t.Errorf("Len() = %d, want 0", got)
}
```

### Substantive setup or invariant comment prefixed with a phase label

When the comment actually explains a non-obvious precondition or invariant, rewrite it as a direct sentence explaining that invariant (ending with a period).

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` (or `QA_LANG=ts` for TypeScript).

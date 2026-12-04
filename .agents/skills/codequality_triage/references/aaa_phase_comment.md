# `aaa_phase_comment`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go `*_test.go` functions and TypeScript `*.spec.ts` blocks
- **Threshold / Trigger**: `0` standalone `// Arrange`, `// Act`, or `// Assert` phase-label comments (case-insensitive, with optional `.` or `:`; legacy files enforce `after <= before`)

## What This Rule Checks

Detects standalone single-line phase labels (`// Arrange`, `// Act`, `// Assert`) inside Go test functions and TypeScript specs. Blank lines already separate the three phases cleanly, keeping test bodies readable and reserving comments for non-obvious invariants.

## General Remediation Techniques

1. **Separate Arrange, Act, and Assert with blank lines**: Remove the standalone `// Arrange`, `// Act`, or `// Assert` line and keep a single blank line between the three phases:

   ```go
   cache := NewCache()
   cache.Add("k", "v")

   cache.Clear()

   if got := cache.Len(); got != 0 {
     t.Errorf("Len() = %d, want 0", got)
   }
   ```

2. **Replace boilerplate labels with substantive intent when needed**: When a setup step or invariant is genuinely non-obvious, write a concise sentence explaining why that specific setup or assertion matters (ending with a period).

## When to Retain or Escalate

- **Blocking resolution**: Remove every standalone phase-label comment directly; this rule accepts zero suppression directives.

## Verification

- Go: run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.
- TypeScript: run `make qa-fast-must BASE=<BASE_REV> QA_LANG=ts`.

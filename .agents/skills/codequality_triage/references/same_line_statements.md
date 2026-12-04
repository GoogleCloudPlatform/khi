# `same_line_statements`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production (`*.go`) and test (`*_test.go`) files
- **Threshold / Trigger**: `0` blocks with two or more statements starting on the same line (deduplicated to one finding per line; legacy files enforce `after <= before`)

## What This Rule Checks

Inspects every block (`*ast.BlockStmt`) containing at least two statements and reports lines where multiple statements start on the same physical line. Keeping one statement per line keeps side effects, channel operations, and control flow easy to scan in diffs and reviews.

## General Remediation Techniques

1. **Place each statement on its own line**: Expand semicolon-separated or compact single-line blocks into standard multi-line Go formatting:

   ```go
   ch := make(chan struct{})
   close(ch)
   <-ch
   ```

2. **Expand single-line goroutine and callback closures**: Write multi-statement `go func() { ... }()` and callback bodies across multiple lines so each operation stands clearly on its own line.
3. **Run `gofmt` / `make format-go` after expanding**: Keep indentation and spacing consistent across surrounding statements after splitting lines.

## When to Retain or Escalate

- **Blocking resolution**: Expand every multi-statement line into separate lines; this rule accepts zero suppression directives.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

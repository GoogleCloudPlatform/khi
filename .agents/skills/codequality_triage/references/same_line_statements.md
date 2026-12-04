# `same_line_statements`

## Why This Rule Exists

Placing multiple statements on the same physical line compresses control flow and hides side effects, assignments, and channel operations during code review.

## Common Causes and How to Respond

### Compact single-line goroutine or callback closures

Expand multi-statement `go func() { ... }()` and callback bodies across multiple lines so each operation is visible on its own line.

### Semicolon-separated setup or channel statements

Split statements onto individual lines and run `make format-go`:

```go
ch := make(chan struct{})
close(ch)
<-ch
```

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

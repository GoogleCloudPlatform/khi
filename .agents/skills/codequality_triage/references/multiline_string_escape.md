# `multiline_string_escape`

## Why This Rule Exists

Embedding `\n` escapes inside double-quoted multiline strings hides the real line structure of fixtures, YAML, JSON, and log snippets, making reviews and diffs unnecessarily hard to read.

## Common Causes and How to Respond

### Multiline fixture, YAML, JSON, or log snippet written with `\n`

Replace the double-quoted literal with a raw backquote string preserving actual line breaks:

```go
input := `kind: Pod
metadata:
  name: web-0
`
```

### Multiline text also contains literal backquotes

Use raw backquote segments concatenated around double-quoted backquotes (`"` + `` "`" `` + `"`), keeping multi-line structure visible while escaping only the backquote characters.

### Diagnostic or `cmp.Diff` format message

Keep single-line format strings with a trailing `\n` (such as `fmt.Errorf("mismatch:\n%s", diff)`) concise on one line.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

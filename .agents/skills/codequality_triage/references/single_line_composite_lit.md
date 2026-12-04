# `single_line_composite_lit`

## Why This Rule Exists

Packing many struct fields or slice elements onto a single wide line makes field names hard to scan and turns small value edits into noisy whole-line diffs.

## Common Causes and How to Respond

### Wide multi-field struct, slice, or map literal on one line

Break the literal across multiple lines with one field or element per line and trailing commas so `gofmt` aligns fields cleanly:

```go
entry := record{
  first:  "alpha",
  second: "beta",
  third:  "gamma",
}
```

### Repeated wide nested literals across table test cases

Extract shared sub-structs into a small domain fixture helper or package variable so each test row highlights only the fields that vary.

### Intentional column-aligned domain or protocol matrix

When compact single-line rows intentionally preserve column-wise visual alignment and wrapping would obscure tabular structure, **Retain** the layout and note that rationale briefly for reviewers.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

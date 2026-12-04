# `file_code_lines`

## Why This Rule Exists

Very large production Go files accumulate unrelated types and responsibilities, slowing navigation and blurring ownership boundaries. Comments, blank lines, and imports are already excluded from the count.

## Common Causes and How to Respond

### Multiple domain types or pipeline stages grew in one file

Split cohesive types and their methods into sibling files in the same package named after their domain role (for example, `parser.go`, `validator.go`, `renderer.go`), and pair each new file with its companion `*_test.go` as needed.

### Large static tables or schema mappings live alongside runtime logic

Move read-only lookup maps, keyword tables, or schema mappings into a dedicated sibling file named after the data (such as `rule_catalog.go`).

### Flat dispatcher or external protocol definition

When a single cohesive dispatcher or external protocol table hits a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(file_code_lines, dispatch): <reason>` (or `protocol`). For a legacy `RATCHET_REGRESSION`, split the file until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

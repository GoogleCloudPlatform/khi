# `func_statements`

## Why This Rule Exists

High statement density signals an oversized procedure juggling too many responsibilities, even when formatted compactly.

## Common Causes and How to Respond

### Sequential orchestration mixed with low-level steps

Extract each logical stage into a named helper function or receiver method so the top-level function reads as a clear sequence of domain steps.

### Repetitive per-case assignments or validation branches

Consolidate uniform branches into a declarative table (`[]struct{...}` or `map[...]...`) driven by a single loop.

### Inline builder or state-update boilerplate

Attach small cohesive methods to the target struct so state updates live next to the data they manage.

### Flat enum or protocol dispatcher

When a flat dispatcher or external protocol mapping hits a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_statements, dispatch): <reason>` (or `protocol`). For a legacy `RATCHET_REGRESSION`, refactor until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

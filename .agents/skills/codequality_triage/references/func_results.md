# `func_results`

## Why This Rule Exists

Returning many positional values makes call sites ambiguous and increases swap mistakes whenever adjacent return types match.

## Common Causes and How to Respond

### Multiple related outputs returned alongside `error`

Group the outputs into a named result struct and return `(ResultType, error)` (or `(ResultType, bool)`), updating all internal callers directly per `backward-compatibility-policy`.

### One function computes unrelated outputs

Split the function into two focused functions, each answering a single domain question cleanly.

### External interface or callback contract

When an external interface or protocol signature dictates the return count and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_results, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, reduce results until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

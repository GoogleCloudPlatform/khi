# `func_code_lines`

## Why This Rule Exists

Long functions mix high-level orchestration with low-level details, making each step harder to read, reuse, and test independently. Comments and blank lines are already excluded from the count, so keep GoDoc comments intact while refactoring.

## Common Causes and How to Respond

### Multiple sequential pipeline phases in one function

Extract each cohesive phase (input parsing, normalization, core computation, output formatting) into a named helper function or receiver method with a narrow signature.

### Large inline lookup maps, tables, or configuration literals

Promote read-only lookup maps, template slices, or constant tables to package-level `var` declarations so the function body focuses on control flow.

### Verbose inline struct assembly or formatting

Extract focused constructors (`newSummary(...)`) or formatting methods on the domain struct.

### Flat enum or protocol dispatcher

When a flat dispatcher or external protocol mapping hits a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_code_lines, dispatch): <reason>` (or `protocol`). For a legacy `RATCHET_REGRESSION`, refactor until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

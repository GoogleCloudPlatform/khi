# `func_statements`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: AST statement count `<= 40` (legacy functions above `40` enforce `after <= before`)

## What This Rule Checks

Counts AST statements in a touched Go production function. Statement counting detects dense multi-step procedures independently of line formatting.

## General Remediation Techniques

1. **Decompose sequential steps into domain transformations**: Extract each logical step into a focused function or receiver method with a clear domain verb.
2. **Replace repetitive assignments or branches with declarative tables**: Drive uniform mappings, field validations, or command registrations from a slice of structs or a map.
3. **Construct structs with composite literals**: Initialize fields directly inside a composite literal (`cfg := Config{...}`) rather than via separate post-construction field assignments.
4. **Reuse standard library helpers**: Compose `slices.Sort`, `slices.Compact`, `slices.Contains`, `maps.Copy`, and `cmp.Or` to express common operations cleanly in one statement.

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant functions to `<= 40` statements and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `dispatch` or `protocol` on `HARD_LIMIT` findings when a flat schema dispatcher or protocol contract requires more statements. Legacy `RATCHET_REGRESSION` findings always require refactoring to `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

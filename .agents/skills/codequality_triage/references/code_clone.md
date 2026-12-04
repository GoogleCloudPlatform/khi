# `code_clone`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`, runs in `qa-slow-must`)
- **Scope**: Go production functions across the repository corpus
- **Threshold / Trigger**: Contiguous duplicated normalized AST statements `<= 15` (legacy duplicates above `15` enforce `after <= before`)

## What This Rule Checks

Detects contiguous blocks of more than 15 normalized AST statements duplicated across production Go functions, including blocks that differ only in identifier names or literal values. Deduplicating shared control flow keeps bug fixes and invariants synchronized in one place.

## General Remediation Techniques

1. **Extract a parameterized helper function**: Pull the shared control flow into a cohesive helper that accepts the varying behavior as explicit parameters or a small strategy struct.
2. **Use Go generics for type-parameterized logic**: When two functions execute identical container, parsing, or sorting steps over different domain types, unify them with a generic function or type (`func collect[T any](...)`).
3. **Share a common receiver or base abstraction**: When multiple types implement parallel lifecycle or rendering steps, embed or delegate to a shared collaborator type.
4. **Update every call site directly**: Per `backward-compatibility-policy`, replace all duplicated blocks with calls to the unified helper in the same change.

## When to Retain or Escalate

- **Blocking resolution**: Extract shared logic until contiguous normalized clones are `<= 15` statements (and `after <= before` on legacy units).
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external generated-like protocol structure mandates parallel blocks. Legacy `RATCHET_REGRESSION` findings always require refactoring to `after <= before`.

## Verification

- Run `make qa-slow-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

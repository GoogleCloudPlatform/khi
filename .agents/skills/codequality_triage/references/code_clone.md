# `code_clone`

## Why This Rule Exists

Copy-pasted statement blocks drift silently when a future bug fix updates only one copy, leading to inconsistent behavior across sibling code paths.

## Common Causes and How to Respond

### Shared control flow duplicated with differing values or callbacks

Extract the repeated control flow into a parameterized helper function (or a small strategy struct) and update every call site directly per `backward-compatibility-policy`.

### Identical container, parsing, or sorting logic repeated across types

Unify the duplicated routines behind a Go generic function or type (`func collect[T any](...)`).

### Parallel lifecycle or rendering methods on sibling types

Extract a shared collaborator type and delegate the repeated steps from each sibling type.

### External protocol structure requiring parallel blocks

When an external schema or wire format genuinely requires parallel blocks and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(code_clone, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, extract shared logic until `after <= before`.

## Verification

- Run `make qa-slow-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

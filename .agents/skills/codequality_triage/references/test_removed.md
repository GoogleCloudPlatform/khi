# `test_removed`

## Why This Rule Exists

Deleting or renaming pre-existing tests can silently drop regression coverage established for past bugs and contracts on `main`.

## Common Causes and How to Respond

### Accidental deletion or gratuitous rename during refactoring

Restore the original `Test*` or `it(...)` name and add new targeted cases alongside it in place so existing regression coverage remains clearly traceable.

### Test relocated to another file in the same package

Preserve the exact Go `Test*` function name when moving it verbatim into a sibling file (such as `*_integration_test.go`) so move credit and review history stay intact.

### Production API renamed or consolidated

Adapt the existing test in place to call the updated API directly per `backward-compatibility-policy`. When an equivalent or stronger replacement test covers the renamed symbol, **Retain** the advisory and name the replacement test in review.

### Pre-existing test from `main` is genuinely obsolete

Because removing a pre-existing test or test file from `main` carries high regression risk, pause and **Ask User** for explicit approval before deleting it.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and run the package test suite (`go test -race -count=1 ./<pkg>/...` or `make test-web`).

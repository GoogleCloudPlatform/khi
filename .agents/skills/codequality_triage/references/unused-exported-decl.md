# `unused-exported-decl`

## Why This Rule Exists

Exported declarations in `pkg/` and `internal/` with zero external references inflate the public API surface and mislead future contributors into maintaining dead code.

## Common Causes and How to Respond

### Symbol is used strictly inside its own package or tests

Unexport the declaration (lowercase first letter) and update all references in the package directly.

### Leftover API from a completed refactor

Delete the obsolete declaration directly per `backward-compatibility-policy`. When removing it would also delete pre-existing unit tests from `main`, pause and ask the user first before removing those tests.

### New feature or helper is still unwired

Complete the production caller or registration wiring so the exported symbol is genuinely used in production code.

## Verification

- Run `make qa-slow-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

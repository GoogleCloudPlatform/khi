# `unused-exported-decl`

- **Category**: Blocking Convention (`MUSTFIX`, runs in `qa-slow-must` and `make lint-go`)
- **Scope**: Exported top-level `func`, `type`, `var`, and `const` declarations in `pkg/` and `internal/` (excluding `pkg/generated/` and `pkg/testutil/`)
- **Threshold / Trigger**: Every exported top-level declaration has at least one reference in the repository

## What This Rule Checks

Scans `cmd/`, `internal/`, `pkg/`, and `scripts/` to detect exported top-level Go declarations in `pkg/` and `internal/` that have zero references across production and test code. Because KHI is an integrated monorepo, unused exports signal dead code or incomplete wiring.

## General Remediation Techniques

1. **Delete genuinely dead declarations**: Remove obsolete helpers, constants, or legacy types left behind after a refactor (per `backward-compatibility-policy`).
2. **Unexport package-private symbols**: Lowercase declarations that are used only inside their own package (and move them into the unexported tier per `decl-visibility-order`).
3. **Wire missing callers**: If the symbol is a new public API intended for another package, complete the caller integration in the same change.
4. **Update tests to target the active API**: Replace references to obsolete helpers with direct calls to the current implementation.

## When to Retain or Escalate

- **Blocking resolution**: Remove, unexport, or wire every flagged declaration directly.

## Verification

- Run `go run ./scripts/codequality unused-exports --pkgs=./<pkg>/...` and `make qa-slow-must BASE=<BASE_REV> QA_LANG=go`.

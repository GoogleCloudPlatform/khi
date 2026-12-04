# `decl-visibility-order`

- **Category**: Blocking Convention (`MUSTFIX`)
- **Scope**: Go production files (`*.go`, excluding `*_test.go` and generated files)
- **Threshold / Trigger**: `0` ordering violations across `const`, `var`, `type`, and `func` declarations

## What This Rule Checks

Enforces consistent visibility and declaration ordering within each Go production file (alongside `decorder` and `funcorder` in `golangci-lint`) so public APIs always appear at the top of a file and internal helpers appear below.

## General Remediation Techniques

1. **Order top-level declaration sections as `const -> var -> type -> func`**: Place compile-time interface checks (`var _ Iface = (*Impl)(nil)`) inside the `var` section ahead of `type`.
2. **Place exported declarations ahead of unexported declarations in each section**: Keep exported `const` blocks, exported `var` specs, and exported `type` declarations above unexported ones (keeping `iota` enum blocks intact).
3. **Group functions in three tiers**:
   - Tier 0: `init()` functions.
   - Tier 1: Exported functions, constructors returning exported package types (`New*`, `new*`, `must*`), and methods on exported receiver types (`New*`/`new*` -> exported methods -> unexported methods).
   - Tier 2: Methods on unexported receiver types and unexported package-level helpers.
4. **Re-run `golangci-lint` together with `conventions`**: Verify `decorder`, `funcorder`, and `decl-visibility-order` agree cleanly after reordering.

## When to Retain or Escalate

- **Blocking resolution**: Reorder declarations to match the canonical layout directly.

## Verification

- Run `make format-go LINT_PKGS=./<pkg>` and `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

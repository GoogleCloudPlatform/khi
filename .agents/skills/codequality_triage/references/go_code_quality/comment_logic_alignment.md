# `go_code_quality/comment_logic_alignment`

## Why This Rule Exists

Stale or inaccurate GoDoc and inline comments mislead future maintainers about lock invariants, boundary behavior, and error contracts even when the underlying code is correct.

## Common Causes and How to Respond

### Refactor changed behavior, data structures, locks, or error handling without updating comments

Update or delete stale claims in the same change so every comment matches current behavior, synchronization, and return semantics accurately.

### Missing or incomplete GoDoc on an exported symbol or non-obvious helper

Add a concise comment starting with the exact symbol name and a third-person singular verb, ending with a period (`// ParseFilter parses ... .`), stating units and edge-case contracts clearly.

### Accurate comment describing a subtle invariant

Tighten wording if a reviewer could misread the claim, or **Retain** the comment and cite the enforcing line concisely in review.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `make lint-go LINT_PKGS=./<pkg>/...`.

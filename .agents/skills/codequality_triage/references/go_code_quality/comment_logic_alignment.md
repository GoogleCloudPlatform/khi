# `go_code_quality/comment_logic_alignment`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_code_quality.yaml`)
- **Scope**: Touched top-level production Go declarations (`changed_go_decls`)
- **Threshold / Trigger**: Evaluated as `stale_symbol_or_structure` or `behavior_or_invariant_mismatch`

## What This Rule Checks

Verifies that every GoDoc and inline comment on or inside a touched Go declaration matches its actual implementation—including data structures, synchronization primitives, boundary conditions, ordering guarantees, and error/fallback behavior.

## General Remediation Techniques

1. **Reconcile stale symbol and data-structure references (`stale_symbol_or_structure`)**: Update comments to reference the exact types, fields, mutexes, maps, slices, and helpers currently used by the code, or delete comments that describe removed internals.
2. **Align behavior and invariants (`behavior_or_invariant_mismatch`)**: Compare the documented guarantee against the implementation:
   - Fix the code when the comment specifies an intended contract (such as defensive copying, ordering, or lock safety) that the implementation broke.
   - Update the comment when the code reflects the intended current behavior and the comment lagged behind a refactor.
3. **Follow `.agents/rules/comment-guideline.md`**: Keep GoDoc sentences active-voice, starting with `// SymbolName <third-person verb>...` and ending with a period (`.`).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the comment accurately describes a documented package-level or caller-side invariant verified in sibling files, and clarify the wording slightly if a human reviewer could misread it.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` (when configured) and `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

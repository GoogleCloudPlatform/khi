# `ts_code_quality/comment_logic_alignment`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_code_quality.yaml`)
- **Scope**: Touched production TypeScript declarations (`changed_ts_decls` in `web/src/**/*.ts`)
- **Threshold / Trigger**: Evaluated as `stale_symbol_or_structure` or `behavior_or_invariant_mismatch`

## What This Rule Checks

Verifies that every TSDoc (`/** ... */`) and inline (`// ...`) comment on or inside a touched TypeScript declaration matches its actual TypeScript and Angular implementation—including reactivity primitives (`signal()`, `computed()`, `input()`, `output()` vs RxJS), timestamp units (`bigint` nanoseconds vs `*Ms`), nullability, `readonly` guarantees, and error/fallback behavior.

## General Remediation Techniques

1. **Update stale Angular and symbol references (`stale_symbol_or_structure`)**: Align comments with the current primitives (such as `signal()`, `input()`, `output()`, and `computed()`, replacing legacy `@Input()` or RxJS `Subject` references), active parameter names, and current helper types.
2. **Reconcile units, nullability, and invariants (`behavior_or_invariant_mismatch`)**:
   - Fix the implementation when the TSDoc specifies an intended contract (such as `bigint` nanosecond timestamps or immutable output) that the code diverged from.
   - Update the TSDoc or inline comment when the code implements the intended behavior and the comment is outdated.
3. **Follow `.agents/rules/comment-guideline.md`**: Keep TSDoc summaries concise, active-voice, starting with a third-person singular verb and ending with a period (`.`).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the comment accurately describes a verified contract enforced by callers or Angular bindings, refining wording slightly if clarity helps reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_code_quality` (when configured) and `make lint-web`.

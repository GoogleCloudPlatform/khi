# `ts_code_quality/identifier_naming`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_code_quality.yaml`)
- **Scope**: Touched production TypeScript functions and class methods (`changed_ts_funcs` in `web/src/**/*.ts`)
- **Threshold / Trigger**: Evaluated as `cryptic_or_too_short` or `misleading_for_actual_usage`

## What This Rule Checks

Verifies that TypeScript function, method, parameter, and local variable names clearly communicate their domain role, units, boolean polarity, mutability, and side effects (while honoring standard narrow idioms `i`/`j` in tiny loops, `el`/`ev` in one-line DOM callbacks, and `x`/`y`/`w`/`h` in 2D canvas geometry).

## General Remediation Techniques

1. **Replace cryptic placeholders with domain-descriptive names (`cryptic_or_too_short`)**: Rename opaque identifiers (`d`, `m`, `tmp`, `val`, `data`, `res`, `proc`, `handle`, `cb`) to concrete domain terms matching their role (for example, `timelineRangeNs`, `selectedRevision`, `onRangeSelected`).
2. **Align units, polarity, and mutability (`misleading_for_actual_usage`)**:
   - Keep `bigint` nanosecond timestamps suffixed cleanly or unit-accurate (`timestampNs` or `timestamp`), and use `*Ms` strictly for millisecond numbers.
   - Use pure predicates/getters (`isVisible`, `getRange`) for side-effect-free queries and explicit action verbs (`applyFilter`, `resetSelection`) for state-mutating methods.
   - Follow `.agents/rules/ts-coding-rule.md` naming conventions (prefix private fields with `_` strictly when a matching getter/setter exists, and name interfaces directly after their domain noun such as `TimelineRange`).
3. **Update every internal reference directly**: Per `backward-compatibility-policy`, rename internal methods and parameters across all callers and templates in the same change.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain standard narrow idioms (`i`/`j`, `el`/`ev`, `x`/`y`/`w`/`h`) or external browser/library callback parameter signatures mandated by upstream types.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_code_quality`, `make lint-web`, and `make test-web`.

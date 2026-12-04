# `go_code_quality/identifier_naming`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_code_quality.yaml`)
- **Scope**: Touched Go production functions and methods (`changed_go_funcs`)
- **Threshold / Trigger**: Evaluated as `cryptic_or_too_short` or `misleading_for_actual_usage`

## What This Rule Checks

Verifies that Go function, method, parameter, and local variable names clearly express their domain role, units, boolean polarity, mutability, and side effects (while honoring standard narrow Go idioms such as `ctx`, `err`, concise receivers, `r`/`w`, and short loop indices `i`/`j`).

## General Remediation Techniques

1. **Replace opaque placeholders with domain nouns and verbs (`cryptic_or_too_short`)**: Rename generic names (`d`, `m`, `x`, `tmp`, `val`, `data`, `res`, `proc`, `doWork`, `handle`) to descriptive identifiers matching their exact domain role (for example, `pruneExpiredEntries`, `entriesByKey`, `parsedHeader`).
2. **Match units, polarity, and side effects accurately (`misleading_for_actual_usage`)**:
   - Include exact units on numeric parameters and variables (`timeoutMillis`, `elapsedNanos`, `maxBytes`).
   - Use pure verbs for read-only queries (`isEligible`, `findEntry`) and mutating verbs for state-changing functions (`pruneExpired`, `normalizeInPlace`).
   - Align pipeline-stage prefixes (`rawLogs` vs `filteredLogs`) with the actual data held at that step.
3. **Update all internal references in one pass**: Per `backward-compatibility-policy`, rename internal functions and parameters directly across all call sites and tests.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain standard narrow Go idioms (`ctx`, `err`, `r`/`w`, short receivers, tiny loop indices) or external protocol/interface field names fixed by an external contract.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `go test -race -count=1 ./<pkg>/...`.

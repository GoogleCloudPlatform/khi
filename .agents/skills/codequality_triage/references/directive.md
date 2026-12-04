# `directive`

- **Category**: Blocking Directive Validation (`MUSTFIX`)
- **Scope**: Go and TypeScript source files containing `CODEQUALITY_ALLOW` comments
- **Threshold / Trigger**: `0` malformed, disallowed, or unused `CODEQUALITY_ALLOW` directives

## What This Rule Checks

Validates syntax, rule ID, justification category, mutant operator filters, reason length (`>= 8` characters), and actual usage for every `CODEQUALITY_ALLOW(...)` comment in evaluated files.

## General Remediation Techniques

1. **Remove unused or unnecessary directives**: Delete `CODEQUALITY_ALLOW` comments whose target passes cleanly on its own, targets an advisory finding, or sits on a legacy `RATCHET_REGRESSION` (ratchet regressions require structural refactoring to `after <= before`).
2. **Fix the root cause when the rule disallows suppression**: Rules with zero allowed categories (`catchall_filename`, `multiline_string_escape`, `defer_unlock_before_lock`, `aaa_phase_comment`, `test_redundancy`) and invariant/unreachable/defensive categories require a direct code or test resolution (or retaining an advisory cleanly).
3. **Use the exact valid syntax when a blocking `HARD_LIMIT` exception is justified**: Format the directive immediately above the target declaration or statement using an allowed category for that rule (`dispatch`, `protocol`, `equivalent`, `perf`, `observability`, or `external`) and a clear reason of at least 8 characters:

   ```go
   // CODEQUALITY_ALLOW(func_cognitive, dispatch): flat opcode switch matching the v6 binary protocol.
   ```

4. **Scope mutant operator filters strictly on `func_surviving_mutants`**: Append valid operator codes (`ROR`, `LCR`, `BCR`, `AOR`, `UOI`, `BLR`, `SBR`) only when targeting `func_surviving_mutants`.

## When to Retain or Escalate

- **Blocking resolution**: Repair or remove every invalid or unused directive before pushing.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV>` and confirm zero directive errors remain.

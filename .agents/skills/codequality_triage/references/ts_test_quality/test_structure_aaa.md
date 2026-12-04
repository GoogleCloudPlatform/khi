# `ts_test_quality/test_structure_aaa`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_test_quality.yaml`)
- **Scope**: Touched TypeScript Jasmine spec blocks (`changed_ts_specs` in `web/src/**/*.spec.ts`)
- **Threshold / Trigger**: Evaluated as `interleaved_multiple_behaviors` or `blurred_phases_or_test_logic`

## What This Rule Checks

Verifies that every touched `it(...)` spec follows a single linear Arrange -> Act -> Assert sequence separated by blank lines with literal expected values (initial `fixture.detectChanges()` in Arrange to mount a component counts as setup).

## General Remediation Techniques

1. **Split interleaved `Act -> expect` sequences (`interleaved_multiple_behaviors`)**: Give each independent behavior its own `it(...)` spec so each failure identifies one exact contract:

   ```ts
   // Clears all stored entries so size returns zero.
   it('empties the store when clear is called', () => {
     const store = new EntryStore();
     store.add('k', 'v');

     store.clear();

     expect(store.size()).toBe(0);
   });
   ```

2. **Use blank lines and literal expectations (`blurred_phases_or_test_logic`)**:
   - Keep initial setup (`fixture.detectChanges()`) in Arrange, invoke the single behavior under test in Act, and place all `expect(...)` checks in Assert after a blank line.
   - Replace dynamic expected-value `if`/`for` loops inside `it(...)` with explicit literal expectations per spec (or a declarative `for (const tc of testCases) { it(tc.name, ...) }` loop generating one spec per case).
   - Separate Arrange, Act, and Assert with blank lines (removing standalone `// Arrange`, `// Act`, or `// Assert` phase labels).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a single cohesive UI interaction sequence inherently requires an intermediate DOM mount check before triggering the tested transition, documenting that setup step briefly if helpful.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_test_quality` and `make test-web`.

# `ts_test_quality/spec_explanation`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_test_quality.yaml`)
- **Scope**: Touched TypeScript Jasmine spec blocks (`changed_ts_specs` in `web/src/**/*.spec.ts`)
- **Threshold / Trigger**: Evaluated as `missing_explanation_comment` or `logic_or_setup_mismatch`

## What This Rule Checks

Verifies that every touched Jasmine `it(...)` spec has a concise preceding `// ... .` explanation comment stating its scenario/preconditions and expected behavior, and that the spec setup, trigger, and `expect(...)` assertions genuinely verify that exact behavior.

## General Remediation Techniques

1. **Add a concise preceding `// ... .` comment above `it(...)` (`missing_explanation_comment`)**: State the concrete input/precondition and observable expectation in one sentence ending with a period:

   ```ts
   // Emits the dragged time range once when the pointer drag completes on the ruler.
   it('emits selected time range on pointer up', () => {
     const emittedRanges: TimeRangeNs[] = [];
     component.timeRangeSelected.subscribe((range) => emittedRanges.push(range));

     triggerRangeDrag(fixture, 100, 200);

     expect(emittedRanges).toEqual([{ startNs: 100n, endNs: 200n }]);
   });
   ```

2. **Align spec setup, trigger, and assertions with the comment (`logic_or_setup_mismatch`)**:
   - Strengthen inputs or `expect(...)` checks when the spec could pass coincidentally while skipping the claimed behavior.
   - Update the preceding comment when the spec logic is right and the comment described an outdated scenario.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the comment and assertions accurately verify the scenario via a shared spec helper, tightening wording if it improves clarity for human reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_test_quality` and `make test-web`.

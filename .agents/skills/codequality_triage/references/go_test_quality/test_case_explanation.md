# `go_test_quality/test_case_explanation`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_test_quality.yaml`)
- **Scope**: Touched Go table-driven test cases and standalone `Test*` functions (`changed_go_test_cases`)
- **Threshold / Trigger**: Evaluated as `missing_explanation_comment` or `logic_or_setup_mismatch`

## What This Rule Checks

Verifies that every touched Go test case carries a concise preceding `// ... .` explanation comment stating the input scenario/preconditions and expected outcome, and that the case's inputs, invocation, and assertions genuinely verify that exact described behavior.

## General Remediation Techniques

1. **Add a clear preceding sentence ending with a period (`missing_explanation_comment`)**: Place a concise `// ... .` comment immediately above the table element `{ ... }` (or `// TestXxx ... .` above a standalone `Test*`) describing both the scenario and expected result:

   ```go
   // Parses a valid start-end range and emits one range event.
   {
     name:      "valid range",
     input:     "10..20",
     want:      Range{Start: 10, End: 20},
     wantCount: 1,
   },
   ```

2. **Align setup, inputs, and assertions with the described scenario (`logic_or_setup_mismatch`)**:
   - Update inputs or assertions when the test currently passes coincidentally (for example, asserting only `err == nil` when the comment claims a specific transformed value or boundary check).
   - Rewrite the comment when the test logic is right and the comment misstated the tested condition.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the existing comment and assertions accurately verify the scenario (for example, via a helper called in the same `t.Run` body); tighten wording if it helps human readers verify alignment at a glance.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

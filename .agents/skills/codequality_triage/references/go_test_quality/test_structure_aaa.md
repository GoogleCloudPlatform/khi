# `go_test_quality/test_structure_aaa`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_test_quality.yaml`)
- **Scope**: Touched Go unit test functions (`changed_go_test_funcs`)
- **Threshold / Trigger**: Evaluated as `interleaved_multiple_behaviors` or `blurred_phases_or_test_logic`

## What This Rule Checks

Verifies that each touched Go test or `t.Run` subtest follows a clean, single linear Arrange -> Act -> Assert flow separated by blank lines, with explicit literal expected values.

## General Remediation Techniques

1. **Split interleaved `Act -> Assert` sequences (`interleaved_multiple_behaviors`)**: Separate independent behaviors into distinct table-driven cases or dedicated `Test*` functions so each case exercises one behavior cleanly:

   ```go
   cache := NewCache()
   cache.Add("k", "v")

   cache.Clear()

   if got := cache.Len(); got != 0 {
     t.Errorf("Len() = %d, want 0", got)
   }
   ```

2. **Make phases linear and expectations literal (`blurred_phases_or_test_logic`)**:
   - Use `t.Fatal`/`t.Fatalf` strictly for setup preconditions in Arrange, invoke the unit under test in Act, and place behavioral assertions in Assert after a blank line.
   - Declare literal `want` values in `testCases` directly (removing dynamic `if`/`else` or `for` expected-value calculations inside `t.Run`).
   - Separate the three phases with blank lines (removing any standalone `// Arrange`, `// Act`, or `// Assert` phase-label comments).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a multi-step stateful lifecycle test (such as `Start -> Work -> Stop -> Restart`) inherently tests one cohesive state-transition sequence and each intermediate `t.Fatalf` gates a required precondition for the final assertion.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

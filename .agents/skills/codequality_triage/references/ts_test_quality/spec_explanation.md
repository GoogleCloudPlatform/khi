# `ts_test_quality/spec_explanation`

## Why This Rule Exists

A brief scenario comment above each `it(...)` spec clarifies the expected UI or model behavior, and matching `expect(...)` checks ensure the spec catches regressions instead of passing superficially.

## Common Causes and How to Respond

### Missing or generic comment above an `it(...)` block

Place a concise `// ... .` comment immediately above `it(...)` stating the preconditions and expected outcome.

### Commented behavior is unverified by setup or `expect(...)`

Tighten the fixture setup, user interaction trigger, or `expect(...)` assertions so the spec genuinely fails if the described behavior breaks, or update the comment to match the exact verified behavior.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

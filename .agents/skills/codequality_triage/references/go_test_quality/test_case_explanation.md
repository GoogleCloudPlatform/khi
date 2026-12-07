# `go_test_quality/test_case_explanation`

## Why This Rule Exists

A brief scenario comment above each test function and table case tells readers what contract is under test, and matching assertions ensure the test fails when that contract breaks rather than passing coincidentally.

## Common Causes and How to Respond

### Missing or vague comment above a `Test*` function or table case `{ ... }`

Add a concise `// ... .` comment directly above the `Test*` function and immediately above each table case `{ ... }` stating the preconditions and expected outcome.

### Commented scenario is unverified by setup or assertions

Strengthen the inputs or assertions so the test genuinely verifies every claim in its comment (failing if that behavior regresses), or revise the comment to describe the exact verified contract accurately.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

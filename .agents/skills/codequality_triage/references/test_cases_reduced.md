# `test_cases_reduced`

## Why This Rule Exists

Shrinking the number of table rows, subtests, or Jasmine specs in an existing test can quietly drop boundary vectors that guard against regressions.

## Common Causes and How to Respond

### Boundary or edge cases dropped accidentally while refactoring

Restore every dropped input vector and assertion so all pre-existing scenarios stay verified.

### Cases consolidated into a broader table or parameterized suite

Confirm that every previous input vector and edge assertion remains exercised in the consolidated test, then **Retain** the advisory with a one-sentence note mapping the old cases to the consolidated suite.

### Pre-existing cases from `main` belong to a retired behavior

Because deleting pre-existing test cases from `main` carries high regression risk, pause and **Ask User** for explicit approval before removing them.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and `go test -race -count=1 ./<pkg>/...` (or `make test-web`).

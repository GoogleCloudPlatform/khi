# `go_test_quality/test_identifier_naming`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_test_quality.yaml`)
- **Scope**: Touched Go unit test functions (`changed_go_test_funcs`)
- **Threshold / Trigger**: Evaluated as `vague_or_cryptic_name` or `misleading_name`

## What This Rule Checks

Verifies that Go test function names, table struct fields, local variables, and test helpers clearly communicate the tested scenario and match their actual data or behavior (while honoring standard Go test idioms `t`, `tc`, `got`, `want`, `wantErr`, `diff`, `err`, `ctx`).

## General Remediation Techniques

1. **Use self-explanatory test and variable names (`vague_or_cryptic_name`)**: Rename generic placeholders (`Test1`, `case1`, `x`, `tmp`, `fn`, `data`) to descriptive names expressing the scenario or role (for example, `TestParseRange_InvalidBounds`, `malformedManifest`, `recordedEvents`).
2. **Match names strictly to actual test values and behavior (`misleading_name`)**: Ensure fixture names match payload validity (`malformedYAML` for broken YAML, `wantOutput` for success payloads, `recordingStore` for mutating fakes).
3. **Preserve pre-existing `Test*` names from `main`**: Keep existing passing `Test*` entry names unchanged during surgical edits so `test_removed` stays quiet, and focus naming improvements on newly added tests and local variables.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain standard Go test idioms (`t`, `tc`, `got`, `want`, `wantErr`, `diff`, `err`, `ctx`) and pre-existing `Test*` names from `main` kept intentionally for surgical diff minimality.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

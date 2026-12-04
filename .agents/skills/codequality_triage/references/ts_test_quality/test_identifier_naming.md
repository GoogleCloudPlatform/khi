# `ts_test_quality/test_identifier_naming`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_test_quality.yaml`)
- **Scope**: Touched TypeScript Jasmine spec blocks (`changed_ts_specs` in `web/src/**/*.spec.ts`)
- **Threshold / Trigger**: Evaluated as `vague_or_cryptic_name` or `misleading_name`

## What This Rule Checks

Verifies that Jasmine spec titles, local variables, fixture helpers, and `jasmine.createSpy` names clearly express their purpose and match their actual test data or behavior (while honoring standard idioms `fixture`, `component`, `harness`, `loader`, `spy`, `got`, `want`, `err`, `el`, `ev`, and `i`/`j`).

## General Remediation Techniques

1. **Choose descriptive spec titles, variables, and spy names (`vague_or_cryptic_name`)**: Replace vague titles or identifiers (`it('works')`, `jasmine.createSpy('fn')`, `d`, `tmp`, `val`) with concrete behavior-focused names (`it('clamps zoom scale to configured maximum')`, `jasmine.createSpy('onSelectionChange')`, `clampedScale`).
2. **Match names strictly to actual payload values and units (`misleading_name`)**: Align variable and title names with actual inputs and units (`malformedJson` for broken JSON, `timestampNs` for `bigint` nanoseconds, `errorStatus` for failing responses).
3. **Preserve pre-existing `it(...)` titles from `main`**: Keep existing passing spec titles intact during surgical edits so `test_removed` stays quiet, focusing naming polish on newly added specs and local variables.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain standard Angular/Jasmine idioms (`fixture`, `component`, `harness`, `loader`, `spy`, `got`, `want`, `err`, `el`, `ev`, `i`/`j`) and pre-existing `it(...)` titles kept unchanged for surgical diffs.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_test_quality`, `make lint-web`, and `make test-web`.

# `go_test_quality/test_identifier_naming`

## Why This Rule Exists

Generic test names (`Test1`, `TestFoo`, `tc1`, `v`, `res`) obscure what contract broke in CI logs and force readers to trace the test body just to understand the intent.

## Common Causes and How to Respond

### Generic `Test*` function or subtest names

Name functions `Test<Subject><Behavior>` and write descriptive subtest `name` strings so failure output identifies the broken contract immediately.

### Opaque table fields, local variables, or helper names

Use KHI's clear table idioms (`input`, `want`, `got`, `wantErr`) and domain-descriptive helper names (`newSampleTimeline`, `assertSnapshotEqual`).

### Standard short Go testing idioms

Standard short names (`t`, `b`, `tc`, `got`, `want`, `err`, loop `i`) are idiomatic; **Retain** cleanly if flagged on narrow local idioms.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

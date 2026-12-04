# `go_test_quality/want_and_assertions`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_test_quality.yaml`)
- **Scope**: Touched Go unit test functions (`changed_go_test_funcs`)
- **Threshold / Trigger**: Evaluated as `split_struct_want` or `inappropriate_diff_or_equality`

## What This Rule Checks

Verifies that Go table-driven tests declare a single whole-struct `want ReturnType` compared with `cmp.Diff(tc.want, got)` for structured outputs, and compare single scalars directly with `==`/`!=`.

## General Remediation Techniques

1. **Consolidate field-by-field `want*` fields into one whole-struct `want` (`split_struct_want`)**: Declare `want ReturnType` in `testCases` and verify it with `cmp.Diff(tc.want, got)` (keeping separate `want*` fields for independent side effects, error expectations such as `wantErr`, or staged setup checks):

   ```go
   testCases := []struct {
     name      string
     input     string
     want      Range
     wantCount int
   }{...}

   if diff := cmp.Diff(tc.want, got); diff != "" {
     t.Errorf("ParseRange() mismatch (-want +got):\n%s", diff)
   }
   if count != tc.wantCount {
     t.Errorf("count = %d, want %d", count, tc.wantCount)
   }
   ```

2. **Match comparison primitives to value types (`inappropriate_diff_or_equality`)**:
   - Compare single scalars (`int`, `bool`, `float64`, single-line `string`, enums) directly with `==` or `!=`.
   - Compare structs, slices, maps, and multiline strings with `cmp.Diff(tc.want, got)` (replacing `reflect.DeepEqual` or manual element-by-element loops).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain separate `want*` fields when asserting independent side effects (such as recorded calls plus return error) or partial dynamic outputs where constructing a whole struct with nondeterministic timestamps/pointers requires custom `cmp.Option` matchers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

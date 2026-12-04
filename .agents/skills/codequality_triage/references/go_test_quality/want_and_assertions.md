# `go_test_quality/want_and_assertions`

## Why This Rule Exists

Splitting a returned struct into many `wantField*` columns, deriving expected values from inputs inside `t.Run`, or using `reflect.DeepEqual` makes test tables noisy and failure diffs harder to read.

## Common Causes and How to Respond

### Returned struct split into field-by-field `want*` table fields

Declare a single literal `want ReturnType` struct in `testCases` and compare with `cmp.Diff(tc.want, got)` so every field is checked in one readable diff.

### `want` computed dynamically from inputs inside `t.Run`

Replace computed expectations with explicit literal `want` values in `testCases` so test expectations stay independent of production logic.

### `reflect.DeepEqual` used or mismatched comparison helper

Use `cmp.Diff(tc.want, got)` for structs, slices, maps, and multiline strings, and use `==`/`!=` (`t.Errorf("got %v, want %v", got, tc.want)`) for single scalars.

### Independent side effects alongside a primary return value

Keep separate `want*` fields strictly for genuinely independent side effects (such as `wantEventCount`, `wantRequests`, or `wantErr`), guarding optional slice or map assertions before `cmp.Diff` (for example, `if tc.wantRequests != nil { ... }`), and **Retain** the advisory with a short note when flagged.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

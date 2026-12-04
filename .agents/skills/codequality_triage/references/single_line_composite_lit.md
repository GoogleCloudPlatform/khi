# `single_line_composite_lit`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go production (`*.go`) and test (`*_test.go`) files, skipping `testdata/` and generated files
- **Threshold / Trigger**: Single-line `*ast.CompositeLit` with `>= 3` elements on a trimmed line longer than `180` runes exceeding the per-function (or package-level `<file>`) base count

## What This Rule Checks

Detects newly added wide single-line struct, slice, array, or map literals packing 3 or more elements onto a line exceeding 180 characters. Multi-line literals keep field names, values, and diffs easy to scan during review.

## General Remediation Techniques

1. **Format composite literals with one field or element per line**: Break struct, slice, and map literals across lines with trailing commas so `gofmt` aligns fields cleanly:

   ```go
   entry := record{
     first:  "alpha",
     second: "beta",
     third:  "gamma",
   }
   ```

2. **Extract repeated fixture data into named variables or helper builders**: When a table test repeats wide nested struct literals across many cases, construct shared sub-structs with a small domain helper or package fixture variable so each test case highlights only the differing fields.
3. **Keep short 1-2 element literals inline**: Compact literals such as `[]string{"a", "b"}` stay concise inline while wide multi-field literals benefit from multi-line layout.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a domain table or protocol matrix intentionally aligns compact single-line rows for column-wise visual comparison and splitting lines would obscure tabular structure, noting that layout rationale briefly.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

# `multiline_string_escape`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production and test files (`*.go`, `*_test.go`)
- **Threshold / Trigger**: `0` non-format double-quoted string literals with embedded middle `\n` escapes (legacy files enforce `after <= before`)

## What This Rule Checks

Detects double-quoted Go string literals containing embedded `\n` line breaks outside format-string arguments (`Sprintf`, `Errorf`, `Fatalf`, `Fprintf`, `Logf`, etc.) and outside strings requiring escapes such as backquotes, `\r`, `\x1b`, or `\x00`.

## General Remediation Techniques

1. **Convert to a raw backquote literal**: Replace `"line1\nline2\n"` with a multi-line raw string literal preserving visual line breaks:

   ```go
   want := `line1
   line2
   `
   ```

2. **Use `strings.Join` when exact indentation matters**: For indented YAML or code fixtures where leading tabs or spaces are significant, build the string with `strings.Join([]string{"line1", "line2"}, "\n")` or a `testdata/` fixture file.
3. **Combine raw literals when content includes a backquote**: Concatenate raw segments with a small quoted backquote (`"``"`) only when the content literally contains backquotes (literals containing backquotes are already excluded from this rule).

## When to Retain or Escalate

- **Blocking resolution**: Convert every flagged literal to a raw backquote literal or clean multi-line helper; this rule accepts zero suppression directives.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -count=1 ./<pkg>/...`.

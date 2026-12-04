# `file_code_lines`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production files (`*.go`, excluding `*_test.go`)
- **Threshold / Trigger**: Non-blank, non-comment, non-import code lines `<= 450` (legacy files above `450` enforce `after <= before`)

## What This Rule Checks

Counts substantive code lines in a touched Go production file while already excluding comments, blank lines, and import blocks. Keeping files under 450 code lines keeps package navigation crisp and responsibilities cohesive.

## General Remediation Techniques

1. **Split by domain responsibility within the same package**: Move cohesive groups of types and their methods into sibling files named after their specific domain concept or pipeline stage (for example, `parser.go`, `validator.go`, `renderer.go`).
2. **Pair new test files with the split production files**: Keep unit tests aligned with their matching production file (`<domain>.go` -> `<domain>_test.go`) while preserving existing passing tests.
3. **Keep GoDoc and comments intact**: Comments are already excluded from the line count; retain full GoDoc comments and clear formatting across the split files.
4. **Add Apache-2.0 license headers to newly created files**: Run `make add-licenses` (or `make pre-commit`) after creating sibling Go files.

## When to Retain or Escalate

- **Blocking resolution**: Split compliant files to `<= 450` code lines and legacy files to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `dispatch` or `protocol` on `HARD_LIMIT` findings when an indivisible generated-like table or protocol mapping must remain in one file. Legacy `RATCHET_REGRESSION` findings always require `after <= before`.

## Verification

- Run `make pre-commit` and `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

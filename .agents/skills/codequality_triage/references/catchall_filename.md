# `catchall_filename`

- **Category**: Blocking AST (`MUSTFIX`)
- **Scope**: Go production and test files
- **Threshold / Trigger**: `0` catch-all filenames (`util(s).go`, `helper(s).go`, `common.go`, `misc.go`, `shared.go`, `*_util(s).go`, `*_helper(s).go`, `*_misc.go`, and matching `*_test.go`)

## What This Rule Checks

Detects generic catch-all Go filenames that accumulate unrelated functions over time and obscure package organization.

## General Remediation Techniques

1. **Rename the file after its domain concept or pipeline stage**: Choose a specific, concrete noun describing what the file implements (for example, `path_normalize.go`, `retry_policy.go`, `manifest_diff.go`, `fixture_builder_test.go`).
2. **Split mixed responsibilities into distinct domain files**: If the catch-all file holds unrelated helpers, place each group into the domain file that owns it or into a dedicated domain-named file.
3. **Rename the matching test file together**: Keep `<domain>.go` and `<domain>_test.go` paired cleanly.

## When to Retain or Escalate

- **Blocking resolution**: Rename every newly introduced catch-all file directly; this rule accepts zero suppression directives.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test ./<pkg>/...`.

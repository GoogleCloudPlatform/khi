# `orphan_test_file`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Newly added Go `*_test.go` files
- **Threshold / Trigger**: New `<name>_test.go` file lacking a sibling `<name>.go` file (excludes `interface_test.go`, `*_integration_test.go`, `*_script_test.go`, and `*_contract_test.go`)

## What This Rule Checks

Detects newly created Go test files that lack a matching companion production file (`A.go` -> `A_test.go`). Pairing each test file with its production file keeps tests easy to discover and aligned with package structure.

## General Remediation Techniques

1. **Place unit tests in the companion `<A>_test.go` file**: Merge unit tests for `A.go` directly into `A_test.go` (KHI imposes zero file line-count limit on `*_test.go`).
2. **Use the matching standard suffix for cross-cutting suites**:
   - Use `interface_test.go` for shared interface conformance suites across multiple implementations.
   - Use `*_integration_test.go` for multi-component integration suites.
   - Use `*_contract_test.go` for cross-package API or CLI contract suites.
   - Use `*_script_test.go` for shell/build script verification suites.
3. **Create the matching `<name>.go` file when splitting production code**: If the new tests belong to a newly extracted production domain file, keep both `<domain>.go` and `<domain>_test.go` paired under the same stem.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the standalone test file intentionally exercises a package-wide concern that fits a recognized suite role (consider renaming to one of the standard suffixes above so intent is self-documenting).

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

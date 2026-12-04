# `orphan_test_file`

## Why This Rule Exists

Pairing `A.go` with `A_test.go` lets anyone locate a file's tests immediately. Scenario-named test files scatter coverage across unexpected filenames and make gaps harder to spot.

## Common Causes and How to Respond

### New unit tests placed in a scenario-named file (such as `edge_cases_test.go`)

Merge the tests into the matching `<target>_test.go` file corresponding to the production file under test.

### Cross-file integration, contract, interface, or script test suite

Name the file using KHI's recognized cross-file conventions (`*_integration_test.go`, `*_contract_test.go`, `interface_test.go`, or `*_script_test.go`).

### Dedicated package-wide test suite outside those suffixes

When the suite genuinely spans multiple files and none of the standard suffixes fit, **Retain** the filename and state its package-wide scope briefly in review.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

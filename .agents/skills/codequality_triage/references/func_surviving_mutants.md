# `func_surviving_mutants`

- **Category**: Dynamic Advisory (`ADVISORY`, runs in `qa-slow-advisory`)
- **Scope**: Touched Go production functions and touched TypeScript production files
- **Threshold / Trigger**: Active AST mutants in touched production units whose test runs all passed

## What This Rule Checks

Mutates expressions and statements inside touched Go and TypeScript functions across seven operator families (`ROR`, `LCR`, `BCR`, `AOR`, `UOI`, `BLR`, `SBR`) and reports mutations that survived all unit test runs. Surviving mutants pinpoint weak assertions, missing boundary inputs, or redundant branches.

## General Remediation Techniques

1. **Match the fix to the surviving mutant operator**:
   - **`ROR` (boundary/comparison, e.g., `<` -> `<=`, `==` -> `!=`)**: Add an exact boundary test case (such as `len == limit`, `0`, or equal timestamps) so off-by-one shifts fail.
   - **`LCR` (logical `&&` / `||`)**: Add test inputs where the left operand and right operand evaluate to opposite truth values (`true/false` and `false/true`).
   - **`BCR` (branch forced `true`/`false`) & `UOI` (`!x` -> `x`)**: Add cases exercising both the taken and fall-through branch with distinct observable outputs.
   - **`AOR` (arithmetic/concatenation, e.g., `+` -> `-`)**: Choose non-identity inputs (values other than `0`, `1`, or empty strings) and assert the exact computed result.
   - **`BLR` (`return true` <-> `return false`)**: Assert the exact boolean return value directly for both outcomes.
   - **`SBR` (statement or side-effect skipped, e.g., `=`, `+=`, `++`)**: Upgrade assertions to check whole structs with `cmp.Diff(tc.want, got)` (Go) or `expect(got).toEqual(want)` (TypeScript) and assert observable side effects (counters, recorded calls, mutated fields).
2. **Delete genuinely dead or speculative code**: If a mutant survives because a newly added guard is redundant by construction and outside the documented contract, remove the redundant branch.
3. **Go — isolate I/O with a single-argument `*With(deps)` seam**: Inject deterministic fakes so error and retry branches kill mutants reliably.
4. **TypeScript — assert real DOM/ViewModel outputs**: Verify full computed objects, emitted arrays, or rendered DOM states in `*.spec.ts`.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Leave surviving mutants untouched when they are mathematically equivalent mutants, legitimate pre-existing boundary/lookup guards (`n == 0`, `res != nil`), slice/map capacity pre-allocations (`make(..., 0, cap)`), GC zeroing, sealed-interface guards, logging/telemetry paths, or OS/platform-only boundaries. Summarize each retained survivor briefly for reviewers.

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go CODEQUALITY_MAX=0`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts CODEQUALITY_MAX=0`.

# `func_surviving_mutants`

## Why This Rule Exists

A surviving mutant shows that changing an operator, condition, or side effect in modified code left all unit tests passing, exposing weak assertions, missing boundary inputs, or redundant logic.

## Common Causes and How to Respond

### Weak or partial output assertions (`SBR`, `BLR`)

Upgrade partial checks (`err == nil`, single-field checks, `toBeTruthy()`) to assert full return values with `cmp.Diff(tc.want, got)` (Go) or `expect(got).toEqual(want)` (TypeScript), exact boolean outcomes, and observable side effects (counters, recorded calls, mutated fields).

### Missing boundary or branch-combination test inputs (`ROR`, `LCR`, `BCR`, `UOI`, `AOR`)

Match the test case to the surviving operator:

- **`ROR`** (`<` vs `<=`, `==` vs `!=`): Add an exact boundary input (`len == limit`, `0`, equal timestamps).
- **`LCR`** (`&&` / `||`): Include inputs where left and right operands differ (`true/false` and `false/true`).
- **`BCR` / `UOI`**: Exercise both taken and fall-through branches with distinct observable outputs.
- **`AOR`** (`+`, `-`, `*`, `/`): Use non-identity values (values other than `0`, `1`, or `""`) and assert the exact computed result.

### Hard-to-reach external boundary

Isolate external I/O behind a single-argument `*With(deps)` seam (Go) or verify rendered DOM/ViewModel state (TypeScript) so deterministic tests kill error-path mutants.

### Newly added redundant branch

Delete speculative branches introduced in the current edit that are already guaranteed by construction.

### Equivalent mutant, pre-existing safety guard, or non-functional path

When a survivor is mathematically equivalent, sits on a legitimate pre-existing boundary/lookup guard (`n == 0`, `res != nil`), slice/map capacity pre-allocation (`make(..., 0, cap)`), GC zeroing, sealed-interface guard, logging/telemetry line, or platform-only boundary, **Retain** it unchanged instead of removing safety guards or poking private internals, and summarize the invariant concisely for reviewers.

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go CODEQUALITY_MAX=0`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts CODEQUALITY_MAX=0`.

# `func_uncovered_lines`

## Why This Rule Exists

Unexecuted lines in modified code point either to untested contract behavior where regressions slip through or to dead branches left behind during edits. Full 100% coverage is unnecessary — the goal is ensuring real domain behavior is verified.

## Common Causes and How to Respond

### Missing behavioral or edge-case test

Add focused table-driven `t.Run` cases (Go) or `it(...)` specs (TypeScript) exercising the uncovered branch through the public or package API, asserting concrete outputs with `cmp.Diff` or `toEqual`.

### Hard-to-reach external boundary (OS, filesystem, network, subprocess, or DOM)

- **Go**: Extract a single-argument unexported `*With(deps)` seam (such as `runWith(deps)`) so unit tests inject deterministic fakes for error and edge paths cleanly.
- **TypeScript**: Exercise real DOM/layout behavior directly in Karma `*.spec.ts`, or move pure calculation logic into standalone helpers (`*calculator.ts` / `*.viewmodel.ts`) tested directly.

### Speculative or provably unreachable branch

When a newly added branch is unreachable by construction (for example, a speculative internal `nil` fallback outside the documented contract), delete the dead branch directly.

### Legitimate pre-existing safety guard, capacity pre-allocation, or platform-only branch

When the uncovered line is a pre-existing boundary/lookup guard (`n == 0`, `res != nil`), slice/map capacity pre-allocation (`make(..., 0, cap)`), GC zeroing, sealed-interface guard, or OS-specific boundary, **Retain** the code unchanged instead of deleting safety code or adding brittle white-box hacks, and record a one-sentence invariant note for reviewers.

### Logic-free static declaration or registration getter

When covering an unexecuted line (such as a single-line getter returning a hardcoded literal, a static slice/map literal, or an unconditional registration list with no branching, loops, or transformation) would require writing a mirror test that merely repeats the same values or list, **do not write a mirror test solely to raise coverage**. Leave the line uncovered and **Retain** the advisory with a one-sentence note pointing to the logic-free declaration (see `go_test_quality/mirror_tests` / `ts_test_quality/mirror_tests`).

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts` (with `USE_CONTAINER=true` when Chrome lives inside the builder container) and `make test-web`.

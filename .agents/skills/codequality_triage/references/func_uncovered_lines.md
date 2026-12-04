# `func_uncovered_lines`

- **Category**: Dynamic Advisory (`ADVISORY`, runs in `qa-slow-advisory`)
- **Scope**: Touched Go production functions and touched TypeScript production files
- **Threshold / Trigger**: Substantive executable lines in touched units that were unexecuted during unit tests (boilerplate error guards are already excluded)

## What This Rule Checks

Reports contiguous spans of substantive executable lines inside modified Go or TypeScript production units that remained unexecuted during unit tests. The signal highlights missing contract tests or genuinely unreachable branches.

## General Remediation Techniques

1. **Remove genuinely unreachable dead branches first**: If a branch is provably unreachable by construction or was introduced as a speculative nil fallback outside the documented contract, delete the dead branch cleanly.
2. **Add focused behavioral test cases through the public or package API**: Add table-driven Go `t.Run` cases or TypeScript `it(...)` specs that drive real domain inputs into the uncovered path and assert concrete outputs (`cmp.Diff` in Go, `toEqual` in TypeScript).
3. **Go — isolate hard-to-reach I/O boundaries with a `*With` seam**: When a function calls OS, filesystem, subprocess, or network APIs directly, extract a single-argument unexported `*With(deps)` helper (for example, `runWith(deps)`) and test the error and edge paths deterministically.
4. **TypeScript — test real DOM behavior or extract pure helpers**: Because Karma runs in Headless Chromium, exercise real DOM/layout/scroll interactions directly in `*.spec.ts`, or extract complex calculations into pure `*calculator.ts` / `*.viewmodel.ts` helpers tested cleanly in isolation.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Keep uncovered lines unchanged when they represent legitimate pre-existing boundary/lookup guards (`n == 0`, `res != nil`), GC zeroing, sealed-interface guards, capacity pre-allocations (`make(..., 0, cap)`), or external/OS/platform-only boundaries where contorting tests adds noise. Record a concise one-line invariant note for review.
- **Keep legitimate safety code intact**: Preserve pre-existing guards and pre-allocations cleanly; partial coverage on defensive or platform lines is expected.

## Verification

- Go: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
- TypeScript: run `make qa-slow-advisory BASE=<BASE_REV> QA_LANG=ts` (add `USE_CONTAINER=true` when Chrome lives inside the builder container) and `make test-web`.

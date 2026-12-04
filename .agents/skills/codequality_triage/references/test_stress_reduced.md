# `test_stress_reduced`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Concurrent and stress Go tests in `*_test.go` (containing `go`, `WaitGroup`, or integer bounds `>= 50`)
- **Threshold / Trigger**: A reduction exceeding 25% on a loop or variable bound (`>= 10`) outside `if testing.Short()` relative to the base revision

## What This Rule Checks

Compares stress and concurrency iteration counts outside `if testing.Short()` against the base revision so full-strength `go test -race` contention coverage stays intact.

## General Remediation Techniques

1. **Keep full-strength defaults and scale inside `if testing.Short()`**: Preserve the original full-strength iteration and goroutine counts as defaults, and lower them only inside `if testing.Short() { ... }`:

   ```go
   workers, iterations := 64, 500
   if testing.Short() {
     workers, iterations = 8, 20
   }
   ```

2. **Pair with deterministic contention barriers**: Use channels or `sync.WaitGroup` start gates so goroutines genuinely contend on shared locks even at `-short` scale.
3. **Restore unintended constant reductions**: Revert accidental lowering of full-strength loop bounds when refactoring test structure.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain only when a deliberate algorithmic change replaced probabilistic brute-force retries with deterministic `testing/synctest` interleaving that proves the same concurrency invariant, and explain the exact barrier coverage for reviewers.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Ask the user if reducing full-strength stress coverage is intentional for runtime budget reasons.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go`, `go test -short ./<pkg>/...`, and `go test -race -count=1 ./<pkg>/...`.

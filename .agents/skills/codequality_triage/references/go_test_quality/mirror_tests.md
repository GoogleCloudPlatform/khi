# `go_test_quality/mirror_tests`

## Why This Rule Exists

When a test computes `want` by copying the production formula, branches, or formatting logic—checks a function against itself or the same constant it returns—or simply re-types a logic-free static slice, map, constant, or unconditional registration list, a bug in production passes silently or every routine list/constant edit requires editing the same values twice. Independent expectations and structural invariants verify the external contract instead of echoing the implementation.

## Common Causes and How to Respond

### Expected value re-implements production logic

Replace expressions copied from the companion `.go` file (formulas, `if`/`switch` branches, loops, regexes, or string formatting) with explicit, hand-written literal `want` values in `testCases` or the assertion:

```go
// Avoid: mirrors strings.ToLower(ns + "/" + name) from production.
// want := strings.ToLower(tc.ns + "/" + tc.name)

// Prefer: independent concrete literal expectation.
if got := cacheKey("Default", "Pod-A"); got != "default/pod-a" {
  t.Errorf("cacheKey() = %q, want %q", got, "default/pod-a")
}
```

### Tautological assertion or constant echo

When a test calls the same production function on the same input to compute `want`, asserts an unbranched getter directly against the exact same production constant it returns (for example `DefaultTimeout() != defaultTimeout`), or reads back a value just assigned to a stub without exercising production logic, replace the expectation with an observable behavioral check (or remove the redundant test).

### Logic-free static declaration or registration mirror

When the companion function, method, or `var` contains no branching (`if`/`switch`), loops (`for`), or transformation—such as returning a static slice/map/struct literal, a hardcoded literal (`return 10`), or an unconditional registration list—and the test simply re-lists the same items or literal values:

- Replace the verbatim copy with a cross-artifact check (for example matching registered IDs against files on disk) or a structural invariant (no duplicates, non-empty, relative ordering, safety exclusions, or valid DAG resolution).
- If the value must stay fixed as an external wire/protocol/API contract (such as an HTTP path or external model ID), state that contract in the test comment and **Retain** it.
- Otherwise remove the redundant mirror test. **Do not write or keep a mirror test solely to raise test coverage**—if the only reason to test a logic-free declaration is to hit a coverage metric, it is better not to write the test at all and instead **Retain** any resulting `func_uncovered_lines` advisory with a brief note.

### Valid dynamic, oracle, sentinel, or interaction checks

If the flagged test checks a genuinely valid pattern—such as `filepath.Join(tmpDir, "a")`, `runtime.NumCPU()`, verifying branch selection via a sentinel/enum/default constant (`errors.Is(err, ErrNotFound)` or empty override selecting `DefaultModel`), conditional registration or scope merging, an independent brute-force oracle for an optimized algorithm, an explicit idempotency/round-trip property (`decode(encode(x)) == x`), or mock/stub/spy call checks—**Retain** the test and state that invariant in one sentence for reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

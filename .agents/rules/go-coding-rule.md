---
trigger: glob
globs: **/*.go
---

# Go Coding Rules

Follow these guidelines alongside `.agents/rules/comment-guideline.md` and `.agents/skills/backward_compatibility_policy/SKILL.md` when authoring or editing Go code in KHI.

## Verification and Triage Gate

- **Build & Test**: Run `make build-go` to verify compilation, `make test-go` for full-strength tests, and `make test-go-short` for `-short`.
- **Quality Gates**: Run `make pre-commit` (or `make qa-fast-must`) while iterating, and `make pre-push` before pushing. Optional flags `CODEQUALITY_DECISIONS=true` and `CODEQUALITY_SIMILARITY=true` enable semantic and similarity advisories locally.
- **Stage New Files in Git**: In `git` workspaces, stage new files (`git add -A`) before running `make qa-fast` or `make qa-slow` with `BASE=HEAD` so untracked files enter the diff.
- **Restart Verification After Edits**: Re-run the phase from the start after modifying files.
- **Triage Read Gate**: Whenever `make qa-*`, `make pre-commit`, `make pre-push`, or `codequality` reports any finding or advisory, read `.agents/skills/codequality_triage/SKILL.md` and the manual for each reported rule at `.agents/skills/codequality_triage/references/<check_id>.md` before editing code, retaining an advisory, or replying to a PR report.

## Go Coding Guidelines

- **Keep Functions Flat and Cohesive**: Use early returns, cohesive domain helpers, and small input/result structs to keep control flow shallow and readable. Place each statement on its own line, format multi-field composite literals one field per line, and use raw backquote literals for multiline strings.
- **Comments & GoDoc**: Follow `comment-guideline.md`. Document exported declarations, struct fields, and interface methods (`// SymbolName <third-person verb>... .`) along with non-obvious private helpers. Keep comments aligned with current behavior, boundaries, data structures, locks, and errors.
- **Identifier Naming**: Choose domain-specific names that convey role, unit, polarity, mutability, and side effects, omitting package or receiver stutter (`yamlconfig.Parse`, `JobName`). Reserve short identifiers for established Go idioms (`ctx`, `err`, `t`/`b`, `r`/`w`, concise receivers, loop `i`).

```go
// Domain role, exact unit, and mutating verb are explicit.
func pruneExpiredEntries(timeoutMillis int64, entriesByKey map[string]string) time.Duration { ... }
```

- **Imports & Declaration Order**:
  - Group imports as standard library, third-party, then `github.com/GoogleCloudPlatform/khi/...`.
  - Order top-level declarations `const -> var -> type -> func`, exported before unexported (keeping `iota` blocks together), with compile-time interface checks (`var _ Iface = (*Impl)(nil)`) in `var` ahead of `type`.
  - Order functions as `init()`, exported functions and exported-receiver groups (`New*`/`new*` -> exported methods -> unexported methods), then unexported-receiver groups and unexported helpers.
- **Error & Assertion Messages**: Start `fmt.Errorf`, `t.Error*`, and `t.Fatal*` messages lowercase (`"failed to ..."`) unless beginning with a capitalized identifier or acronym (`MyFunc() mismatch (-want +got)`).
- **Monorepo Contracts**: Update all internal callers directly when changing signatures or behavior (`backward-compatibility-policy`). Treat non-nil and non-empty internal arguments as the default instead of adding speculative `nil`, empty-string, or empty-collection checks (or boilerplate `panic(...)` guards) on internal helpers, methods, unexported `new*` functions, or values dereferenced immediately. Reserve `nil`/empty checks for external boundaries or intentional caller-used contracts documented in GoDoc, and reserve fail-fast `panic(...)` guards for exported `New*` constructors storing a required dependency (or framework registration / non-trivial invariants).
- **Focused Diffs**: Scope edits to the target bug, feature contract, or reported finding so working algorithms and existing synchronization designs stay stable.

## Go Testing Practices

1. **Test File Pairing**: Place unit tests for `A.go` in `A_test.go` (using `interface_test.go`, `*_integration_test.go`, `*_script_test.go`, or `*_contract_test.go` for cross-file suites).
2. **Table-Driven Tests, `t.Run` Scope & Case Comments**: Use `testCases := []struct{...}` with `t.Run()` for uniform scenarios. Restrict `t.Run()` to (a) table-driven `for _, tc := range testCases` loops, (b) subtests that share non-trivial setup declared outside `t.Run` (such as a constructed server, archive, or `t.TempDir()`), or (c) parameterized mode/implementation loops. Do not wrap independent `t.Run(...)` blocks (or a single `t.Run`) inside a shell `Test*` function solely for grouping—write separate top-level `Test<Subject>_<Behavior>(t *testing.T)` functions instead. Place a `// ... .` comment directly above each new or modified `Test*` function and table case `{ ... }` describing the scenario and expected behavior, ensuring the setup and assertions genuinely verify it while keeping untouched legacy cases clean.
3. **Linear Arrange, Act, Assert (AAA)**: Separate Arrange, Act, and Assert with blank lines (reserving comments for non-obvious setup or invariants) and verify one behavior per case.
4. **Literal Expectations & Diffs**: Declare literal `want` values directly in `testCases` instead of mirroring production logic (copying formulas, branches, or formatting), writing tautological/constant-echo assertions (such as calling the function under test to build `want` or asserting an unbranched getter against the same constant it returns), or copying logic-free static declarations/registration lists verbatim (prefer cross-artifact checks, structural invariants, or documented external wire/API contracts; if a mirror test would only exist to raise coverage, omit it rather than adding a mirror test). Compare structs, slices, maps, and multiline strings with `cmp.Diff(tc.want, got)` using a single `want ReturnType` struct, and compare scalars with `==`/`!=` (`t.Errorf("got %v, want %v", got, tc.want)`).
5. **Callbacks**: Record callback calls and arguments in Arrange (using a mutex, atomic, or channel when concurrent), run Act, and assert the recorded calls after Act.
6. **Stress Tests & `testing.Short()`**: Declare full-strength defaults first and scale parameters inside `if testing.Short() { ... }` while keeping bounds sufficient to exercise every branch and lock path.
7. **Deterministic Concurrency (`testing/synctest`)**: Use `testing/synctest` (`synctest.Test` + `synctest.Wait`) with channel synchronization for concurrency, coalescing, timeout, and clock-dependent tests so verification stays deterministic and independent of wall-clock timing or retry loops. Because `sync.Mutex`/`sync.RWMutex` sit outside `synctest`'s durably-blocking set, synchronize blocked goroutines with channels and pair with a lightweight timing-independent `-race` test for schedule-independent invariants.
8. **Focused & Surgical Test Edits**: Write one focused `Test*` function per contract and add targeted cases in place. Prefer DAMP over DRY for assertions: keep short `for` + `if ... { t.Errorf(...) }` loops, thin `cmp.Diff` wrappers, and `bool`-flag polarity-switching `assert*` helpers inline inside `t.Run` even when repeated across multiple tests (simple single-condition `if ... { t.Errorf/t.Fatalf(...) }` guards incur zero cognitive complexity). Reserve `t.Helper()` functions for non-trivial fixture setup (such as servers, workbenches, archives, or fakes) or reusable structural normalization and comparison helpers shared across multiple tests rather than fragmenting a flat test into trivial wrappers. Parameterize shared interface or concurrency suites across implementations, and use ordered slices rather than map iteration for order-sensitive inputs. When modifying existing `*_test.go` files from `main`, keep pre-existing test cases and assertions intact — deleting a pre-existing test or narrowing an assertion carries high regression risk, so pause and ask the user first if a retired contract requires removing or narrowing one.

```go
// TestParseRange verifies whole-struct cmp.Diff, scalar comparison, and callback recording outside Assert.
func TestParseRange(t *testing.T) {
  testCases := []struct {
    name      string
    input     string
    want      Range
    wantCount int
  }{
    // Parses a valid start-end range and reports one emitted event.
    {
      name:      "valid range",
      input:     "10..20",
      want:      Range{Start: 10, End: 20},
      wantCount: 1,
    },
  }

  for _, tc := range testCases {
    t.Run(tc.name, func(t *testing.T) {
      gotEventCount := 0
      onEvent := func() { gotEventCount++ }

      got, err := ParseRange(tc.input, onEvent)

      if err != nil {
        t.Fatalf("ParseRange() unexpected error: %v", err)
      }
      if diff := cmp.Diff(tc.want, got); diff != "" {
        t.Errorf("ParseRange() mismatch (-want +got):\n%s", diff)
      }
      if gotEventCount != tc.wantCount {
        t.Errorf("gotEventCount = %d, want %d", gotEventCount, tc.wantCount)
      }
    })
  }
}

// TestConcurrentStore scales stress parameters inside testing.Short() while exercising every branch and lock path.
func TestConcurrentStore(t *testing.T) {
  attempts, concurrency := 1000, 100
  if testing.Short() {
    attempts, concurrency = 5, 10
  }
  runConcurrentStoreAssertions(t, attempts, concurrency)
}
```

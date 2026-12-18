---
name: codequality-triage
description: >-
  Guides triage and remediation of findings from make qa-*, make pre-commit,
  make pre-push, scripts/codequality, and GitHub codequality PR reports across
  Go and TypeScript. Always load this skill together with each reported rule's
  manual in references/<check_id>.md before editing code, retaining an advisory,
  or posting a PR reply.
---

# Code Quality Finding & Advisory Triage

This skill defines the shared triage workflow for findings reported by `make qa-*`, `make pre-commit`, `make pre-push`, `scripts/codequality`, and the GitHub `<!-- khi-codequality-report -->` sticky comment across Go and TypeScript.

## Mandatory Per-Rule Manual Read Gate

> [!IMPORTANT]
> Collect every distinct `<check_id>` in the report and read its remediation manual at `.agents/skills/codequality_triage/references/<check_id>.md` before editing code, deciding to retain an advisory, or writing a PR comment.

Local `make qa-*` text and JSON outputs print the exact `Manual` path alongside each item. On GitHub PR comments, map any reported check or question ID directly to `.agents/skills/codequality_triage/references/<check_id>.md`.

## Triage Workflow

1. **Confirm freshness**: Locally, verify `BASE=<rev>`. On GitHub `<!-- khi-codequality-report -->`, confirm the footer matches the current `SHORT_SHA`.
2. **Read each reported rule's manual**: Open `references/<check_id>.md` for every unique check ID in the report.
3. **Work in priority order**:
   1. Blocking findings (`MUSTFIX`, `RATCHET_REGRESSION`, `directive`, Go conventions, unused exports)
   2. Fast diff advisories (`advisorycheck`)
   3. Declarative semantic advisories (`decisions`)
   4. Dynamic coverage, mutation, and redundancy advisories (`qa-slow-advisory`)
   5. Function similarity advisories (`function_similarity`)
4. **Match the root cause to an outcome**: Inside each manual's **Common Causes and How to Respond** section, locate the cause group matching your code and choose `Fix`, `Retain`, or `Ask User`.
5. **Summarize retained advisories concisely on PRs**:
   - Post at most one short, human-first top-level PR comment per push round when retained advisories remain on `SHORT_SHA`.
   - Include `SHORT_SHA`, each item's `file:line` and rule ID, and one plain sentence stating the guarded invariant or semantic distinction for human reviewers (keeping internal agent or skill paths out of GitHub comments).

## Triage Outcomes

| Outcome | Swarm Auditor Verdict | When to Apply |
| :--- | :--- | :--- |
| **`Fix`** | `ACTION_REQUIRED` (`REJECT`) | Blocking finding, genuine bug, unreachable dead branch, missing contract test, weakened assertion, unintended deletion/rename, speculative internal nil check, or reusable shared helper. Apply the cause-specific remedy from the rule's manual and re-verify. |
| **`Retain`** | `NO_ACTION` (`PASS`) | Legitimate pre-existing guard, capacity pre-allocation (`make(..., 0, cap)`), equivalent mutant, GC zeroing, sealed-interface guard, platform-only boundary, deliberate isolation subtest, or similar AST with distinct semantics or intentional decoupling. Keep code intact and record the concrete invariant. |
| **`Ask User`** | `NEEDS_USER_APPROVAL` | Resolving the finding requires deleting a pre-existing test case from `main`, narrowing a pre-existing assertion from `main`, changing an exported signature that affects out-of-scope callers, or altering `.khi` file compatibility. Because these carry high regression or compatibility risk, pause and ask the user before proceeding. |

## Core Principles

- **Start from reported evidence**: Inspect the exact `file:line`, measured metric, uncovered lines, or surviving mutant before designing edits.
- **Preserve safety and documentation**: Keep GoDoc/TSDoc comments, legitimate pre-existing boundary/lookup guards, capacity pre-allocations (`make(..., 0, cap)`), and existing passing tests intact while refactoring.
- **Verify observable contracts**: Target real public/package behavior and deterministic synchronization (`testing/synctest` in Go; Karma DOM behavior and pure calculators in TypeScript). Treat partial coverage on defensive, equivalent, GC-zeroing, sealed-interface, or platform-only lines as expected.
- **Keep suppressions rare**: Prefer structural refactoring or clean advisory retention; reserve `CODEQUALITY_ALLOW(<rule>, <category>): <reason>` for blocking `HARD_LIMIT` findings whose rule explicitly permits that category.

## Rule Manual Index

### Blocking AST Structural, Size & Style Rules

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `func_cognitive` | [func_cognitive.md](references/func_cognitive.md) | Go production function cognitive complexity |
| `func_nesting` | [func_nesting.md](references/func_nesting.md) | Go production function nesting depth |
| `func_code_lines` | [func_code_lines.md](references/func_code_lines.md) | Go production function length |
| `func_statements` | [func_statements.md](references/func_statements.md) | Go production function statement count |
| `func_params` | [func_params.md](references/func_params.md) | Go production function parameter count |
| `func_results` | [func_results.md](references/func_results.md) | Go production function return value count |
| `catchall_filename` | [catchall_filename.md](references/catchall_filename.md) | Generic Go catch-all filenames |
| `code_clone` | [code_clone.md](references/code_clone.md) | Duplicated Go statement blocks |
| `trun_cognitive` | [trun_cognitive.md](references/trun_cognitive.md) | Complexity inside `t.Run` / `b.Run` subtests |
| `test_helper_cognitive` | [test_helper_cognitive.md](references/test_helper_cognitive.md) | Complexity inside Go test helpers |
| `test_entry_cognitive` | [test_entry_cognitive.md](references/test_entry_cognitive.md) | Top-level complexity inside Go test entry functions |
| `multiline_string_escape` | [multiline_string_escape.md](references/multiline_string_escape.md) | Embedded `\n` in Go double-quoted multiline strings |
| `defer_unlock_before_lock` | [defer_unlock_before_lock.md](references/defer_unlock_before_lock.md) | `defer Unlock/RUnlock` before `Lock/RLock` |
| `aaa_phase_comment` | [aaa_phase_comment.md](references/aaa_phase_comment.md) | Standalone `// Arrange`, `// Act`, `// Assert` labels |
| `same_line_statements` | [same_line_statements.md](references/same_line_statements.md) | Multiple Go statements on one line |
| `directive` | [directive.md](references/directive.md) | Invalid, disallowed, or unused `CODEQUALITY_ALLOW` directives |

### Blocking Go Conventions & Unused Exports

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `decl-visibility-order` | [decl-visibility-order.md](references/decl-visibility-order.md) | Exported-before-unexported Go declaration order |
| `exported-member-doc` | [exported-member-doc.md](references/exported-member-doc.md) | GoDoc on exported struct fields and interface methods |
| `no-short-skip` | [no-short-skip.md](references/no-short-skip.md) | Scaling Go stress tests under `testing.Short()` |
| `unused-exported-decl` | [unused-exported-decl.md](references/unused-exported-decl.md) | Unreferenced exported Go declarations |
| `unregistered-impl-task` | [unregistered-impl-task.md](references/unregistered-impl-task.md) | Unregistered `*_impl` task definitions |

### Dynamic Coverage, Mutation & Redundancy Advisories

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `func_uncovered_lines` | [func_uncovered_lines.md](references/func_uncovered_lines.md) | Uncovered executable lines (Go & TS) |
| `func_surviving_mutants` | [func_surviving_mutants.md](references/func_surviving_mutants.md) | Surviving AST mutants (Go & TS) |
| `test_redundancy` | [test_redundancy.md](references/test_redundancy.md) | Subsumed or weak tests and subtests (Go & TS) |

### Fast Diff-Based Advisory Signals (`advisorycheck`)

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `test_removed` | [test_removed.md](references/test_removed.md) | Removed or renamed test function, spec, or file |
| `test_cases_reduced` | [test_cases_reduced.md](references/test_cases_reduced.md) | Fewer table cases, subtests, or Jasmine specs |
| `test_assertion_weakened` | [test_assertion_weakened.md](references/test_assertion_weakened.md) | Narrowed assertions or discarded return values |
| `test_skip_added` | [test_skip_added.md](references/test_skip_added.md) | Added `t.Skip*` or skipped Jasmine specs |
| `test_stress_reduced` | [test_stress_reduced.md](references/test_stress_reduced.md) | Lowered Go stress bounds outside `testing.Short()` |
| `test_sleep_added` | [test_sleep_added.md](references/test_sleep_added.md) | Newly added `time.Sleep` in Go tests |
| `suppression_added` | [suppression_added.md](references/suppression_added.md) | Newly added linter or quality suppression directive |
| `ts_double_cast_added` | [ts_double_cast_added.md](references/ts_double_cast_added.md) | Newly added `as unknown as` cast in TypeScript |
| `orphan_test_file` | [orphan_test_file.md](references/orphan_test_file.md) | New Go `A_test.go` without companion `A.go` |
| `closure_slice_indirection` | [closure_slice_indirection.md](references/closure_slice_indirection.md) | Slice or array literal packing inline closures |
| `test_trun_shell_wrapper` | [test_trun_shell_wrapper.md](references/test_trun_shell_wrapper.md) | Shell `Test*` containing only standalone `t.Run` calls |
| `test_trun_unwrapped` | [test_trun_unwrapped.md](references/test_trun_unwrapped.md) | `t.Run` subtests unwrapped into top-level `Test*` |
| `param_nil_check_added` | [param_nil_check_added.md](references/param_nil_check_added.md) | Newly added nil check on Go receiver or parameter |
| `single_line_composite_lit` | [single_line_composite_lit.md](references/single_line_composite_lit.md) | Wide single-line Go composite literal |
| `compound_test_assert` | [compound_test_assert.md](references/compound_test_assert.md) | Go test `if` assertion chaining logical-OR conditions |

### Semantic Function Similarity Advisory

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `function_similarity` | [function_similarity.md](references/function_similarity.md) | New function matching existing or sibling logic (Go & TS) |

### Declarative Semantic Decision Advisories

| Check ID | Manual | Topic |
| :--- | :--- | :--- |
| `go_code_quality/comment_logic_alignment` | [comment_logic_alignment.md](references/go_code_quality/comment_logic_alignment.md) | Go comment accuracy against implementation |
| `go_code_quality/identifier_naming` | [identifier_naming.md](references/go_code_quality/identifier_naming.md) | Go identifier clarity and accuracy |
| `go_code_quality/excessive_defensive_checks` | [excessive_defensive_checks.md](references/go_code_quality/excessive_defensive_checks.md) | Avoiding excessive Go nil, empty, and panic guards |
| `go_code_quality/unrequested_limits` | [unrequested_limits.md](references/go_code_quality/unrequested_limits.md) | Avoiding unrequested Go limits that restrict what callers can do |
| `go_refactor_safety/unannounced_behavior_or_lock_change` | [unannounced_behavior_or_lock_change.md](references/go_refactor_safety/unannounced_behavior_or_lock_change.md) | Go mutex ordering and error/fallback consistency |
| `go_test_quality/test_case_explanation` | [test_case_explanation.md](references/go_test_quality/test_case_explanation.md) | Go test-case comments and assertion alignment |
| `go_test_quality/test_structure_aaa` | [test_structure_aaa.md](references/go_test_quality/test_structure_aaa.md) | Linear Go AAA flow with literal expectations |
| `go_test_quality/callback_testing` | [callback_testing.md](references/go_test_quality/callback_testing.md) | Recording Go callbacks outside Assert |
| `go_test_quality/want_and_assertions` | [want_and_assertions.md](references/go_test_quality/want_and_assertions.md) | Whole-struct `want` with `cmp.Diff` and scalar checks |
| `go_test_quality/test_identifier_naming` | [test_identifier_naming.md](references/go_test_quality/test_identifier_naming.md) | Go test, table-field, and helper naming |
| `go_test_quality/trivial_assertion_helpers` | [trivial_assertion_helpers.md](references/go_test_quality/trivial_assertion_helpers.md) | Inline-first Go test assertions vs. trivial `assert*` helpers |
| `go_test_quality/mirror_tests` | [mirror_tests.md](references/go_test_quality/mirror_tests.md) | Independent Go expectations vs. mirrored logic, tautologies, or static declaration copies |
| `ts_code_quality/comment_logic_alignment` | [comment_logic_alignment.md](references/ts_code_quality/comment_logic_alignment.md) | TypeScript comment accuracy against implementation |
| `ts_code_quality/identifier_naming` | [identifier_naming.md](references/ts_code_quality/identifier_naming.md) | TypeScript identifier clarity, units, and polarity |
| `ts_test_quality/spec_explanation` | [spec_explanation.md](references/ts_test_quality/spec_explanation.md) | Jasmine spec comments and `expect` alignment |
| `ts_test_quality/test_structure_aaa` | [test_structure_aaa.md](references/ts_test_quality/test_structure_aaa.md) | Linear TypeScript AAA flow with literal expectations |
| `ts_test_quality/callback_and_subscription_testing` | [callback_and_subscription_testing.md](references/ts_test_quality/callback_and_subscription_testing.md) | Recording TypeScript callbacks and subscriptions outside Assert |
| `ts_test_quality/test_identifier_naming` | [test_identifier_naming.md](references/ts_test_quality/test_identifier_naming.md) | Jasmine spec, spy, and helper naming |
| `ts_test_quality/mirror_tests` | [mirror_tests.md](references/ts_test_quality/mirror_tests.md) | Independent TypeScript expectations vs. mirrored logic, tautologies, or static declaration copies |

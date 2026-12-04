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

This skill defines the shared workflow for triaging and resolving findings reported by `make qa-fast`, `make qa-slow`, `make pre-commit`, `make pre-push`, `scripts/codequality`, and the GitHub `<!-- khi-codequality-report -->` sticky comment across Go and TypeScript.

## Mandatory Per-Rule Manual Read Gate

> [!IMPORTANT]
> Collect every distinct `<check_id>` reported by `make qa-*`, `scripts/codequality`, or `<!-- khi-codequality-report -->`, and read its dedicated remediation manual at `.agents/skills/codequality_triage/references/<check_id>.md` before editing code, deciding to retain an advisory, or writing a PR comment.

Local `make qa-*` text and JSON outputs include the exact `Manual` path alongside each finding. On GitHub PR comments, map any reported rule or question ID directly to `.agents/skills/codequality_triage/references/<check_id>.md`.

## Core Engineering Principles

- **Start from exact reported evidence**: Confirm the commit `SHORT_SHA` on PR reports and inspect each finding's `file:line`, measured value, limit, `Why`, `Fix`, `Detail`, uncovered spans, surviving mutants, or complexity hotspots.
- **Preserve existing safety and documentation**: Keep GoDoc and TSDoc comments, legitimate pre-existing boundary or lookup guards (`n == 0`, `res != nil`), slice/map capacity pre-allocations (`make(..., 0, cap)`), and pre-existing tests from `main` intact while refactoring.
- **Test observable behavior and real contracts**: Target public and package-level contracts, edge boundaries, and deterministic synchronization (`testing/synctest` with channels in Go; Karma DOM behavior, fake timers, and pure calculators in TypeScript). Treat partial coverage or surviving mutants on defensive, equivalent, GC-zeroing, sealed-interface, or platform-only lines as expected and retain them with a brief note.
- **Fix root causes and keep suppressions rare**: Prefer structural refactoring or documented advisory retention. Reserve `CODEQUALITY_ALLOW(<rule>, <category>): <reason>` strictly for blocking `HARD_LIMIT` findings whose rule permits that category (`dispatch`, `protocol`, `equivalent`, `perf`, `observability`, `external`).
- **Keep edits surgical**: Tie every code or test change to a concrete bug, a blocking `MUSTFIX` or `RATCHET_REGRESSION`, or a verified contract gap surfaced by the finding.
- **Keep GitHub comments short and human-first**: Write PR comments and review replies concisely for human reviewers in plain engineering terms.

## Universal 5-Step Triage Workflow

1. **Confirm scope and freshness**: For local runs, verify the diff base (`BASE=<rev>`). For GitHub PR sticky comments (`<!-- khi-codequality-report -->`), confirm the footer matches the current `SHORT_SHA`.
2. **Read every matching per-rule manual**: Open `.agents/skills/codequality_triage/references/<check_id>.md` for each unique rule ID in the report.
3. **Resolve findings in priority order**:
   1. **Blocking findings (`MUSTFIX`)**: `HARD_LIMIT`, `RATCHET_REGRESSION` (`after > before`, resolved structurally until `after <= before`), `directive` errors, and Go convention or unused-export violations.
   2. **Fast diff-based advisory signals (`advisorycheck`)**: Triage every diff signal in context against the base revision.
   3. **Declarative semantic advisories (`decisions`)**: Align comments, naming, refactoring safety, AAA structure, callback recording, and `want`/`cmp.Diff` conventions.
   4. **Dynamic coverage, mutation, and redundancy advisories (`qa-slow-advisory`)**: Remove genuinely unreachable branches, strengthen behavioral assertions, add missing boundary tests, or retain legitimate survivors cleanly.
   5. **Semantic function similarity (`function_similarity`)**: Reuse or parameterize matching helpers, or document intentional semantic or decoupling differences.
4. **Choose an explicit triage outcome** (`Fix`, `Retain`, or `Ask User` from the matrix below).
5. **Document intentionally retained advisories concisely on PRs**:
   - Post at most one brief, scannable top-level PR comment per push round when retained advisories remain on the current `SHORT_SHA`.
   - Cite the commit `SHORT_SHA`, each retained item's `file:line` and rule ID, and one crisp sentence stating the guarded invariant or semantic distinction for human reviewers.

### Triage Outcomes

| Outcome | Swarm Auditor Verdict | When to Apply |
| :--- | :--- | :--- |
| **`Fix`** | `ACTION_REQUIRED` (`REJECT`) | Blocking `MUSTFIX` / `RATCHET_REGRESSION`, genuine bug, unreachable dead branch, missing contract or boundary test, weakened assertion, unintended deletion/rename, unnecessary new nil check outside documented contract, or reusable shared helper. Apply a general remediation technique from the rule's manual and re-verify from the start of the phase. |
| **`Retain`** | `NO_ACTION` (`PASS`) | Legitimate pre-existing guard, capacity pre-allocation (`make(..., 0, cap)`), equivalent mutant, GC zeroing, sealed-interface guard, platform/OS-only boundary, deliberate isolation subtest, or similar AST with distinct semantics or intentional decoupling. Keep code unchanged and record the concrete invariant. |
| **`Ask User`** | `NEEDS_USER_APPROVAL` | Resolving the finding involves deleting a pre-existing test case from `main`, narrowing a pre-existing assertion from `main`, changing an exported signature that impacts out-of-scope callers, or deciding `.khi` persistence compatibility. Pause and ask the user for explicit approval. |

## Rule Manual Index

### Blocking Go & TypeScript AST Structural, Size & Style Rules

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `func_cognitive` | [func_cognitive.md](references/func_cognitive.md) | Production Go function cognitive complexity (`<= 15`) |
| `func_nesting` | [func_nesting.md](references/func_nesting.md) | Production Go control-flow nesting depth (`<= 4`) |
| `func_code_lines` | [func_code_lines.md](references/func_code_lines.md) | Production Go function code lines (`<= 60`) |
| `func_statements` | [func_statements.md](references/func_statements.md) | Production Go function AST statements (`<= 40`) |
| `func_params` | [func_params.md](references/func_params.md) | Production Go function parameter count (`<= 5`) |
| `func_results` | [func_results.md](references/func_results.md) | Production Go function return value count (`<= 3`) |
| `file_code_lines` | [file_code_lines.md](references/file_code_lines.md) | Production Go file code lines (`<= 450`) |
| `catchall_filename` | [catchall_filename.md](references/catchall_filename.md) | Generic Go catch-all filenames (`util.go`, `helpers.go`, etc.) |
| `code_clone` | [code_clone.md](references/code_clone.md) | Duplicated normalized AST blocks (`<= 15` statements) |
| `trun_cognitive` | [trun_cognitive.md](references/trun_cognitive.md) | Cognitive complexity inside `t.Run` / `b.Run` subtests (`<= 11`) |
| `test_helper_cognitive` | [test_helper_cognitive.md](references/test_helper_cognitive.md) | Cognitive complexity inside `*_test.go` helpers (`<= 15`) |
| `test_entry_cognitive` | [test_entry_cognitive.md](references/test_entry_cognitive.md) | Top-level cognitive complexity in `Test*`/`Benchmark*`/`Fuzz*`/`Example*` (`<= 15`) |
| `multiline_string_escape` | [multiline_string_escape.md](references/multiline_string_escape.md) | Embedded `\n` in non-format double-quoted Go strings |
| `defer_unlock_before_lock` | [defer_unlock_before_lock.md](references/defer_unlock_before_lock.md) | `defer Unlock/RUnlock` placed before `Lock/RLock` acquisition |
| `aaa_phase_comment` | [aaa_phase_comment.md](references/aaa_phase_comment.md) | Standalone `// Arrange`, `// Act`, or `// Assert` comments (Go & TS) |
| `same_line_statements` | [same_line_statements.md](references/same_line_statements.md) | Multiple Go statements starting on the same line inside a block |
| `directive` | [directive.md](references/directive.md) | Invalid, disallowed, or unused `CODEQUALITY_ALLOW` directives |

### Blocking Go Conventions & Unused Exports

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `decl-visibility-order` | [decl-visibility-order.md](references/decl-visibility-order.md) | Exported-before-unexported ordering for `const`, `var`, `type`, `func` |
| `exported-member-doc` | [exported-member-doc.md](references/exported-member-doc.md) | GoDoc comments ending with a period on exported struct fields and interface methods |
| `no-short-skip` | [no-short-skip.md](references/no-short-skip.md) | Scaling stress iterations inside `if testing.Short()` |
| `unused-exported-decl` | [unused-exported-decl.md](references/unused-exported-decl.md) | Exported top-level declarations in `pkg/` and `internal/` with zero references |
| `unregistered-impl-task` | [unregistered-impl-task.md](references/unregistered-impl-task.md) | Task definitions in `*_impl` packages missing production registration |

### Dynamic Coverage, Mutation & Redundancy Advisories (Go & TypeScript)

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `func_uncovered_lines` | [func_uncovered_lines.md](references/func_uncovered_lines.md) | Uncovered executable lines in touched Go or TypeScript units |
| `func_surviving_mutants` | [func_surviving_mutants.md](references/func_surviving_mutants.md) | Surviving AST mutants (`ROR`, `LCR`, `BCR`, `AOR`, `UOI`, `BLR`, `SBR`) |
| `test_redundancy` | [test_redundancy.md](references/test_redundancy.md) | Subsumed (`SAME PATH`) or weak (`NO OUTPUT CHECK`) tests and subtests |

### Fast Diff-Based Advisory Signals (`advisorycheck`, Go & TypeScript)

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `test_removed` | [test_removed.md](references/test_removed.md) | Removed Go `Test*` function, TypeScript `it(...)` spec, or test file |
| `test_cases_reduced` | [test_cases_reduced.md](references/test_cases_reduced.md) | Reduced table case, subtest, or `it(...)` spec count |
| `test_assertion_weakened` | [test_assertion_weakened.md](references/test_assertion_weakened.md) | Reduced equality/total assertions or newly discarded call return values |
| `test_skip_added` | [test_skip_added.md](references/test_skip_added.md) | Added `t.Skip*` (outside `testing.Short()`) or skipped Jasmine specs |
| `test_stress_reduced` | [test_stress_reduced.md](references/test_stress_reduced.md) | >25% reduction in Go stress or concurrency loop bounds outside `testing.Short()` |
| `test_sleep_added` | [test_sleep_added.md](references/test_sleep_added.md) | Newly added `time.Sleep` call in Go test files |
| `suppression_added` | [suppression_added.md](references/suppression_added.md) | Newly added `CODEQUALITY_ALLOW`, `nolint`, `eslint-disable`, or `@ts-*` directive |
| `ts_double_cast_added` | [ts_double_cast_added.md](references/ts_double_cast_added.md) | Newly added `as unknown as` double type assertion in TypeScript production code |
| `orphan_test_file` | [orphan_test_file.md](references/orphan_test_file.md) | New Go `A_test.go` file missing a companion `A.go` file |
| `closure_slice_indirection` | [closure_slice_indirection.md](references/closure_slice_indirection.md) | Newly added slice or array literal containing 4 or more inline closures |
| `test_trun_unwrapped` | [test_trun_unwrapped.md](references/test_trun_unwrapped.md) | Reduced `t.Run` subtests paired with higher top-level `Test*` complexity |
| `param_nil_check_added` | [param_nil_check_added.md](references/param_nil_check_added.md) | Newly added nil comparison on a Go receiver or non-error parameter |
| `single_line_composite_lit` | [single_line_composite_lit.md](references/single_line_composite_lit.md) | Wide single-line Go composite literal (`>= 3` elements, `> 180` runes) |
| `compound_test_assert` | [compound_test_assert.md](references/compound_test_assert.md) | Go test `if` assertion combining 4 or more conditions with `||` |

### Semantic Function Similarity Advisory (Go & TypeScript)

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `function_similarity` | [function_similarity.md](references/function_similarity.md) | Newly added function matching existing corpus or same-change logic |

### Declarative Semantic Decision Advisories (`scripts/codequality/rules/*.yaml`)

| Check ID | Manual | Summary |
| :--- | :--- | :--- |
| `go_code_quality/comment_logic_alignment` | [comment_logic_alignment.md](references/go_code_quality/comment_logic_alignment.md) | GoDoc and inline comment accuracy against Go implementation |
| `go_code_quality/identifier_naming` | [identifier_naming.md](references/go_code_quality/identifier_naming.md) | Domain clarity and accuracy of Go function, parameter, and variable names |
| `go_refactor_safety/guard_or_contract_removal` | [guard_or_contract_removal.md](references/go_refactor_safety/guard_or_contract_removal.md) | Preservation of Go guards, error checks, and capacity pre-allocations |
| `go_refactor_safety/unannounced_behavior_or_lock_change` | [unannounced_behavior_or_lock_change.md](references/go_refactor_safety/unannounced_behavior_or_lock_change.md) | Consistency of Go mutex lock order and error/fallback semantics |
| `go_test_quality/test_case_explanation` | [test_case_explanation.md](references/go_test_quality/test_case_explanation.md) | Preceding Go test-case comments and setup/assertion alignment |
| `go_test_quality/test_structure_aaa` | [test_structure_aaa.md](references/go_test_quality/test_structure_aaa.md) | Linear Go Arrange-Act-Assert structure with literal expectations |
| `go_test_quality/callback_testing` | [callback_testing.md](references/go_test_quality/callback_testing.md) | Recording Go callback calls in Arrange and asserting outside in Assert |
| `go_test_quality/want_and_assertions` | [want_and_assertions.md](references/go_test_quality/want_and_assertions.md) | Whole-struct `want` with `cmp.Diff` and scalar `==`/`!=` assertions |
| `go_test_quality/test_identifier_naming` | [test_identifier_naming.md](references/go_test_quality/test_identifier_naming.md) | Clear and accurate Go test function, table field, and helper names |
| `ts_code_quality/comment_logic_alignment` | [comment_logic_alignment.md](references/ts_code_quality/comment_logic_alignment.md) | TSDoc and inline comment accuracy against TypeScript/Angular code |
| `ts_code_quality/identifier_naming` | [identifier_naming.md](references/ts_code_quality/identifier_naming.md) | Domain clarity and unit/polarity accuracy of TypeScript identifiers |
| `ts_test_quality/spec_explanation` | [spec_explanation.md](references/ts_test_quality/spec_explanation.md) | Preceding Jasmine spec comments and setup/expect alignment |
| `ts_test_quality/test_structure_aaa` | [test_structure_aaa.md](references/ts_test_quality/test_structure_aaa.md) | Linear TypeScript Arrange-Act-Assert structure with literal expectations |
| `ts_test_quality/callback_and_subscription_testing` | [callback_and_subscription_testing.md](references/ts_test_quality/callback_and_subscription_testing.md) | Recording TypeScript callback and subscription emissions outside Assert |
| `ts_test_quality/test_identifier_naming` | [test_identifier_naming.md](references/ts_test_quality/test_identifier_naming.md) | Clear and accurate Jasmine spec titles, variables, spies, and helpers |

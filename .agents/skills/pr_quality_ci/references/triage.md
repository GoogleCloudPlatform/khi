# Code Quality Finding & Advisory Triage Policy

This reference is the single source of truth for triaging and fixing findings reported by `make qa-fast`, `make qa-slow`, `make pre-push`, and the GitHub `<!-- khi-codequality-report -->` sticky comment across Go and TypeScript.

Individual check definitions, thresholds, and human-facing `Why` / `Fix` messages live in `scripts/codequality`. Read each reported finding's own message first, then apply the decision rules below.

## Core Invariants

- **Read human-facing report text first**: Start from the exact `Why`, `Fix`, and location reported by `codequality` (or the PR sticky comment matching the current commit `SHORT_SHA`).
- **Treat 100% coverage and mutation score as non-goals**: Fix genuine bugs, missing behavior tests, and weakened assertions. Leave GC zeroing, sealed-interface guards, legitimate defensive branches, and interface boilerplate untouched instead of poking unexported internals or adding timer or spin-poll waits.
- **Preserve legitimate pre-existing code and tests**: Keep pre-existing boundary or lookup guards (`n == 0`, `res != nil` on lookup results), slice/map capacity pre-allocations (`make(..., 0, cap)`), and pre-existing tests from `main`. Removing a pre-existing test case or weakening a pre-existing assertion requires explicit user approval.
- **Avoid silencing checks with directives**: Fix the root cause or retain the advisory with a brief rationale. Avoid `CODEQUALITY_ALLOW`, naked `//nolint`, or `eslint-disable` to silence advisories.
- **Keep scope surgical**: Tie every code or test edit to a real bug, a blocking `MUSTFIX` / `RATCHET_REGRESSION`, or a concrete gap surfaced by the finding.

## Remediation Priority Order

Resolve findings in the following order:

### 1. Blocking Findings (`MUSTFIX` & `RATCHET_REGRESSION`)

- **New or compliant units (`MUSTFIX`)**: Refactor to meet the rule's target directly (see `.agents/rules/go-coding-rule.md` or `.agents/rules/ts-coding-rule.md` for structural patterns such as error-latching setup helpers or splitting unrelated behaviors into separate `Test*` functions). Keep GoDoc/TSDoc intact when reducing function or file line counts.
- **Legacy units (`RATCHET_REGRESSION`, `after > before`)**: Legacy units above default budgets enforce a strict no-worsening ratchet. `CODEQUALITY_ALLOW` cannot suppress `RATCHET_REGRESSION` (adding one raises an `unused CODEQUALITY_ALLOW` directive error). Refactor until `after <= before`.
- **Exported-signature exceptions**: If fixing a pre-existing violation on an exported signature would break out-of-scope callers, retain the signature and note the trade-off for review.

### 2. Fast Diff-Based Advisory Signals (`qa-fast-advisory`, Exit `0`)

`advisorycheck` compares the current diff against the base revision and emits non-blocking signals (such as dropped tests or assertions, added skips/sleeps/suppressions, newly added receiver or parameter `nil` checks, or horizontally compressed literals and compound assertions). Triage each reported item by inspecting the diff in context:

- **Dropped or weakened tests, added skips, sleeps, or suppressions**: Restore accidental regressions, replace wall-clock sleeps with deterministic synchronization (`testing/synctest` / channels in Go, fake timers/signals in TS), and keep only planned replacements explicitly documented for review.
- **Newly added receiver or parameter `nil` checks (`param_nil_check_added`)**: Keep the guard only when `nil` is an explicit, intentional part of the function contract documented in GoDoc. Otherwise remove both the unnecessary `nil` check and any nil-input tests added solely to exercise it (per `backward-compatibility-policy`).
- **Readability and compression signals (long single-line composite literals, compound `||` test assertions, unwrapped subtests, closure-slice indirection)**: Reformat or split into clear multi-line structures and independent assertions unless the compact form is strictly clearer for a human reader.
- **Unintended `Test*` renames or orphan test files**: Restore the original test name or pair `A_test.go` / `A.spec.ts` with its production file unless the move is part of the planned refactor.

### 3. Coverage & Mutation Advisories (`qa-slow-advisory`, Exit `0`)

When `func_uncovered_lines` or `func_surviving_mutants` fires:

1. **Remove genuinely dead code first**: Delete provably unreachable branches or newly added speculative guards that have no contract justification.
2. **Strengthen behavioral assertions**: Compare whole structs with `cmp.Diff(tc.want, got)` (Go) or full expected objects (TS), and add boundary inputs (`ROR` / `LCR` edge values) through the public or package-level API.
3. **Go — isolate hard-to-reach I/O boundaries**: Prefer a single-argument unexported `*With` injection seam (for example, `runWith(deps)`) over live environment dependencies or suppressions.
4. **TypeScript — cover DOM and layout logic cleanly**: Because Karma runs in Headless Chromium, test real DOM/layout behavior or extract non-trivial calculations into pure `*calculator.ts` / `*.viewmodel.ts` helpers.
5. **Retain non-actionable survivors cleanly**: Leave equivalent mutants, GC zeroing, sealed-interface guards, capacity pre-allocations, and external/platform-only boundaries unchanged and note the rationale if relevant.

### 4. Redundant Tests (`test_redundancy`: `SAME PATH` / `NO OUTPUT CHECK`)

Choose the lightest safe remedy that keeps every meaningful scenario covered:

- **Assert distinct concrete outputs**: Upgrade `err == nil` / `toBeTruthy()` checks so each case verifies concrete behavior and kills a unique mutant.
- **Consolidate duplicates introduced in the current change**: Remove or merge pure equivalence-class duplicates you added in this PR (for example, boilerplate `it('should create', ...)` specs or repeated branches).
- **Group same-polarity inputs inside one `t.Run` case**: Keep multiple pre-existing boundary vectors in a `queries` / `inputs` slice evaluated together and asserted with `cmp.Diff(tc.want, got)`.
- **Compose stdlib helpers or stub collaborators**: Replace trivial wrapper loops with stdlib helpers (`slices.Sort`, `slices.Compact`, `slices.Equal`, `cmp.Or`), or inject a minimal stub in caller unit tests so caller tests do not mirror concrete helper branches.
- **Retain deliberate isolation tests**: Keep a subtest when it guards a distinct regression axis that branch-polarity subsumption cannot distinguish (for example, cross-function baseline isolation) and record the reason.

### 5. Function Similarity Advisories (`Similarity`)

- **Shared domain logic**: Reuse or parameterize the existing candidate helper when both functions implement the same contract and semantics.
- **Intentional symmetry or distinct semantics**: Retain the new function when the AST looks similar but the traversal/domain semantics differ (for example, handling nested statements differently) or when keeping standalone tools decoupled is intentional.

## Quick Decision Matrix

Use this matrix both when deciding whether to edit code and when issuing read-only audit verdicts (`PASS` / `REJECT` / `NEEDS_USER_APPROVAL`, corresponding to `NO_ACTION` / `ACTION_REQUIRED` / user escalation in `khi-swarm-workflow`):

| Finding Situation | Action (Implementer) | Audit Verdict |
| :--- | :--- | :--- |
| Genuine bug, unreachable dead branch, or `MUSTFIX` / `RATCHET_REGRESSION` | Fix directly | `REJECT` |
| Dropped test case, weakened assertion, or accidental `Test*` rename from `main` | Restore (or ask user if removal is intended) | `REJECT` |
| Unnecessary new receiver/param `nil` check not in documented contract | Remove check and its dedicated nil test | `REJECT` |
| Missing test for real contract behavior or boundary input | Add targeted behavioral test or strengthen assertion | `REJECT` |
| Duplicate subtest introduced in the current change with no distinct guarantee | Consolidate or assert distinct concrete output | `REJECT` |
| Compressed literal/assertion harming readability with no clear reason | Expand to multi-line / separate `if` checks | `REJECT` |
| Existing helper in the same module with matching semantics (`Similarity`) | Reuse or parameterize existing helper | `REJECT` |
| Legitimate pre-existing guard, capacity hint (`make(..., 0, cap)`), or equivalent mutant | Keep unchanged; note briefly for review | `PASS` |
| External/OS/platform boundary not worth contorting tests for | Keep unchanged; note briefly for review | `PASS` |
| Subtest guarding a distinct regression axis despite same branch polarity | Keep unchanged; state the guarded invariant | `PASS` |
| Similar AST with intentionally different semantics or decoupled boundary (`Similarity`) | Keep unchanged; state the exact semantic difference | `PASS` |
| Resolving the finding requires deleting a pre-existing test or weakening a pre-existing assertion from `main` | Stop and ask the user first | `NEEDS_USER_APPROVAL` |

## Documenting Intentionally Retained Advisories on PRs

When a PR's sticky `<!-- khi-codequality-report -->` matches the current commit `SHORT_SHA` and lists advisories you intentionally retained:

- Post **at most one** concise, human-readable top-level PR comment per push round (no polling or status-only comments).
- Cite the commit `SHORT_SHA` and list each retained item with its location and the concrete invariant or semantic reason it stays unchanged.
- Write for human reviewers—avoid dumping raw internal logs or agent workflow jargon.

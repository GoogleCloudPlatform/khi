---
name: khi-swarm-workflow
description: >-
  Primary multi-agent swarm workflow for multi-file/multi-package development,
  refactoring, bug fixing, and code-quality verification across KHI (`pkg/`,
  `internal/`, `web/`, `scripts/`). Use when acting as Coordinator or top-level
  task lead in an active swarm to analyze, implement, audit, verify, and prepare
  user-review walkthroughs for changes.
---

# KHI Multi-Agent Swarm Workflow

Use this workflow to coordinate parallel development, refactoring, bug fixing, and quality verification across KHI (`pkg/`, `internal/`, `web/`, `scripts/`).

## Roles and Model Assignments

Pin the exact model below on every `swarm{action: "add"}` call and keep role boundaries clean:

- **Coordinator / Task Lead** (`Gemini 4 Neon (High)`, main workspace or assigned share workspace):
  - Focuses strictly on orchestration: tracks dependencies, dispatches parallel workers, merges `share` branches, and escalates blocking decisions to the user. Delegates deep codebase investigation to Scouts/Planner and file edits to Implementers.
- **Planner** (`Gemini 4 Neon (XHigh)`, `workspace: "inherit"`):
  - Read-only design lead. Fans out parallel **Scouts** (and optional experimental **Implementers** in `workspace: "share"`) to verify invariants and feasibility, kills all helpers before reporting `[done]`, and outputs:
    - Cohesive disjoint-file workstreams (zero overlapping files across parallel Implementers; keep tightly coupled abstractions and tests in one workstream)
    - **`Non-Goals`** (explicitly untouched working algorithms and passing suites) and **1-to-1 change justification** (every edit tied to a concrete bug, rule violation, or verified coverage gap)
    - Explicit behavioral invariants, **State-Transition & Interleaving Contracts** (for concurrent or stateful edits), and regression traps
    - `QUESTIONS_FOR_USER` (only genuine architectural or behavioral forks; otherwise `NONE`)
- **Scout** (`Gemini 4 Hydrogen (High)`, `workspace: "inherit"`):
  - Read-only codebase, caller, test, and spec investigator reporting concrete `file:line` citations.
- **Implementer** (`Gemini 4 Hydrogen (High)`, `workspace: "share"` when parallel / `"inherit"` when solo):
  - Executes one disjoint workstream, follows applicable `.agents/rules/` files, keeps diffs surgical (tying test edits to concrete bugs, coverage gaps, surviving mutants, or reported findings), and prioritizes observable contract tests over chasing 100% line/mutant coverage on defensive paths.
  - Commits on a local branch (`git checkout -b <worker>` + `git add -A && git commit`) when in `share`—or stages with `git add -A` when in `inherit`—before running `make qa-fast BASE=<BASE_REV>` and targeted `go build <pkgs>` / `go test -race -count=1 <pkgs>` / `make test-web`, so new files enter the diff immediately. Whenever `make qa-*` reports any finding, read `.agents/skills/codequality_triage/SKILL.md` and each item's `Manual` at `.agents/skills/codequality_triage/references/<check_id>.md` before editing code or deciding to retain an advisory. In a shared main workspace, leave branch pushes and `jj commit`/`jj new` to the Coordinator so parallel worktrees stay clean.
- **Auditor** (`Gemini 4 Hydrogen (XHigh)`, `workspace: "inherit"`):
  - Read-only triage of `QAReport.advisory[]` (including Decisions findings when `CODEQUALITY_DECISIONS=true`) and assigned scopes. Reads `.agents/skills/codequality_triage/SKILL.md` and each item's `manual` path (`.agents/skills/codequality_triage/references/<check_id>.md`) before issuing `ACTION_REQUIRED` / `NO_ACTION` / `NEEDS_USER_APPROVAL` verdicts, and consults `scripts/codequality/rules/*.yaml` directly when the Decisions API is offline.
- **Verifier** (`Gemini 4 Neon (XHigh)`, `workspace: "inherit"`):
  - Read-only final gate comparing Planner instructions, `Non-Goals`, and invariants against full `git diff <BASE_REV>` and `qa-fast-advisory` signals, outputting `VERDICT: PASS` or `VERDICT: FAIL` (`file:line`).
  - **Disposable Breaker** (`Gemini 4 Hydrogen (High)`, `workspace: "share"`): whenever `git diff <BASE_REV>` touches concurrency/locks/goroutines, stateful/re-entrant APIs (`Start`/`Stop`, repeated `Parse`), `defer`/panic ordering, or non-trivial arithmetic/bounds, Verifier spawns a disposable **Breaker** (staying on the default checkout without creating a merge branch, respecting the `share` codegen boundary, forwarding any `since` floor, and writing `Report ONLY to @<verifier>` so other agents stay asleep).
    - Breaker writes adversarial `go test -race -count=1 <target-pkgs>` falsification probes (blocking fakes during concurrent `Start`/`Stop`, repeated calls and mid-call error rollback, `defer`/panic-vs-`Wait()` order, `MaxInt`/boundary inputs).
    - Verifier kills Breaker unmerged to discard scratch probes, records `Breaker: PASS | FAIL | N/A`, embeds any confirmed reproducer in `VERDICT: FAIL` so the Fix Implementer fixes the bug and commits the regression test, and evaluates committed coverage strictly on committed tests.
  - **Adversarial Verification Lens**: before issuing `VERDICT: PASS`, emit a concise **5-bullet adversarial trace** with concrete `file:line` citations (or `N/A` with justification) plus a 1-line `Breaker: PASS | FAIL | N/A` summary:
    - `[lock/lifecycle]`: lock-release ordering and lifecycle interleaving (`Start`/`Stop`, repeated `Parse`/error state).
    - `[bounds/overflow]`: arithmetic/contract bounds (signed-int overflow, negative inputs, `defer`/panic ordering).
    - `[barrier contention]`: deterministic concurrency synchronization confirming real goroutine contention before release.
    - `[non-short stress & Goodhart]`: full-strength stress preservation, adequate `testing.Short()` contention bounds, coverage of newly added production helpers, genuine contract assertions, guard preservation, and caller alignment.
    - `[scope & diff minimality]`: blocking `FAIL` on `Non-Goal` edits, unrequested features or locks, wholesale rewrites of passing `*_test.go` files, gratuitous `Test*` renames surfaced by `test_removed`, overlapping sibling test harnesses, or test edits untied to concrete bugs, coverage gaps, surviving mutants, or reported findings.
- **Walkthrough Reviewer** (`Gemini 4 Neon (XHigh)`, `workspace: "inherit"`):
  - Strictly read-only on repository files; runs once after Verifier `VERDICT: PASS` to build a user-review checklist comparing the **original verbatim user request**, Planner's decisions/`Non-Goals`/`QUESTIONS_FOR_USER`, external callers, retained advisories, and full `git diff <BASE_REV>`.
  - Drafts `<appDataDir>/brain/<conversation-id>/walkthrough.md` (published by Coordinator as a user-facing artifact outside the git working tree so PR diffs stay clean) covering:
    - `[implicit decisions]`: specs, defaults, error handling, edge-case rules, or API/config behaviors decided without explicit user input (`file:line`, rationale, and alternatives to confirm).
    - `[regression surface]`: caller- or user-visible behavioral shifts (nil/empty/ordering/concurrency/timeout/error semantics), why they appear safe, and exact `file:line` spots warranting human inspection.
    - `[retained advisories & trade-offs]`: `NO_ACTION` uncovered branches/mutants, intentionally retained exported-signature `MUSTFIX` items, and out-of-scope follow-ups.
    - `[manual & unverified boundaries]`: live GCP/external-API, UI/visual, or environment-dependent behaviors outside offline automated tests.
    - `[review guide & verification]`: recommended file reading order and concise summary of executed checks.
  - Emits `STATUS: READY` (surfacing all implicit decisions and trade-offs for user judgment) or `STATUS: BLOCKING_REGRESSION` (`file:line`, strictly for a concrete accidental regression bug missed by Verifier; triggers at most **1** targeted fix + Verifier + fresh Walkthrough Reviewer pass, after which any residual risk is escalated in `walkthrough.md`).

## Rules and Automated Signals

Keep worker briefs concise by pointing workers directly to:

- **Repository Rules**: `.agents/rules/` (`go-coding-rule.md`, `ts-coding-rule.md`, `comment-guideline.md`, `storybook-guideline.md`, `khi-task-rule.md`, `proto-coding-rule.md`, `test-data-rule.md`) and `.agents/skills/backward_compatibility_policy/SKILL.md`.
- **Finding & Advisory Triage Skill & Per-Rule Manuals**: `.agents/skills/codequality_triage/SKILL.md` and `.agents/skills/codequality_triage/references/<check_id>.md` — shared triage workflow and root-cause-grouped remediation manuals for every `codequality` finding.
- **Declarative Decision Rules**: `scripts/codequality/rules/*.yaml` (opt-in via `CODEQUALITY_DECISIONS=true` when API credentials are configured; consulted directly by Auditors offline).
- **Blocking Gates**: `make qa-fast BASE=<BASE_REV>`, `make qa-fast-must BASE=<BASE_REV>`, `make qa-slow-must BASE=<BASE_REV>`, `make pre-commit`, `go build ./...`, targeted `go build <pkgs>` / `go test -race -count=1 <pkgs>`, and `make test-web`.
- **Empty-Tree Full-Package `MUSTFIX` Gate** (package/directory conformance or cleanup tasks): run `go run ./scripts/codequality qa --speed=fast --base=4b825dc642cb6eb9a060e54bf8d69288fbee4904 --paths=<target-paths> --filter=must` alongside `make qa-fast-must BASE=<BASE_REV>` so pre-existing violations above hard limits surface (documenting any exported-signature violations intentionally retained to preserve out-of-scope callers).
- **Advisory JSONs** (input for Auditors and Verifier; pass `--base=<BASE_REV>` so merged commits remain in scope):

```bash
go run ./scripts/codequality qa --base=<BASE_REV> --speed=fast --filter=advisory --format=json
go run ./scripts/codequality qa --base=<BASE_REV> --speed=slow --filter=advisory --format=json
```

## Operational Hygiene

- **Fresh Agents Per Task and Round**: Spawn a fresh agent for every workstream, audit shard, fix round, verification pass, and walkthrough review so each stage begins with clean context.
- **Merge, Kill, Then Delete Branch**: When finishing a `share` worker, verify its commit SHA and run `git merge --no-edit <worker-branch>` in the main workspace before calling `swarm{action: "kill"}` (and `git branch -D <worker-branch>` afterward), because `kill` permanently deletes the `share` workspace and any unmerged commits (Planners/workers spawning helpers also `kill` all helpers before `[done]`; exception: Verifier's disposable `Breaker` is intentionally killed unmerged to discard scratch probes).
- **Share Worktree Codegen Boundary**: `workspace: "share"` omits `.gitignore`d generated/embedded assets (`pkg/generated/zzz_register_inspection.go`, `pkg/server/dist/browser/`, `pkg/model/khifile/v6/style/assets/`). Verify targeted packages (`go build <pkgs>`, `go test -race <pkgs>`) in `share`, and run repo-wide `go build ./...` / `make qa-slow-must` in a generated workspace.
- **Board Discipline**: Because `@name` immediately wakes the named agent regardless of surrounding prose, address only the intended recipient (`Report ONLY to @<lead>`) and omit `@coordinator` or non-target agents from briefs and peer handoffs so idle agents stay asleep. Forward any brief-level `since` floor to helpers, cite `#seq` instead of re-quoting posts, and wait with `swarm_wait(since: <highest_seq_read>)` instead of polling.

## Pipeline

1. **Plan**: Spawn a fresh **Planner** (`Gemini 4 Neon (XHigh)`, `inherit`). Planner fans out parallel **Scouts** (`Gemini 4 Hydrogen (High)`, `inherit`), kills helpers, and outputs cohesive disjoint workstreams, `Non-Goals`, 1-to-1 change justifications, invariants/state-transition contracts, and `QUESTIONS_FOR_USER`. Escalate any non-`NONE` `QUESTIONS_FOR_USER` to the user before editing code.
2. **Parallel Disjoint Implement + Merge/Kill**: Record `BASE_REV=$(git rev-parse HEAD)`. Spawn one fresh **Implementer** (`Gemini 4 Hydrogen (High)`, `share` if >1, `inherit` if solo) per workstream. Each Implementer stages/commits on a local branch before running `make qa-fast BASE=<BASE_REV>` and targeted checks. Coordinator verifies the commit SHA, runs `git merge --no-edit <worker-branch>`, calls `swarm{action: "kill"}`, and runs `git branch -D <worker-branch>`.
3. **Blocking Gates + Capture Advisory JSONs**: In the generated main workspace, run blocking gates (`make qa-fast-must BASE=<BASE_REV>`, empty-tree `MUSTFIX` gate when doing package conformance, `make qa-slow-must BASE=<BASE_REV>` as applicable, `go build ./...`, targeted `go test -race -count=1`, `make test-web`) and capture fast and slow advisory JSONs with `--base=<BASE_REV>`.
4. **Parallel Advisory Audit**: Shard `QAReport.advisory[]` items (and any assigned review scopes) by file or package across fresh **Auditors** (`Gemini 4 Hydrogen (XHigh)`, `inherit`). Collect `ACTION_REQUIRED` / `NO_ACTION` / `NEEDS_USER_APPROVAL` verdicts and `kill` all Auditors.
5. **Targeted Fresh Fix Round (if `ACTION_REQUIRED`)**: Spawn fresh **Implementer(s)** on disjoint scopes; each stages/commits before running `make qa-fast BASE=<BASE_REV>`. Verify SHA, merge, `kill`, and delete the branch, then re-run blocking gates and advisory capture with `BASE=<BASE_REV>`.
6. **Fresh Verifier Gate**: Spawn a fresh **Verifier** (`Gemini 4 Neon (XHigh)`, `inherit`) with Planner instructions, `Non-Goals`, invariants, `git diff <BASE_REV>`, and `qa-fast-advisory` signals; require the 5-bullet adversarial trace with `file:line` citations and 1-line `Breaker:` summary before `VERDICT: PASS`. On `VERDICT: FAIL`, run a fresh fix (preserving any Breaker reproducer as a regression test) + gate + fresh Verifier pass. On `VERDICT: PASS`, `kill` the Verifier.
7. **Fresh Walkthrough Reviewer**: Spawn a fresh **Walkthrough Reviewer** (`Gemini 4 Neon (XHigh)`, `inherit`) with the **verbatim user request**, Planner's plan/`Non-Goals`/`QUESTIONS_FOR_USER`, `git diff <BASE_REV>`, and Auditor/Verifier outcomes. On `STATUS: BLOCKING_REGRESSION` (concrete accidental regression bug only; max **1** bounce), run a fresh fix + gate + fresh Verifier + fresh Walkthrough Reviewer pass. On `STATUS: READY`, `kill` the Walkthrough Reviewer.
8. **Publish `walkthrough.md` & Report to User**: Coordinator writes the Walkthrough Reviewer's checklist to `<appDataDir>/brain/<conversation-id>/walkthrough.md` (outside the git working tree so PR diffs stay clean), then replies concisely linking `walkthrough.md` and highlighting implicit decisions or confirmation items needing user input.

---
name: github-workflow
description: >-
  Manages KHI's end-to-end GitHub and Jujutsu (jj) development workflow:
  workspace isolation, jj change management, local CI-parity quality gates,
  auto-generated bookmark pushes, PR and Issue labeling, stacked PR planning and
  linking, asynchronous CI monitoring and flake reruns, triaging and responding
  to sticky codequality and VRT CI comments, incremental non-squashed fixes,
  review thread replies and resolution, stack rebasing, oldest-to-newest
  conflict resolution, and merge-ready handoff. Use when starting or freezing jj
  changes, resolving conflicts, verifying branch quality, applying GitHub
  type/area/status labels, stacking or rebasing PRs, opening or watching a PR,
  fixing CI failures, addressing codequality CI report comments, replying to and
  resolving review threads, or requesting user merge. Don't use for repositories
  other than KHI (GoogleCloudPlatform/khi) or for publishing Git release tags.
---

# KHI GitHub & Jujutsu (`jj`) Workflow

## Workflow Overview

1. Unless explicitly instructed otherwise, fetch and check out remote `main` from `origin` (`jj git fetch --remote origin`, `jj new main@origin`) and edit changes in your assigned `jj` workspace (`jj describe`), respecting workspace isolation.
2. Verify locally with `make pre-commit` and `make pre-push`, and triage any local `codequality` findings via `codequality-triage`.
3. Decide whether to stack PRs, apply required GitHub labels, push auto-generated `push-*` bookmarks, open PR(s), and link stacks with `gh stack link`.
4. Monitor GitHub Actions and Cloud Build checks asynchronously; rerun transient flakes and diagnose deterministic failures.
5. Inspect and address both the fresh `<!-- khi-codequality-report -->` CI comment (plus `<!-- khi-vrt-report -->` if triggered) and every inline review thread; push non-squashed incremental fixes, cascade-rebase child PRs, post a concise triage response comment when fixes or retained advisories exist, reply to and resolve handled review threads, and re-verify CI.
6. Confirm the merge-readiness gate (all required checks green, fresh `codequality` CI comment fully triaged and answered, zero unresolved review threads) and ask the user to review and merge.

## Core Principles

- **Prefer `jj` over raw `git` and isolate workspaces**: Treat `@` as an in-progress change (`jj describe` updates `@`; `jj new` freezes `@` into `@-` and starts a new empty `@`). Inspecting other workspaces is allowed, but never modify files or commit changes outside your assigned workspace.
- **Let `jj` generate remote bookmark names**: Push with `jj git push -c` so `jj` creates unique `push-{change_id}` bookmarks automatically instead of inventing custom branch names.
- **Two local verification gates**: Run `make pre-commit` while `@` holds edits for fast formatting and static checks, and `make pre-push` before pushing for CI-parity verification scoped to the branch diff.
- **Triage via rule manuals**: Read `.agents/skills/codequality_triage/SKILL.md` and each reported rule's manual before editing code, retaining an advisory, or replying to a report so fixes target root causes rather than workarounds.
- **Label every PR and Issue**: GitHub labels (`type:*`, `area:*`) drive `.github/release.yml` release-note categorization and maintainer triage.
- **Stack when decomposable or dependent**: Break multi-concern or large work into independently buildable stacked PRs, and stack follow-up work on open parent PRs instead of waiting for merge.
- **Inspect `codequality` comments and bot reviews even on green checks**: Advisory signals (`qa-fast-advisory`, `qa-slow-advisory`, Decisions, `Function Similarity`) exit `0` while appearing in `<!-- khi-codequality-report -->`, and `gemini-code-assist[bot]` posts inline comments alongside passing checks.
- **Append incremental commits after push (no squashing)**: Once a PR bookmark is pushed, append child commits (`jj new {pr_bookmark}`) instead of squashing (`jj squash`) because rewriting pushed history obscures round-by-round reviewer diffs and breaks stacked child PRs.
- **Resolve conflicts oldest-to-newest**: When rebasing introduces conflicts, resolve the root-most conflicted commit first (`jj new {conflicted_rev}` -> fix -> test -> `jj squash`) so downstream conflicts clear cleanly.
- **Respond, resolve, and hand off merge to the user**: Address `codequality` CI reports with fixes or a concise triage comment, reply to and resolve every handled review thread, and only ask the user to merge once all required checks and feedback are complete. Never run `gh pr merge` or `gh stack merge` without explicit user instruction.

## Stage 1: Developing in `jj` & Local Verification

Load [Jujutsu operations & conflict resolution](references/jj-operations.md) for workspace isolation rules, bookmark management, and oldest-to-newest conflict resolution.

### Start, Edit, and Format Locally

Confirm a clean working copy, then—unless explicitly instructed otherwise (such as continuing an existing PR branch or stacking on an open parent PR)—fetch and check out remote `main` from `origin` before starting edits. Run `make pre-commit` while `@` still holds your edits:

```bash
jj status
jj git fetch --remote origin
jj new main@origin -m "{type}({scope}): {short_description}"
make pre-commit
```

`make pre-commit` scopes formatting, license headers, and `make qa-fast-must` to modified files in `@`. Pair with targeted tests (for example, `go test -race -count=1 ./pkg/{path}/...`) while iterating.

### Run Pre-Push CI-Parity Verification

Run before freezing or pushing, using `USE_CONTAINER=true` by default so checks run with the builder container's Chrome and toolchain matching Cloud Build CI:

```bash
make pre-push USE_CONTAINER=true
make pre-push BASE={parent_push_bookmark} USE_CONTAINER=true
```

Omit `BASE` for PRs targeting `main`, and pass `BASE={parent_push_bookmark}` for stacked child PRs. The script evaluates `fork_point(BASE | @)..@` (defaulting to `BASE=trunk()`), so it works identically before or after `jj new` and runs only CI suites affected by the diff (matching `.github/workflows/pullrequest.yaml` and `.cloudbuild/github-codequality.yaml`, including unlimited mutants `CODEQUALITY_MAX=0`).

Omit `USE_CONTAINER=true` only when no container runtime is available and Chrome and toolchains are installed directly on the host. Add `CODEQUALITY_SIMILARITY=true` to preview Vertex AI similarity advisories locally.

## Stage 2: Remediating Local `codequality` Findings

Whenever `make qa-*`, `make pre-commit`, `make pre-push`, or `<!-- khi-codequality-report -->` reports any finding, advisory, semantic decision, or `Similarity` match, read `.agents/skills/codequality_triage/SKILL.md` and `.agents/skills/codequality_triage/references/{check_id}.md` for every reported check ID before editing code, retaining an advisory, or commenting on a PR.

Local `make qa-*` text and JSON outputs print each item's `Manual` path directly. Follow the priority order in `codequality-triage` (blocking findings first, then diff advisories, semantic decisions, dynamic coverage/mutation/redundancy, and similarity).

## Stage 3: Stacking, Labeling, Pushing & Opening the PR

### Decide Single PR vs Stacked PRs

Check whether the work splits into independently buildable/testable layers or builds on an open parent PR. When stacking applies, load the [stacked PR workflow](references/stacked-prs.md) for decomposition criteria, `## Stack` descriptions, `gh stack link` commands, cascade rebasing, and post-squash merge rebasing.

### Select Required GitHub Labels

Load the [GitHub label rules](references/github-labels.md) before opening or editing any PR or Issue. Every PR requires exactly one `type:*` label and one or more matching `area:*` labels; never apply maintainer-only (`review:done`) or issue-lifecycle (`status:*`) labels to a PR.

### Freeze, Push Auto-Generated Bookmark, and Open PR

```bash
make pre-commit
make pre-push USE_CONTAINER=true
jj describe -m "{type}({scope}): {concise_summary}"
jj new
jj git push -c @-
```

Open the PR on `GoogleCloudPlatform/khi` with required `--label` flags and a body containing `## Summary` and `## Verification` (plus `## Stack` for stacked PRs):

```bash
gh pr create --repo GoogleCloudPlatform/khi --base main --head {push_bookmark} --label "{type_label},{area_labels}" --title "{type}({scope}): {concise_summary}" --body-file {scratch_body_file}
```

For stacked PRs, push each layer (`jj git push -c {rev1} -c {rev2}`), pass `--base {parent_push_bookmark}` on child PRs, and link the opened PRs bottom-to-top using `gh stack link {pr1} {pr2}` (see [stacked PR workflow](references/stacked-prs.md)).

## Stage 4: Asynchronous CI Monitoring & Failure Triage

### CI Timing Tiers & Required Checks

The `main` and `epic/*` branch ruleset requires `backend-tests`, `frontend-tests`, `build-frontend (prod)`, `build-frontend (dev)`, `license-header-check`, and `cloudbuild-gate`.

| Check Group | Runner | Typical Duration | Notes |
| :--- | :--- | :--- | :--- |
| `PR Tests/*` & `CodeQL/*` | GitHub Actions | ~1-6m | Markdownlint, licenses, proto, Go/web lint, builds, tests, security |
| `github-codequality` | Cloud Build | ~6-30m | Differential AST, coverage, unlimited mutation, redundancy, similarity, and sticky report |
| `github-vrt` | Cloud Build | ~5-15m | Visual regression diff and sticky VRT comment on frontend changes |
| `github-deploy-ondemand` | Cloud Build | ~15-65m | Preview container image build and deployment |
| `cloudbuild-gate` | GitHub Actions | Synced on Cloud Build completion | Required ruleset gate aggregating `github-codequality` and `github-deploy-ondemand` |

### Watch Checks Asynchronously

Run `--watch --fail-fast` in a non-blocking background task (avoid shell `sleep` loops) so execution wakes on the first failure instead of waiting for `github-deploy-ondemand`:

```bash
gh pr checks {pr_number} --repo GoogleCloudPlatform/khi --watch --fail-fast --interval 30
```

Exit codes: `0` (all passed), `1` (at least one failed), `8` (pending without `--watch`).

### Resolve Current PR `HEAD` and Inspect Failing Logs

Whenever `--watch` wakes on a failure or `PR Tests/*` and `github-codequality` complete, inspect the PR head commit and check statuses:

```bash
gh pr view {pr_number} --repo GoogleCloudPlatform/khi --json headRefOid,statusCheckRollup,reviews,comments
```

Record `{head_sha}` (`headRefOid`) and its 12-character prefix `{short_sha}`.

- **GitHub Actions (`PR Tests/*`, `CodeQL/*`, `Code Quality PR Comment`, `cloudbuild-gate`)**: Extract `{run_id}` from `detailsUrl` (`.../actions/runs/{run_id}/job/...`) and read failed logs:

  ```bash
  gh run view {run_id} --repo GoogleCloudPlatform/khi --log-failed
  ```

- **Cloud Build (`github-codequality`, `github-deploy-ondemand`, `github-vrt`)**: Inspect the check run output tail first, and fetch full logs from Cloud Build when truncated:

  ```bash
  gh api "repos/GoogleCloudPlatform/khi/commits/{head_sha}/check-runs" --jq '.check_runs[] | select(.name | startswith("github-codequality")) | .output.text'
  gcloud builds log {build_id} --region=asia-northeast1 --project=kubernetes-history-inspector
  ```

  Extract `{build_id}` from `detailsUrl` (`.../builds;region=asia-northeast1/{build_id}?project=...`).

### Rerun Transient Flakes vs Fix Deterministic Failures

Classify the failure from the logs before editing code:

- **Rerun CI (transient infrastructure flake)**: External network or registry failures (`npm ci` 5xx/timeout, `apt-get` mirror error, `go mod download` timeout, image pull error), Cloud Build preemption, transient Vertex AI or GitHub API `429`/`502`/`503`/`504`, or an isolated headless browser disconnect on unmodified specs that pass locally.
- **Fix locally (deterministic failure)**: Compile, format, lint, license header, proto, test assertion, AST budget, uncovered line, or surviving mutant failures — proceed to Stage 5.

Cap transient retries at **2 attempts** per check on the same `{head_sha}`:

- **GitHub Actions (failed jobs only)**:

  ```bash
  gh run rerun {run_id} --repo GoogleCloudPlatform/khi --failed
  ```

  Pass `--failed` (or look up `databaseId` via `gh run view {run_id} --repo GoogleCloudPlatform/khi --json jobs --jq '.jobs[] | {name, databaseId}'`) rather than passing the browser URL's `/job/{number}` directly to `--job`, because GitHub rejects browser job numbers with `404 NOT FOUND`.

- **Cloud Build check run (targeted rerequest)**:

  ```bash
  gh api "repos/GoogleCloudPlatform/khi/commits/{head_sha}/check-runs" --jq '.check_runs[] | select(.name | startswith("github-codequality")) | {id, name, conclusion}'
  gh api --method POST "repos/GoogleCloudPlatform/khi/check-runs/{check_run_id}/rerequest"
  ```

  Use `/gcbrun` (`gh pr comment {pr_number} --repo GoogleCloudPlatform/khi --body "/gcbrun"`) only if the Cloud Build check run never started (missed webhook) or `rerequest` leaves no build running, because `/gcbrun` re-triggers every Cloud Build PR check including `github-deploy-ondemand`.

After triggering a rerun, return to `--watch` monitoring. If the check fails identically after 2 transient retries, treat it as a deterministic bug or ask the user.

## Stage 5: Addressing `codequality` CI Comments, Review Threads & Incremental Fixes

### 1. Inspect, Triage, and Respond to `<!-- khi-codequality-report -->` (and VRT) CI Comments

Load the [codequality CI comment guide](references/codequality-comment.md) to wait for comment freshness (`Commit: {short_sha}`), fetch the full `<!-- khi-codequality-report -->` body, triage every finding/advisory/decision/`Function Similarity` match via `codequality-triage` manuals, and post the structured `### Quality Report Triage ({short_sha})` PR response comment (and check `<!-- khi-vrt-report -->` on frontend PRs).

### 2. Inspect, Evaluate, Reply to, and Resolve Inline Review Threads

Load the [review thread resolution guide](references/review-threads.md) to query all GraphQL `reviewThreads` (including `id` and `isResolved`), evaluate bot (`gemini-code-assist[bot]`) and human comments, and reply + resolve handled threads atomically.

### 3. Batch Fixes into One Non-Squashed Incremental Commit

Combine all deterministic CI fixes, actionable `codequality` report fixes, and accepted review fixes from the current round into one child commit without squashing:

```bash
jj new {pr_bookmark}
make pre-commit
make pre-push USE_CONTAINER=true
jj describe -m "fix({scope}): address CI, codequality, and review feedback"
jj bookmark move {pr_bookmark} --to @
jj git push --tracked
jj new
```

For stacked child PRs, pass `BASE={parent_push_bookmark}` to `make pre-push`. If child PRs are stacked on top of `{pr_bookmark}`, cascade-rebase them linearly (`jj rebase -s {first_commit_of_child_pr} -d {pr_bookmark}`) and resolve any conflicts oldest-to-newest before pushing (see [stacked PR workflow](references/stacked-prs.md) and [Jujutsu operations & conflict resolution](references/jj-operations.md)).

### 4. Re-Verify & Escalation Stop Conditions

After pushing `{new_short_sha}`, reply to and resolve all addressed inline review threads, then return to Stage 4 to monitor CI and inspect the refreshed `<!-- khi-codequality-report -->` matching `{new_short_sha}` (posting a single concise `### Quality Report Triage ({new_short_sha})` comment summarizing fixes and any retained advisories).

Pause automated retries and ask the user immediately when:

- Automated fix rounds reach **3 pushes** (or transient reruns reach **2 retries** on the same commit) without passing.
- A check fails from persistent external issues (`cla/google`, Cloud Build IAM/quota errors, prolonged GitHub/GCP outages).
- Resolving a finding requires **deleting pre-existing test cases or narrowing pre-existing assertions from `main`**, because removing regression tests carries high risk without explicit user approval.
- Resolving a comment or failure requires an architectural change, an unresolved design disagreement with a human reviewer, or a `.khi` file backward-compatibility decision.

## Stage 6: Merge Readiness Gate & User Handoff

Before asking the user to merge, verify every item in this gate on the latest `{head_sha}`:

- [ ] Worked strictly inside your assigned workspace and resolved any `jj` conflicts (`jj log -r 'conflicts()'` is empty).
- [ ] All required checks are green (`backend-tests`, `frontend-tests`, `build-frontend (prod)`, `build-frontend (dev)`, `license-header-check`, `github-codequality`, and `cloudbuild-gate` including `github-deploy-ondemand`, plus `github-vrt` when triggered).
- [ ] The sticky `<!-- khi-codequality-report -->` footer matches `{short_sha}`, every blocking/actionable item is fixed, and any retained advisories, decisions, or similarity matches are explained in a concise `### Quality Report Triage ({short_sha})` PR comment.
- [ ] Zero unresolved review threads remain (`reviewThreads` query returns no `isResolved == false` threads).
- [ ] PR labels follow [GitHub label rules](references/github-labels.md) (one `type:*`, matching `area:*`, and no restricted labels).
- [ ] If stacked, all PRs are linked with `gh stack link` and every layer up to the top ready PR passes this gate.

Once every box is checked, report the PR URL(s) (bottom-to-top if stacked), commit `{short_sha}`, check results, `codequality` triage outcome, and resolved review threads to the user, and explicitly ask them to review and merge. Do not merge PRs automatically unless the user explicitly instructs you to merge.

## Bundled References

- [Jujutsu operations & conflict resolution](references/jj-operations.md) — Workspace isolation, `jj` change lifecycle (`describe` vs `new`), auto-generated `push-*` bookmarks, bookmark advancement, and oldest-to-newest conflict resolution.
- [GitHub label rules](references/github-labels.md) — PR and Issue label taxonomy (`type:*`, `area:*`, `status:*`), path-to-area mapping, release-note linkage, restricted labels, and `gh` label commands.
- [Stacked PR workflow](references/stacked-prs.md) — Stack decomposition criteria, linear `jj` stack graph, `gh pr create --base` + `gh stack link` commands, bottom-up CI/review cascade rebasing, and post-squash merge rebasing.
- [Codequality & VRT CI comment response](references/codequality-comment.md) — Freshness verification (`Commit: {short_sha}`), fetching `<!-- khi-codequality-report -->` and `<!-- khi-vrt-report -->`, triaging blocking/advisory/decision/similarity items via `codequality-triage`, and posting the `### Quality Report Triage ({short_sha})` PR comment.
- [Review thread resolution](references/review-threads.md) — GraphQL `reviewThreads` inspection, bot/human triage rules, atomic reply and `resolveReviewThread` mutations, and zero-unresolved verification.

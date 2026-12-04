---
name: pr-quality-ci
description: >-
  Runs KHI pre-push code quality gates with Cloud Build CI parity, creates or
  updates GitHub Pull Requests, monitors GitHub Actions and Cloud Build checks
  asynchronously, reruns transient CI failures, triages sticky codequality
  reports and automated/human review comments, pushes incremental jj fix
  commits, and posts review replies and PR summary comments. Use when verifying
  code quality before pushing, creating a PR, watching PR CI, rerunning or
  fixing CI failures, or addressing PR review and codequality advisories.
---

# KHI Code Quality & PR CI Workflow

This guide defines the end-to-end workflow for running local CI-parity checks and monitoring, rerunning, repairing, and commenting on GitHub Pull Requests in Kubernetes History Inspector (KHI).

Follow the `jj-workflow` skill for Jujutsu branch, stack, and conflict mechanics. Follow `.agents/rules/go-coding-rule.md`, `.agents/rules/ts-coding-rule.md`, and `.agents/rules/proto-coding-rule.md` for language guidelines.

---

## 1. Core Principles

- **Two Commands Cover Local Verification**: Use `make pre-commit` for fast inner-loop formatting and static checks on `@`, and `make pre-push` before pushing for full CI-parity verification scoped to changed branch files.
- **Address Root Causes via Triage Manuals**: Whenever `make qa-*` or `<!-- khi-codequality-report -->` reports a finding or advisory, follow `.agents/skills/codequality_triage/SKILL.md` and the rule's manual to fix root causes cleanly or document legitimate retentions.
- **Inspect Advisories and Bot Reviews Even on Green Checks**: Advisory signals (`qa-fast-advisory`, `qa-slow-advisory`, `Similarity`) exit `0` while appearing in JSON and `<!-- khi-codequality-report -->`, and `gemini-code-assist[bot]` posts inline review comments alongside passing checks. Inspect both once CI finishes.
- **Incremental Commits After Push**: Once a PR bookmark is pushed, append child commits (`jj new <pr-bookmark>`) instead of squashing (`jj squash`), because squashing rewrites pushed history, obscures round-by-round reviewer diffs, and breaks stacked child PRs.

---

## 2. Stage 1: Local Verification (`make pre-commit` & `make pre-push`)

### 1. Inner-Loop Auto-Format & Static Check (`make pre-commit`)

Run while `@` holds active edits (before `jj new`):

```bash
make pre-commit
```

- Automatically scopes formatting, license headers, and `make qa-fast-must` to modified files in `@`. Pair with targeted unit tests (e.g., `go test ./pkg/path/to/pkg/...`) while iterating.

### 2. Pre-Push Full CI-Parity Gate (`make pre-push`)

Run before `jj git push`:

```bash
# Standard PR targeting main:
make pre-push

# Stacked child PR targeting a parent PR bookmark:
make pre-push BASE=<parent-push-bookmark>
```

- Evaluates the full branch diff (`fork_point(BASE | @)..@`, defaulting to `BASE=trunk()`), so it works identically before or after `jj new`.
- Runs only the CI suites affected by the diff (matching `.github/workflows/pullrequest.yaml` and `.cloudbuild/github-codequality.yaml`), including differential `qa-slow` with unlimited mutants (`CODEQUALITY_MAX=0`).
- Optional overrides: add `USE_CONTAINER=true` when Chrome lives inside the builder container, or `CODEQUALITY_SIMILARITY=true` to preview Vertex AI similarity advisories locally.

---

## 3. Stage 2: Remediating `codequality` Findings

> [!IMPORTANT]
> **Triage Read Gate**: Whenever `make qa-*`, `make pre-commit`, `make pre-push`, or `<!-- khi-codequality-report -->` reports any finding, advisory, semantic decision, or `Similarity` match, read `.agents/skills/codequality_triage/SKILL.md` and the per-rule manual at `.agents/skills/codequality_triage/references/<check_id>.md` for every reported check ID before editing code, retaining an advisory, or replying to the report.

Local `make qa-*` text and JSON outputs print each item's `Manual` path directly. Follow the priority order and root-cause guidance in each manual (blocking findings first, then diff advisories, semantic decisions, dynamic coverage/mutation/redundancy, and similarity).

---

## 4. Stage 3: Creating the PR & Asynchronous CI Monitoring

### Pushing & Opening the Pull Request

Verify, freeze, and push an auto-generated `push-*` bookmark per `jj-workflow`:

```bash
make pre-commit
make pre-push
jj describe -m "feat(scope): concise summary"
jj new
jj git push -c @-
```

Create the PR on `GoogleCloudPlatform/khi` (`--base main` for root PRs, or `--base <parent-push-bookmark>` for stacked PRs) with `## Summary` and `## Verification` sections:

```bash
gh pr create --repo GoogleCloudPlatform/khi \
  --base main \
  --head <push-bookmark> \
  --title "feat(scope): concise summary" \
  --body-file <scratch-body-file>
```

### CI Timing Tiers

| Check Group | Runner | Typical Duration | Notes |
| :--- | :--- | :--- | :--- |
| `PR Tests/*` & `CodeQL/*` | GitHub Actions | ~1–6m | Markdownlint, licenses, proto, Go/web lint, builds, tests, security |
| `github-codequality` | Cloud Build | ~6–30m | Differential AST, coverage, unlimited mutation, redundancy, similarity + sticky report |
| `github-deploy-ondemand` | Cloud Build | ~15–65m | Preview container image build and deployment |

### Asynchronous Monitoring

Watch checks in the background with `--fail-fast` (using non-blocking background tasks or native timers instead of shell `sleep` polling) so execution wakes on the first failure without waiting for `github-deploy-ondemand`:

```bash
gh pr checks <pr_number> --repo GoogleCloudPlatform/khi --watch --fail-fast --interval 30
```

- Exit codes: `0` (all passed), `1` (at least one failed), `8` (pending without `--watch`).

---

## 5. Stage 4: Failure Triage, Transient CI Re-Runs & Review Inspection

Whenever `--watch` wakes on a failure OR `PR Tests/*` and `github-codequality` complete:

### 1. Resolve Current PR `HEAD` Commit

```bash
gh pr view <pr_number> --repo GoogleCloudPlatform/khi --json headRefOid,statusCheckRollup,reviews,comments
```

Record `HEAD_SHA` (`headRefOid`) and its 12-character prefix `SHORT_SHA` (`${HEAD_SHA:0:12}`).

### 2. Inspect Failing Logs

- **GitHub Actions (`PR Tests/*`, `CodeQL/*`, `Code Quality PR Comment`)**:
  Extract `<run_id>` from `detailsUrl` (`.../actions/runs/<run_id>/job/...`) and read failed logs:

  ```bash
  gh run view <run_id> --repo GoogleCloudPlatform/khi --log-failed
  ```

- **Cloud Build (`github-codequality`, `github-deploy-ondemand`)**:
  1. Read the Check Run output tail from GitHub:

     ```bash
     gh api "repos/GoogleCloudPlatform/khi/commits/${HEAD_SHA}/check-runs" \
       --jq '.check_runs[] | select(.name | startswith("github-codequality")) | .output.text'
     ```

  2. When full logs are needed, extract `<build_id>` from `detailsUrl` (`.../builds;region=asia-northeast1/<build_id>?project=...`) and run:

     ```bash
     gcloud builds log <build_id> --region=asia-northeast1 --project=kubernetes-history-inspector
     ```

### 3. Re-Run Transient Failures vs Fix Deterministic Failures

Classify the failure from the logs before editing code:

- **Re-run CI (transient / infrastructure flake)** when logs show external network or registry failures (`npm ci` 5xx/timeout, `apt-get` mirror failure, `go mod download` timeout, image pull error), Cloud Build runner preemption, transient Vertex AI / GitHub API `429`/`502`/`503`/`504` errors, or an isolated headless browser disconnect on unmodified specs that pass locally.
- **Fix locally (deterministic failure)** for compile, format, lint, license header, proto, test assertion, AST budget, uncovered line, or surviving mutant failures — proceed to Stage 5.

Cap transient retries at **2 attempts** per check on the same `HEAD_SHA`:

- **GitHub Actions Re-Run (Failed Jobs Only)**:

  ```bash
  gh run rerun <run_id> --repo GoogleCloudPlatform/khi --failed
  ```

  > [!NOTE]
  > When re-running a GitHub Actions job, pass `--failed` (or look up `databaseId` via `gh run view <run_id> --repo GoogleCloudPlatform/khi --json jobs --jq '.jobs[] | {name, databaseId}'`) instead of passing the browser URL's `/job/<number>` directly to `--job`, because GitHub rejects browser job numbers with `404 NOT FOUND`.

- **Cloud Build Check Run Re-Run (Targeted)**:
  Look up `<check_run_id>` on `HEAD_SHA` and re-request only that check run:

  ```bash
  gh api "repos/GoogleCloudPlatform/khi/commits/${HEAD_SHA}/check-runs" \
    --jq '.check_runs[] | select(.name | startswith("github-codequality")) | {id, name, conclusion}'

  gh api --method POST "repos/GoogleCloudPlatform/khi/check-runs/<check_run_id>/rerequest"
  ```

  - **Fallback (`/gcbrun`)**: Post `/gcbrun` (`gh pr comment <pr_number> --repo GoogleCloudPlatform/khi --body "/gcbrun"`) only if a Cloud Build Check Run was absent (missed webhook) or `rerequest` leaves no new build running, because `/gcbrun` re-triggers all Cloud Build PR checks including `github-deploy-ondemand`.

After triggering a re-run, return to Stage 3 monitoring. If the check fails identically after 2 transient retries, treat it as a deterministic bug or ask the user.

### 4. Verify Sticky `codequality` Report Freshness

> [!WARNING]
> **Stale Sticky Comment Race**: `.github/workflows/codequality-comment.yaml` runs ~15–45 seconds *after* `github-codequality` completes. On multi-commit PRs, `<!-- khi-codequality-report -->` shows the previous commit's report until refreshed. Confirm the footer contains ``Commit: `<SHORT_SHA>` `` before triaging it.

Once the sticky comment matches `SHORT_SHA`, inspect every section (Go/TS findings, semantic decisions, and `Similarity` matches) and read `.agents/skills/codequality_triage/SKILL.md` plus each reported rule's `references/<check_id>.md` before editing code or replying.

### 5. Inspect Inline Review Comments (`gemini-code-assist[bot]` & Reviewers)

```bash
gh api "repos/GoogleCloudPlatform/khi/pulls/<pr_number>/comments"
```

Evaluate every bot or human comment critically against KHI's architecture and rules:

- **Accept & fix** genuine bugs, edge cases, UTF-8/rune slicing bugs, missing error handling, or clear simplifications.
- **Decline & explain** suggestions that conflict with KHI conventions (for example, adding defensive `nil` fallbacks or compatibility shims to internal code, which `backward-compatibility-policy` replaces with direct caller updates).

---

## 6. Stage 5: Automated Code Fix, Incremental Push & PR Commenting

### 1. Push Fixes as an Incremental Commit

Batch all deterministic CI fixes, valid review fixes, and actionable advisory fixes from the current round into one incremental commit:

```bash
# 1. Create a new child commit on top of the PR bookmark
jj new <pr-bookmark>

# 2. Edit files to resolve all triaged issues

# 3. Auto-format active changes and run full CI-parity verification
make pre-commit
make pre-push          # or: make pre-push BASE=<parent-push-bookmark>

# 4. Describe the commit and advance the PR bookmark
jj describe -m "fix(scope): address CI and review feedback"
jj bookmark move <pr-bookmark> --to @

# 5. If child PRs are stacked on top of <pr-bookmark>, cascade rebase linearly:
# jj rebase -s <first-commit-of-child-pr> -d <pr-bookmark>

# 6. Push the updated bookmark and leave @ on a clean working copy
jj git push --tracked
jj new
```

### 2. Reply to Review Threads & Post Concise PR Comments

Keep every GitHub comment short, scannable, and written strictly for human reviewers in plain engineering prose:

- **Inline Review Thread Replies**:
  Reply directly on each addressed or declined thread (`<comment_id>` from `pulls/<pr_number>/comments`):

  ```bash
  gh api "repos/GoogleCloudPlatform/khi/pulls/<pr_number>/comments/<comment_id>/replies" \
    -f body="Fixed in \`<new_short_sha>\`: <concise explanation of the fix>."
  ```

  When declining a comment, state the invariant or KHI policy clearly on the same thread.

- **Top-Level PR Summary Comment**:
  Post at most one brief top-level comment per push round (`gh pr comment <pr_number> --repo GoogleCloudPlatform/khi --body-file <scratch-comment-file>`) only when:
  1. **Automated CI Code Repair**: Summarize which check failed, the root cause, and the fix pushed in `` `<new_short_sha>` ``.
  2. **Retained Sticky Report Advisories**: When `<!-- khi-codequality-report -->` lists `Similarity` matches or advisories intentionally retained on `SHORT_SHA`, state in one crisp sentence per item why it stays unchanged so human reviewers have immediate context.

### 3. Re-Verify & Escalation Stop Conditions

After pushing `<new_short_sha>`, return to **Stage 3** to monitor CI.

Pause automated retries and ask the user immediately when:

- Automated fix rounds reach **3 pushes** (or transient re-runs reach **2 retries** on the same commit) without passing.
- A check fails from persistent external issues (`cla/google`, Cloud Build IAM/quota errors, prolonged GitHub/GCP outages).
- Resolving a finding requires **deleting pre-existing test cases or narrowing pre-existing assertions from `main`**, because removing regression tests carries high risk without explicit user approval.
- Resolving a comment or failure requires an architectural change or `.khi` file backward-compatibility decision.

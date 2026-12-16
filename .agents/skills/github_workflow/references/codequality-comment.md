# Handling `codequality` and VRT Sticky CI Comments

During `github-codequality` on Cloud Build, `scripts/run-codequality-ci.sh` evaluates Declarative Gemini Decisions (via Vertex AI) alongside the Go/TypeScript checks and embeds the combined report in the Check Run log envelope. After `github-codequality` finishes, `.github/workflows/codequality-comment.yaml` extracts that envelope and updates a single sticky issue comment marked with `<!-- khi-codequality-report -->`. Because it is a top-level issue comment (not an inline review thread), it cannot be resolved via `resolveReviewThread` — instead, you must triage every item, push fixes when actionable, and post a concise PR triage response comment whenever fixes or retained advisories exist.

## Step 1: Wait for Freshness and Fetch the Sticky Comment

`codequality-comment.yaml` runs ~15-45 seconds *after* `github-codequality` completes. On multi-commit PRs, the sticky comment shows the previous commit's report until that workflow finishes.

Fetch the sticky comment body:

```bash
gh api --paginate "repos/GoogleCloudPlatform/khi/issues/{pr_number}/comments" --jq '.[] | select(.body | contains("<!-- khi-codequality-report -->")) | .body'
```

Verify the footer at the bottom of the comment matches your current 12-character `{short_sha}`:

```text
_Commit: `{short_sha}` · [Cloud Build Logs](...)_
```

If the footer still shows an older commit, check the `Code Quality PR Comment` GitHub Actions run (`gh pr checks {pr_number} --repo GoogleCloudPlatform/khi`) and wait for it to complete before triaging.

### Fallback Body Gotcha

If Cloud Build exited before `codequality` emitted its report envelope (for example, compilation or test setup failed), the sticky comment displays a fallback message (`Cloud Build exited before codequality finished emitting its report`) instead of rule tables. Follow the Cloud Build Logs URL (or run `gcloud builds log {build_id} --region=asia-northeast1 --project=kubernetes-history-inspector`) to diagnose the underlying failure.

## Step 2: Read Every Section and Open `codequality-triage` Manuals

Inspect every section of the sticky comment even when the header shows `✅ PASS`:

1. **Blocking Findings**: Any `MUSTFIX`, `RATCHET_REGRESSION`, `directive`, Go conventions, or unused-export violations.
2. **Quality Rule Violations (`[Q1]`, `[Q2]`, ...)**: Fast diff advisories (`advisorycheck`) and dynamic coverage, mutation, and redundancy advisories (`func_uncovered_lines`, `func_surviving_mutants`, `test_redundancy`).
3. **Declarative Semantic Decisions (`[D1]`, ...)**: Semantic findings emitted by `github-codequality` (Go/TS comment-logic alignment, naming, refactor safety, test quality).
4. **Function Similarity**: `function_similarity` matches flagged against the repository corpus.

**Mandatory Triage Read Gate**: Collect every distinct `{check_id}` appearing in the report and read `.agents/skills/codequality_triage/SKILL.md` plus `.agents/skills/codequality_triage/references/{check_id}.md` before editing code, deciding to retain an advisory, or writing a PR comment.

## Step 3: Classify Every Item (`Fix`, `Retain`, or `Ask User`)

Match each reported item against its manual's cause groups and apply the priority order in `codequality-triage`:

| Outcome | When to Apply | Required Action |
| :--- | :--- | :--- |
| **`Fix`** | Blocking finding, genuine bug, dead branch, missing observable contract test, weakened assertion, unintended deletion/rename, speculative nil check, or reusable shared helper | Batch into the current round's incremental `jj` fix commit, verify locally (`make pre-commit` + `make pre-push USE_CONTAINER=true`), push `{new_short_sha}`, and wait for the refreshed `<!-- khi-codequality-report -->` matching `{new_short_sha}` |
| **`Retain`** | Legitimate pre-existing guard, capacity pre-allocation, equivalent performance/caching mutant, GC zeroing, sealed-interface guard, platform-only boundary, deliberate isolation subtest, or similar AST with distinct semantics/intentional decoupling | Keep code intact and record `{file}:{line}`, `{check_id}`, and one plain-English sentence explaining the concrete invariant |
| **`Ask User`** | Fixing requires deleting a pre-existing test case from `main`, narrowing a pre-existing assertion from `main`, changing an exported signature that impacts out-of-scope callers, or altering `.khi` compatibility | Stop automated edits and escalate to the user before proceeding |

## Step 4: Post a Concise PR Response Comment

Post **at most one** top-level response comment per push round (`gh pr comment`) once the latest `{short_sha}` report is fresh and triaged, whenever either condition holds:

- You pushed an incremental commit fixing CI or `codequality` findings (summarize the failure/findings fixed in `` `{new_short_sha}` ``).
- One or more advisories, semantic decisions, or `Function Similarity` matches remain intentionally retained on the latest `` `{short_sha}` ``.

If the latest report has zero blocking findings, zero advisories, zero decisions, zero similarity matches, and no CI repair occurred, skip posting an extra comment.

Write the comment to a scratch file outside the repository in plain, human-first engineering prose (never reference internal `.agents/skills/...` paths), following this structure:

```markdown
### Quality Report Triage (`{short_sha}`)

Addressed in `{short_sha}`: {concise_summary_of_fixes_and_metric_improvements}.

Retained advisories on `{short_sha}`:
- `{file}:{line}` (`{check_id}`): {one_sentence_concrete_invariant_or_rationale}.
- `{file}:{line}` (`{check_id}`): {one_sentence_concrete_invariant_or_rationale}.
```

Post the comment:

```bash
gh pr comment {pr_number} --repo GoogleCloudPlatform/khi --body-file {scratch_comment_file}
```

When a fix commit triggers a new `<!-- khi-codequality-report -->`, wait for the refreshed report matching `{new_short_sha}` before posting the final triage comment so line numbers, metrics, and remaining advisories accurately match `HEAD`.

## Frontend VRT Sticky Comment (`<!-- khi-vrt-report -->`)

On PRs that trigger `github-vrt`, `.github/workflows/vrt-comment.yaml` posts or updates a sticky comment marked with `<!-- khi-vrt-report -->`:

```bash
gh api --paginate "repos/GoogleCloudPlatform/khi/issues/{pr_number}/comments" --jq '.[] | select(.body | contains("<!-- khi-vrt-report -->")) | .body'
```

Verify its footer matches `{short_sha}`. If visual diffs appear:

- Fix unintended UI regressions in an incremental `jj` commit and re-verify.
- If the visual change is intentional, confirm the diff matches the PR's stated UI goal and note it clearly in your PR summary or handoff report to the user.

# GitHub Label Rules for KHI Pull Requests & Issues

Labels on `GoogleCloudPlatform/khi` drive automated release notes (`.github/release.yml`) and maintainer triage. Unlabeled PRs fall into the generic "Other Changes" bucket during releases and lose area visibility.

## Pull Request Labeling Rules

Attach labels to every PR at creation time (`gh pr create --label ...`) or immediately afterward (`gh pr edit --add-label ...`):

1. **Exactly one `type:*` label**: Pick the primary intent of the PR.
2. **One or more `area:*` labels**: Attach every area whose owned paths the PR modifies.
3. **Optional `dependencies` label**: Add only when the PR updates dependency manifests or lockfiles (`go.mod`, `go.sum`, `web/package-lock.json`, or GitHub Actions pins).

Do not invent new label names. If unsure whether a label exists, inspect the repository catalog first:

```bash
gh label list --repo GoogleCloudPlatform/khi --limit 100
```

### `type:*` Labels (Pick 1)

| Label | Commit Prefix | `.github/release.yml` Category | Use When |
| :--- | :--- | :--- | :--- |
| `type:feature` | `feat(...)` | New features | Adding user-visible or agent/MCP capabilities |
| `type:bug` | `fix(...)` | Bug Fixes | Fixing incorrect behavior, crashes, or regressions |
| `type:perf` | `perf(...)` | Performance Improvements | Optimizing latency, throughput, or memory usage |
| `type:refactor` | `refactor(...)` | Refactoring | Restructuring code without intended behavioral change |
| `type:docs` | `docs(...)` | Documentation | Updating documentation, guides, or agent docs only |
| `type:test` | `test(...)` | Other Changes | Adding or improving test harnesses, helpers, or unit/VRT tests |
| `type:chore` | `chore(...)`, `ci(...)`, `build(...)` | Maintenance | Maintenance, tooling, CI workflow, or dependency chores |

When a PR mixes minor cleanup with a feature or bug fix, choose the primary user-impacting `type:*` label (`type:feature` or `type:bug`) rather than attaching multiple `type:*` labels.

### `area:*` Labels (Pick 1 or More)

| Label | Primary Repository Paths | Scope |
| :--- | :--- | :--- |
| `area:backend-core` | `cmd/`, `pkg/core/`, `pkg/server/`, `pkg/api/`, `pkg/common/`, `pkg/parameters/`, `pkg/task/core/`, `pkg/task/inspection/inspectioncore/`, `pkg/model/` (except `khifile/`), `pkg/testutil/`, `pkg/web/`, `proto/` | Core backend frameworks, DAG task runner, MCP/HTTP server API, shared Go models |
| `area:backend-parser` | `pkg/task/inspection/common/`, `pkg/task/inspection/googlecloud/`, `pkg/task/inspection/oss/` | Log parsers, log queries, and log-to-timeline mapper tasks |
| `area:frontend` | `web/`, `proto/` (when changing UI/server contract) | Angular web application, timeline renderer, UI components, Storybook/VRT |
| `area:khifile` | `pkg/model/khifile/` | `.khi` file format, serialization, compression, and schema |
| `area:cicd` | `.github/`, `.cloudbuild/` | GitHub Actions workflows, Cloud Build configs, release pipelines (maps to CI/CD in `.github/release.yml`) |
| `area:devenv` | `Makefile`, `scripts/`, `.golangci.yaml`, `.markdownlint-cli2.yaml`, `.node-version`, `buf*.yaml` | Development environment, Makefile targets, linters, `scripts/codequality`, build tooling (maps to Development Environment in `.github/release.yml`) |
| `area:agent` | `.agents/`, `plugins/`, `GEMINI.md`, `**/GEMINI.md` | AI agent skills, rules, MCP investigation workflows, and plugin manifests |

Special cases:

- **Shared contracts (`proto/`)**: Attach both `area:backend-core` and `area:frontend` when generated backend and frontend code both change.
- **Docs-only PRs (`docs/`)**: Attach `type:docs` and the matching `area:*` if the doc targets a specific subsystem (for example, `area:agent` or `area:backend-parser`); omit `area:*` only if the change is strictly repository-wide general documentation (such as top-level `README.md` or `docs/en/guide/`).

### Restricted Labels on Agent-Authored PRs

Do not attach these labels when creating or updating a PR as an agent:

| Label | Why Restricted |
| :--- | :--- |
| `review:done` | Reserved for human maintainers to mark final LGTM review completion. |
| `status:*` | Issue triage/lifecycle labels (`needs-triage`, `in-progress`, `blocked`, `needs-info`); do not apply to PRs. |
| `stale` | Managed automatically by `.github/workflows/stale.yaml`. |
| `javascript` | Managed by Dependabot for npm dependency PRs. |
| `googler-only` | Maintainer-assigned scope label for internal-impact items. |

## GitHub Issue Labeling & Triage Rules

When creating or triaging an Issue on `GoogleCloudPlatform/khi`:

1. **New Issue creation**: Attach one `type:*` label, one or more matching `area:*` labels, and `status:needs-triage` (matching `.github/ISSUE_TEMPLATE/`).
2. **Lifecycle status transitions (`status:*`)**: Keep at most one `status:*` label on an Issue and remove the old status when advancing:
   - `status:needs-triage` — Newly filed; awaiting maintainer review or triage.
   - `status:in-progress` — Actively being worked on (typically linked to an open PR or stack).
   - `status:blocked` — Waiting on an external dependency, upstream fix, or prerequisite issue.
   - `status:needs-info` — Waiting on reproduction steps, logs, or clarification from the reporter.
3. **Optional maintainer/triage labels**: Apply `good first issue`, `help wanted`, `googler-only`, `duplicate`, `invalid`, `wontfix`, or `question` only when explicitly requested by the user or clearly justified by triage facts (for example, linking the canonical issue when applying `duplicate`).

## Commands & Verification

Apply labels when opening a PR or Issue:

```bash
gh pr create --repo GoogleCloudPlatform/khi --base main --head {push_bookmark} --label "type:feature,area:backend-core,area:frontend" --title "feat(mcp,web): {concise_summary}" --body-file {scratch_body_file}
gh issue create --repo GoogleCloudPlatform/khi --label "type:bug,area:backend-parser,status:needs-triage" --title "{issue_title}" --body-file {scratch_body_file}
```

Add or update labels on an existing PR or Issue:

```bash
gh pr edit {pr_number} --repo GoogleCloudPlatform/khi --add-label "type:refactor,area:agent"
gh issue edit {issue_number} --repo GoogleCloudPlatform/khi --remove-label "status:needs-triage" --add-label "status:in-progress"
```

Verify attached labels on a PR:

```bash
gh pr view {pr_number} --repo GoogleCloudPlatform/khi --json labels --jq '[.labels[].name]'
```

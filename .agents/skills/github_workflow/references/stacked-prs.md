# Stacked PR Workflow in KHI (`jj` + `gh stack link`)

KHI uses GitHub Native Stacked PRs and Merge Queue (`SQUASH`). Stacking keeps reviews small, scopes `github-codequality` coverage and mutation checks per layer, and lets follow-up work proceed without waiting for parent PRs to merge.

## When to Stack vs Keep a Single PR

**Stack proactively** when either condition holds:

- **Multi-layer or large change**: The task decomposes cleanly into 2 or more independently buildable and testable layers, such as:
  - Preparatory refactor -> behavioral feature or bug fix
  - Schema / `.khi` model -> backend core -> log parser or MCP handler -> frontend UI -> agent skills/docs
  - Independent vertical slices where each PR adds a cohesive, reviewable unit
- **Dependent follow-up work**: New work depends on an existing open PR. Stack directly on that PR's `push-*` bookmark instead of waiting for it to merge.

**Keep a single PR** when:

- The change is small and single-concern.
- Splitting would leave an intermediate PR that fails to compile, fails tests, or introduces unreferenced exported Go symbols (`unused-exported-decl` blocks `PR Tests`).

**Per-layer independence invariant**: Every PR in the stack must compile and pass `make pre-push BASE={parent_bookmark} USE_CONTAINER=true` on top of its parent bookmark.

## Crucial Gotcha: Use `gh stack link` in Jujutsu Workspaces

Jujutsu keeps Git on a detached `HEAD`, so local branch-tracking subcommands (`gh stack init`, `gh stack view`, `gh stack submit`, `gh stack sync`) fail with `git: not on any branch`.

Use `gh stack link` instead:

- `gh stack link` requires no local `gh-stack` tracking state and is designed for `jj`.
- **Pass PR numbers (bottom to top), not branch names.** Passing branch names causes `gh stack link` to push via Git and auto-create PRs without KHI titles, `## Stack` bodies, or required labels.
- Run `gh stack link` from the repository root (`gh stack link` detects `origin` automatically and accepts no `--repo` flag).

## Step-by-Step Stacked PR Creation

### 1. Build and Verify a Strictly Linear Commit Chain in `jj`

Keep stack commits strictly linear with no merge commits:
`{base_branch}@origin -> {rev1} -> {rev2} -> {rev3}` (where `{base_branch}` is `main` or `epic/{name}`).

Verify each layer relative to its parent before freezing:

```bash
make pre-commit
make pre-push BASE={parent_rev_or_bookmark} USE_CONTAINER=true
jj describe -m "{type}({scope}): {layer_summary}"
jj new
```

### 2. Push Each Layer Commit to Generate `push-*` Bookmarks

```bash
jj git push -c {rev1} -c {rev2} -c {rev3}
```

Record the auto-generated bookmark names (`{bookmark1}`, `{bookmark2}`, `{bookmark3}`) from the output or `jj log`.

### 3. Open PRs Bottom-to-Top with Labels and `## Stack`

Create the bottom PR targeting `main` (or `epic/{name}`), and each child PR targeting its parent's `push-*` bookmark:

```bash
gh pr create --repo GoogleCloudPlatform/khi --base main --head {bookmark1} --label "{type1},{areas1}" --title "{title1}" --body-file {body1}
gh pr create --repo GoogleCloudPlatform/khi --base {bookmark1} --head {bookmark2} --label "{type2},{areas2}" --title "{title2}" --body-file {body2}
gh pr create --repo GoogleCloudPlatform/khi --base {bookmark2} --head {bookmark3} --label "{type3},{areas3}" --title "{title3}" --body-file {body3}
```

Include a `## Stack` section at the top of every PR body so reviewers can jump between layers immediately:

```markdown
## Stack

1. #{pr1} (`main` <- `{bookmark1}`) — {layer1_summary}
2. **#{pr2}** (`{bookmark1}` <- `{bookmark2}`) — {layer2_summary} **<- this PR**
3. #{pr3} (`{bookmark2}` <- `{bookmark3}`) — {layer3_summary}
```

If PR numbers are only known after creation, update earlier PR bodies with `gh pr edit {pr_number} --repo GoogleCloudPlatform/khi --body-file {updated_body}` once all PRs exist.

### 4. Link PRs into a Native GitHub Stack

Run from the repository root, listing PR numbers strictly bottom-to-top:

```bash
gh stack link {pr1} {pr2} {pr3}
```

Variations:

- **Non-default trunk (`epic/*`)**: `gh stack link --base epic/{name} {pr1} {pr2}`
- **Append a new PR to an existing stack**: `gh stack link {stack_number} {new_pr}`

Verify each PR's base branch and labels:

```bash
gh pr view {pr2} --repo GoogleCloudPlatform/khi --json number,baseRefName,headRefName,labels
```

## CI, Review Fixes & Cascade Rebasing Across a Stack

Work **bottom-up** (lowest unmerged PR first) so fixes on a parent layer do not create duplicate failures on children:

1. Monitor CI, triage `<!-- khi-codequality-report -->`, and address review threads on the lowest open PR (`{pr1}`).
2. Push fixes as an incremental commit on `{bookmark1}` (never squash):

   ```bash
   jj new {bookmark1}
   make pre-commit
   make pre-push USE_CONTAINER=true
   jj describe -m "fix({scope}): address CI and review feedback"
   jj bookmark move {bookmark1} --to @
   ```

3. Cascade-rebase child PR commits linearly onto the updated parent bookmark (do not use merge commits):

   ```bash
   jj rebase -s {first_commit_of_pr2} -d {bookmark1}
   ```

   If conflicts appear, resolve them oldest-to-newest using the conflict resolution procedure in this skill before pushing.
4. Re-verify each rebased child layer with `make pre-push BASE={parent_bookmark} USE_CONTAINER=true` before pushing all tracked bookmarks together:

   ```bash
   jj git push --tracked
   jj new
   ```

5. Reply to and resolve all handled review threads on the updated PR, post the triage response comment when fixes or retained advisories exist, then continue upward through the stack.

## Post-Squash Merge Rebasing

GitHub's Merge Queue merges PRs using `SQUASH`, replacing the merged PR's individual commits with a single squashed commit on `{base_branch}@origin` (`main@origin` or `epic/{name}@origin`).

When a bottom PR (for example, PR 1) is squash-merged into `{base_branch}`:

1. Fetch the updated remote, rebase the remaining stack onto `{base_branch}@origin`, abandon the old pre-squash revisions, and push tracked bookmarks:

   ```bash
   jj git fetch --remote origin
   jj rebase -s {first_commit_of_remaining_bottom_pr} -d {base_branch}@origin
   jj abandon "{base_branch}@origin..{old_pr_bookmark}"
   jj git push --tracked
   ```

   If rebasing introduces conflicts, resolve them oldest-to-newest before pushing.
2. Confirm GitHub retargeted the next PR's base branch to `{base_branch}` (and update explicitly if needed):

   ```bash
   gh pr view {next_pr} --repo GoogleCloudPlatform/khi --json baseRefName
   gh pr edit {next_pr} --repo GoogleCloudPlatform/khi --base {base_branch}
   ```

## Stack Merge Handoff

Confirm every layer in the stack passes the Stage 6 readiness gate (all required checks green including `cloudbuild-gate`, fresh `codequality` report triaged and answered, zero unresolved review threads, labels verified, and linked via `gh stack link`). Present the stack bottom-to-top with each PR URL, `{short_sha}`, and triage summary, and ask the user to merge via GitHub's stack/merge queue.

# Jujutsu (`jj`) Operations & Conflict Resolution

KHI uses Jujutsu (`jj`) on top of Git. Prefer `jj` commands over raw `git` commands so the working copy (`@`), bookmarks, and commit graph stay consistent.

## Workspace Isolation

Multiple workspaces often run in parallel on the same machine. Make all edits, commits, and rebases strictly within your assigned workspace:

- Inspecting or reading files and logs in another workspace is allowed.
- Never modify, create, delete, or commit files in another workspace, because doing so corrupts parallel tasks and causes unexpected working-copy snapshots.

## Change Lifecycle (`describe` vs `new`)

In Jujutsu, the working copy (`@`) is always an in-progress commit:

- `jj describe -m "{message}"` updates the commit message of `@` without creating a new commit.
- `jj new` freezes `@` into `@-` and starts a new empty working copy (`@`) on top of it.

Run `jj new` when finishing a logical unit of work or switching tasks so unrelated changes stay separated. Unless explicitly instructed otherwise, start new work by fetching and checking out remote `main`:

```bash
jj status
jj git fetch --remote origin
jj new main@origin -m "{type}({scope}): {short_description}"
jj diff
jj describe -m "{type}({scope}): {updated_description}"
```

Run `make pre-commit` while `@` still holds your modified files (before `jj new`), and `make pre-push USE_CONTAINER=true` before pushing.

## Pushing & Remote Bookmarks

Do not invent custom branch names manually. Let `jj` create and track unique `push-{change_id}` bookmarks on `origin` so branch names never collide across stacked PRs or workspaces:

```bash
jj git push -c @
jj git push -c {rev1} -c {rev2}
jj git push --tracked
```

Use `jj git push -c @` (or `@-` after freezing with `jj new`) for the initial push of a PR commit, `jj git push -c {rev1} -c {rev2}` to push multiple linear commits for a stack, and `jj git push --tracked` after advancing existing bookmarks.

### Advancing a PR Bookmark for Review Fixes (No Squashing)

Once a PR bookmark has been pushed, do not run `jj squash` to fold review fixes into the original commit — squashing rewrites pushed history, breaks GitHub's round-by-round reviewer diff view, and invalidates stacked child PRs.

Instead, create a child commit on top of `{pr_bookmark}`, apply and verify the fix, describe it, advance the bookmark, and push:

```bash
jj new {pr_bookmark}
make pre-commit
make pre-push USE_CONTAINER=true
jj describe -m "fix({scope}): {review_fix_summary}"
jj bookmark move {pr_bookmark} --to @
jj git push --tracked
jj new
```

Use `jj bookmark advance` as a shorthand when `@` sits directly on top of the single bookmark being updated; use `jj bookmark move {pr_bookmark} --to @` whenever multiple bookmarks or stacked commits are present so you target the exact PR bookmark.

## Conflict Resolution Workflow (Oldest to Newest)

Jujutsu records conflicts as first-class states on commits rather than aborting rebases. Always resolve conflicts starting from the **oldest (root-most)** conflicted commit first, because fixing the root commit automatically resolves many downstream conflicts and prevents cascading conflict loops.

1. List all conflicted revisions:

   ```bash
   jj log -r 'conflicts()'
   ```

2. Identify the oldest conflicted ancestor `{conflicted_rev}` in the graph and spawn a working copy on top of it:

   ```bash
   jj new {conflicted_rev}
   ```

   The working copy `@` now holds the files with conflict markers (`<<<<<<<`, `>>>>>>>`, `%%%%%%%`).
3. Edit every conflicted file to remove all conflict markers and produce the intended clean state.
4. Verify that the resolved tree builds, lints, and passes tests:

   ```bash
   make lint-go
   make lint-web
   make test-go
   make test-web
   ```

   For single-domain changes, run the relevant language's lint and test targets (`make pre-commit` plus targeted `go test -race -count=1` or `make test-web`).
5. Squash the clean resolution back into `{conflicted_rev}` (squashing into an unpushed/rebased conflicted commit clears its conflict state cleanly; Jujutsu automatically rebases descendants onto the resolved commit):

   ```bash
   jj squash
   ```

6. Re-check remaining conflicts and repeat steps 2 through 5 until output is empty:

   ```bash
   jj log -r 'conflicts()'
   ```

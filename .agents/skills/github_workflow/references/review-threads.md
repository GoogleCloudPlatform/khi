# Inspecting, Replying to, and Resolving PR Review Threads

Use GitHub's GraphQL API to inspect and resolve review threads. The REST endpoint (`pulls/{pr_number}/comments`) does not return thread node IDs (`PRRT_...`) or `isResolved` status, and replying via REST to a non-root reply comment ID fails.

## Step 1: Fetch All Review Threads

Query `reviewThreads` on the PR to obtain every thread's node ID, resolution state, file location, and comments:

```bash
gh api graphql \
  -f query='query($owner:String!, $repo:String!, $pr:Int!, $cursor:String) {
    repository(owner:$owner, name:$repo) {
      pullRequest(number:$pr) {
        reviewThreads(first:50, after:$cursor) {
          pageInfo { hasNextPage endCursor }
          nodes {
            id
            isResolved
            isOutdated
            path
            line
            comments(first:20) {
              nodes {
                databaseId
                author { login }
                body
                createdAt
              }
            }
          }
        }
      }
    }
  }' \
  -f owner=GoogleCloudPlatform \
  -f repo=khi \
  -F pr={pr_number}
```

If `pageInfo.hasNextPage` is `true`, repeat with `-f cursor="{end_cursor}"` until all threads are inspected.

Inspect every thread where `isResolved == false`, including threads marked `isOutdated == true` that were never replied to or resolved.

## Step 2: Evaluate & Classify Each Unresolved Thread

Evaluate every bot (`gemini-code-assist[bot]`) and human reviewer comment critically against KHI's architecture and coding rules:

| Classification | When to Choose | Action | Resolve Thread? |
| :--- | :--- | :--- | :--- |
| **Accept & fix** | Genuine bug, edge case, UTF-8/rune slicing bug, missing error handling, missing contract test, or clear simplification | Batch into the incremental `jj` fix commit, push `{new_short_sha}`, reply citing `{new_short_sha}` and the fix | Yes |
| **Decline with policy/invariant** | Suggestion conflicts with KHI rules (for example, adding defensive `nil` checks or legacy shims forbidden by `backward-compatibility-policy`) or misreads a verified invariant | Reply clearly stating the concrete code invariant or KHI policy | Yes |
| **Escalate to user** | Requires deleting/narrowing pre-existing tests or assertions from `main`, an architectural or `.khi` compatibility decision, or involves an unresolved design disagreement with a human reviewer | Reply summarizing the question or trade-off and escalate to the user | No (leave open until user decides) |

## Step 3: Reply and Resolve via GraphQL

Note the GraphQL input field difference: `addPullRequestReviewThreadReply` takes `pullRequestReviewThreadId`, while `resolveReviewThread` takes `threadId`. Both receive the same `PRRT_...` node ID from Step 1.

### Default: Reply and Resolve Atomically (Addressed or Policy-Declined Threads)

```bash
gh api graphql \
  -f query='mutation($threadId:ID!, $body:String!) {
    addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$threadId, body:$body}) {
      comment { id url }
    }
    resolveReviewThread(input:{threadId:$threadId}) {
      thread { id isResolved }
    }
  }' \
  -f threadId="{thread_id}" \
  -f body="Fixed in \`{new_short_sha}\`: {concise_explanation}."
```

For declined suggestions, replace the body with a concise rationale:

```text
Kept as-is: {concrete_invariant_or_policy_reason}.
```

### Reply Only (Escalated Threads)

When escalating a thread to the user, post the reply without calling `resolveReviewThread`:

```bash
gh api graphql \
  -f query='mutation($threadId:ID!, $body:String!) {
    addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$threadId, body:$body}) {
      comment { id url }
    }
  }' \
  -f threadId="{thread_id}" \
  -f body="{concise_status_or_tradeoff}"
```

### Resolve Only (Already Replied Thread)

If a thread already received a complete reply in an earlier step and only needs resolution:

```bash
gh api graphql \
  -f query='mutation($threadId:ID!) {
    resolveReviewThread(input:{threadId:$threadId}) {
      thread { id isResolved }
    }
  }' \
  -f threadId="{thread_id}"
```

## Comment Style Guidelines

- Write short, scannable plain engineering prose aimed at human reviewers.
- Cite `` `{new_short_sha}` `` whenever code changed.
- Keep internal agent or skill file paths (such as `.agents/skills/...`) out of GitHub comments; state the engineering rationale or repository policy directly instead.

## Step 4: Verify Zero Unresolved Threads Remain

Before entering Stage 6 (Merge Readiness Gate), re-query `reviewThreads` and confirm zero unresolved threads remain:

```bash
gh api graphql \
  -f query='query($owner:String!, $repo:String!, $pr:Int!) {
    repository(owner:$owner, name:$repo) {
      pullRequest(number:$pr) {
        reviewThreads(first:50) {
          nodes { id isResolved path line }
        }
      }
    }
  }' \
  -f owner=GoogleCloudPlatform \
  -f repo=khi \
  -F pr={pr_number} \
  --jq '[.data.repository.pullRequest.reviewThreads.nodes[] | select(.isResolved == false)]'
```

Expect `[]` before asking the user to merge.

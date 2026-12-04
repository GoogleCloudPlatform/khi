# `function_similarity`

## Why This Rule Exists

Newly added functions that closely mirror existing helpers create parallel code paths where future bug fixes and edge-case improvements have to be duplicated.

## Common Causes and How to Respond

### An existing shared helper already provides the required contract

Inspect the matched candidate in shared packages (such as `pkg/common/...`, `scripts/codequality/internal/gotestutil`, or `web/src/app/shared/...`) and call it directly when edge-case behavior matches.

### A same-module sibling differs only by minor arguments or types

Generalize the existing helper via a small parameter or generic type argument and update all call sites directly per `backward-compatibility-policy`.

### Two newly added functions in the current PR match each other

Consolidate the two sibling functions into a single cohesive helper shared by both call sites.

### Similar AST shape with distinct semantics or intentional decoupling

When domain semantics, AST traversal behavior, error contracts, or package ownership boundaries intentionally differ (for example, keeping standalone CLI utilities decoupled), **Retain** the function unchanged and explain the concrete distinction in a concise PR comment for human reviewers.

## Verification

- Run `CODEQUALITY_SIMILARITY=true make qa-slow-advisory BASE=<BASE_REV>` (when configured locally) or confirm the updated `<!-- khi-codequality-report -->` sticky comment on the PR.

# `function_similarity`

- **Category**: Similarity Advisory (`ADVISORY`, runs in `qa-slow-advisory` when `CODEQUALITY_SIMILARITY=true` and in Cloud Build CI)
- **Scope**: Newly added Go and TypeScript production functions and methods compared via AST-normalized embeddings
- **Threshold / Trigger**: Cosine similarity against an existing corpus function, shared-module helper, or sibling newly added function exceeds the configured threshold

## What This Rule Checks

Compares newly added Go and TypeScript functions against existing functions across the repository using AST-normalized embeddings to surface opportunities to reuse existing helpers or consolidate duplicated new logic.

## General Remediation Techniques

1. **Reuse an existing shared-module helper directly**: Inspect the flagged candidate in shared modules (such as `pkg/common/...`, `scripts/codequality/internal/gotestutil`, or `web/src/app/shared/...`) and call it directly when the contract and edge-case behavior match.
2. **Parameterize a same-module candidate helper**: When a sibling function in the same package or module performs nearly identical work with minor variations, generalize the existing helper (for example, via a small parameter or generic type parameter) and update all callers directly per `backward-compatibility-policy`.
3. **Consolidate newly added sibling duplicates in the same PR**: When two newly added functions in the current change match each other, extract one cohesive helper shared by both call sites.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain the new function unchanged when the AST structure looks similar while the domain semantics, AST traversal behavior, error contract, or ownership boundary intentionally differ (for example, keeping decoupled standalone CLI tools independent or handling nested nodes differently). Explain the exact semantic or decoupling distinction in a concise PR comment for human reviewers.

## Verification

- Run `CODEQUALITY_SIMILARITY=true make qa-slow-advisory BASE=<BASE_REV>` (when configured locally) or inspect the updated `<!-- khi-codequality-report -->` sticky comment on the PR.

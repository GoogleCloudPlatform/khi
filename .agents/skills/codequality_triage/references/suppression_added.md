# `suppression_added`

## Why This Rule Exists

Linter and quality suppressions (`CODEQUALITY_ALLOW`, `nolint`, `eslint-disable`, `@ts-*`) bypass automated checks and should stay rare, narrow, and justified.

## Common Causes and How to Respond

### Suppression added for an advisory or easily fixable rule

Remove the directive and resolve the root cause directly (or retain an advisory cleanly with a short reviewer note, since advisories require zero directives).

### TypeScript `@ts-ignore`, `@ts-expect-error`, or `eslint-disable` hiding a type mismatch

Fix the underlying TypeScript interface, generic type argument, or runtime narrowing guard so the compiler verifies the code cleanly.

### Legitimate `HARD_LIMIT` (`dispatch` / `protocol`) or external linter constraint

Keep the directive strictly scoped to the single rule with a clear explanation (for example, `//nolint:<linter> // <reason>` or `// CODEQUALITY_ALLOW(<rule>, dispatch): <reason>`) and **Retain** the advisory with a concise note for reviewers.

## Verification

- Run `make qa-fast BASE=<BASE_REV>` and the language linter (`make lint-go` or `make lint-web`).

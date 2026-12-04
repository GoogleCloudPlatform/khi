# `suppression_added`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go (`CODEQUALITY_ALLOW`, `//nolint`) and TypeScript (`CODEQUALITY_ALLOW`, `eslint-disable`, `@ts-ignore`, `@ts-expect-error`) files
- **Threshold / Trigger**: Newly added quality, linter, or type-checker suppression comment on changed lines exceeding the base count

## What This Rule Checks

Flags newly added directive comments that silence linters, type checks, or `codequality` rules so reviewers can verify that root causes were addressed directly.

## General Remediation Techniques

1. **Fix the underlying lint, type, or complexity issue directly**:
   - **Go**: Refactor complexity, handle returned errors explicitly, fix naming/ordering, or retain an advisory with a brief review rationale.
   - **TypeScript**: Narrow types with type guards, define explicit interfaces, fix ESLint violations, or handle nullability cleanly.
2. **Remove suppressions placed on advisories or ratchets**: Advisory findings exit `0` and require either a root-cause fix or concise review documentation rather than `CODEQUALITY_ALLOW`.
3. **Scope genuinely required linter directives tightly**: When a Go linter suppression is legitimately required (for example, a specific staticcheck false positive), name the exact linter and provide a clear explanation (`//nolint:<linter> // <reason>`).

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain only when a blocking `HARD_LIMIT` rule permits the exact `CODEQUALITY_ALLOW(<rule>, <category>): <reason>` category (`dispatch`, `protocol`, `equivalent`, `perf`, `observability`, `external`) or a specific named linter directive has a verified, documented false positive.

## Verification

- Run `make qa-fast BASE=<BASE_REV>` and verify both `lint-go` / `lint-web` and `advisorycheck`.

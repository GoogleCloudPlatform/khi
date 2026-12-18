# `go_code_quality/unrequested_limits`

## Why This Rule Exists

In KHI, any limit that restricts what a user or caller can do—by rejecting, failing, truncating, or dropping valid input or output—is an explicit specification, even at API, CLI, MCP, or loaded-data boundaries (`.agents/rules/explicit-limits-rule.md`). Internal tuning constants that do not limit capability (such as initial slice capacity, worker concurrency, or chunk size) are fine. Because automated diff review cannot see the original user prompt, newly added or tightened capability-restricting limits are reported as an advisory for confirmation.

## Common Causes and How to Respond

### Unrequested limit restricting valid input or output

Remove the newly added or tightened limit (and any error code, struct field, or test added solely to enforce it).

### Functionally necessary limit not yet approved

Stop and consult the user before keeping it. State why it is necessary, the condition and proposed threshold with units (fixed or configurable), and the behavior when exceeded (error, truncate, or drop). If it is a stable standing external/runtime constraint, add it to `Approved Exceptions` in `.agents/rules/explicit-limits-rule.md` once approved.

### Explicitly requested limit, newly added exception, or internal tuning

Keep and **Retain** (with a one-sentence note) when the user explicitly requested the limit, when the flagged value only tunes performance without restricting what can succeed, or when the same PR adds a newly approved standing exception to `.agents/rules/explicit-limits-rule.md` (PR CI reads `reference_files` from the base branch via `--trusted-root`, so the new exception takes effect after merge).

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `go test -race -count=1 ./<pkg>/...`.

# `ts_code_quality/comment_logic_alignment`

## Why This Rule Exists

Outdated TSDoc or inline comments about Angular signals vs RxJS, timestamp units (`bigint` nanoseconds vs `*Ms`), or nullability mislead maintainers and introduce subtle UI and timing bugs.

## Common Causes and How to Respond

### Code migrated or changed behavior while comments stayed stale

Update or remove outdated TSDoc and inline comments in the same change so every comment matches current reactivity, units, nullability, and error/fallback behavior.

### Missing TSDoc on a public class, method, or field

Add concise TSDoc (`/** ... */`) starting with a single-sentence third-person summary ending with a period, stating timestamp units and reactivity semantics clearly.

### Accurate comment explaining a subtle Angular or canvas invariant

Clarify any ambiguous wording, or **Retain** the comment with a brief pointer to the enforcing line.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_code_quality` and `make lint-web`.

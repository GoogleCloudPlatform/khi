# `ts_code_quality/identifier_naming`

## Why This Rule Exists

Mismatched timestamp units (such as storing `bigint` nanoseconds in `timestampMs`), opaque placeholders (`d`, `val`, `res`, `cb`), or misleading verbs (`isValid` mutating state) cause subtle bugs in timeline and UI logic.

## Common Causes and How to Respond

### Mismatched timestamp unit or inverted boolean polarity

Use `bigint` nanosecond defaults with explicit unit suffixes (`Ms`, `Seconds`) for other units, and align boolean names so `true` reflects the affirmative state.

### Opaque placeholder or misleading method verb

Rename variables, parameters, and methods after their domain role and actual read vs mutation behavior.

### Narrow local idiom or external contract property

When an identifier is a concise local idiom (`i`/`j` in tiny loops, `el`/`ev` in short DOM callbacks, `x`/`y`/`w`/`h` in 2D canvas geometry) or matches an external API schema, **Retain** the name and cite that context briefly.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_code_quality` and `make lint-web`.

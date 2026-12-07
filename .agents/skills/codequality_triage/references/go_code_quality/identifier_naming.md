# `go_code_quality/identifier_naming`

## Why This Rule Exists

Opaque placeholders (`d`, `m`, `tmp`, `val`, `data`, `res`, `handle`) and misleading verbs or missing units hide side effects and invite unit-conversion bugs.

## Common Causes and How to Respond

### Generic or opaque variable, parameter, or function name

Rename identifiers to reflect exact domain role and behavior (for example, `pruneExpiredEntries`, `entriesByKey`).

### Missing units, inverted polarity, or misleading mutability

Append exact units (`timeoutMillis`), align boolean names so `true` matches the affirmative meaning, and use mutating verbs for methods that modify state.

### Package or receiver stutter

Remove redundant prefixes already conveyed by the package or receiver (for example, `yamlconfig.Parse` instead of `yamlconfig.ParseYamlConfig`).

### Standard Go idiom or external schema field name

When an identifier is an established Go idiom (`ctx`, `err`, `t`/`b`, `r`/`w`, concise receiver, short loop `i`) or mirrors an external JSON/proto field, **Retain** the name and cite that constraint briefly.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `go test -race -count=1 ./<pkg>/...`.

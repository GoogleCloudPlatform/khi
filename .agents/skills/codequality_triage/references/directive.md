# `directive`

## Why This Rule Exists

Malformed, disallowed, or unused `CODEQUALITY_ALLOW` comments accumulate stale noise and can give reviewers a false impression that an exception was checked and required.

## Common Causes and How to Respond

### Unused directive or directive attached to an advisory finding

Delete the `CODEQUALITY_ALLOW` comment. Passing code needs zero directives, and advisory findings are handled cleanly via fix or documented retention rather than directives.

### Directive placed on a legacy `RATCHET_REGRESSION` or zero-exception rule

Remove the directive and fix the underlying finding structurally. Legacy ratchet regressions always require refactoring until `after <= before`, and style/safety rules (`catchall_filename`, `multiline_string_escape`, `defer_unlock_before_lock`, `aaa_phase_comment`, `same_line_statements`, `test_redundancy`) accept zero suppressions.

### Malformed syntax, wrong category, short reason, or misplaced mutant filter on a `HARD_LIMIT`

Place the directive immediately above the target declaration or statement using an allowed category for that rule (`dispatch`, `protocol`, `equivalent`, `perf`, `observability`, or `external`) and a concise reason of at least 8 characters:

```go
// CODEQUALITY_ALLOW(func_cognitive, dispatch): flat opcode switch matching the v6 binary protocol.
```

Attach mutant operator codes (`ROR`, `LCR`, `BCR`, `AOR`, `UOI`, `BLR`, `SBR`) exclusively when targeting `func_surviving_mutants`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV>` and confirm zero directive errors remain.

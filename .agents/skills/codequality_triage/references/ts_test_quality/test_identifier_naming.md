# `ts_test_quality/test_identifier_naming`

## Why This Rule Exists

Vague Jasmine spec titles (`works`, `test 1`) and opaque variable or spy names (`res`, `spy`, `data`) make Karma failure reports hard to interpret without reading the entire spec file.

## Common Causes and How to Respond

### Generic `it(...)` spec title

Write a behavioral title stating the trigger and observable outcome (for example, `emits selected time range on pointer up`).

### Opaque local variables, spies, or test helpers

Name locals, spies, and helpers after the exact collaborator or emitted data (for example, `emittedRanges`, `timelineServiceSpy`, `triggerRangeDrag`).

### Standard Angular testing idioms

Standard local names (`fixture`, `component`, `el`, `ev`) are clear in context; **Retain** cleanly if flagged on narrow idioms.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

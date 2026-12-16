# `ts_test_quality/mirror_tests`

## Why This Rule Exists

When a Jasmine spec computes its expected value by copying the production formula, branches, or template formatting—asserts a function against itself or the same constant it returns—or simply re-types a logic-free static constant, enum, map, set, or unconditional registration list, a bug in production passes silently or every routine list/constant edit requires editing the same values twice. Independent expectations and structural invariants verify the external contract instead of echoing the implementation.

## Common Causes and How to Respond

### Expected value re-implements production logic

Replace expressions copied from the companion `.ts` file (formulas, `if`/`switch`/ternary branches, loops, regexes, or template-string formatting) with explicit, hand-written literal expected values:

```ts
// Avoid: mirrors `${ns}/${name}`.toLowerCase() from production.
// const want = `${ns}/${name}`.toLowerCase();

// Prefer: independent concrete literal expectation.
expect(cacheKey('Default', 'Pod-A')).toBe('default/pod-a');
```

### Tautological assertion or constant echo

When a spec calls the same production function on the same input to compute the expected value, asserts an unbranched getter directly against the exact same production constant it returns (for example `expect(getDefaultTimeoutMs()).toBe(DEFAULT_TIMEOUT_MS)`), or reads back a value just assigned to a stub or signal without exercising production logic, replace the expectation with an observable behavioral check (or remove the redundant spec).

### Logic-free static declaration or registration mirror

When the companion declaration contains no branching (`if`/`switch`/ternary), loops (`for`), or transformation—such as exported constants, enums, static arrays/objects/maps/sets, or unconditional providers/routes/icons registration lists—and the spec simply re-types the same values:

- Replace the verbatim copy with a cross-artifact check or a structural invariant (for example relative priority ordering `expect(p(InterningPool)).toBeLessThan(p(Log))`, safety exclusions such as non-idempotent RPCs absent from a retry set, or no duplicate IDs).
- If the value must stay fixed as an external wire/protocol/API contract, state that contract in the spec comment and **Retain** it.
- Otherwise remove the redundant mirror spec. **Do not write or keep a mirror test solely to raise test coverage**—if the only reason to test a logic-free declaration is to hit a coverage metric, it is better not to write the spec at all and instead **Retain** any resulting `func_uncovered_lines` advisory with a brief note.

### Valid fixture-derived, merge, oracle, enum, or spy checks

If the flagged spec checks a genuinely valid pattern—such as fixture-derived URLs or dates, default/override option merging (`{ ...defaults, ...config }`), verifying branch selection via an enum/status/default constant (`expect(got.severity).toBe(Severity.ERROR)` or undefined option selecting `DEFAULT_TIMEOUT_MS`), an independent brute-force oracle for an optimized algorithm, an explicit idempotency/round-trip property (`decode(encode(x)) === x`), or Jasmine spy interaction checks (`toHaveBeenCalled`, `toHaveBeenCalledWith`, or call order)—**Retain** the spec and state that invariant in one sentence for reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

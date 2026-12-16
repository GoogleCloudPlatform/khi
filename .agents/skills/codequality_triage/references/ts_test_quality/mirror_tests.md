# `ts_test_quality/mirror_tests`

## Why This Rule Exists

When a Jasmine spec computes its expected value by copying the production formula, branches, or template formatting—or asserts a function against itself or the exact same constant it returns—a bug in production is reproduced inside the spec and still passes. Independent, concrete expectations verify the external contract instead of echoing the implementation.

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

When a spec calls the same production function on the same input to compute the expected value, asserts an unbranched getter directly against the exact same production constant it returns (for example `expect(getDefaultTimeoutMs()).toBe(DEFAULT_TIMEOUT_MS)`), or reads back a value just assigned to a stub or signal without exercising production logic, replace the expectation with a literal contract value or observable behavior check (or remove the redundant check if the constant is already pinned to a literal elsewhere).

### Valid fixture-derived, oracle, enum, or spy checks

If the flagged spec checks a genuinely valid pattern—such as fixture-derived URLs or dates, pinning a constant to a literal (`expect(DEFAULT_TIMEOUT_MS).toBe(5000)`), verifying branch selection via an enum/status/default constant (`expect(got.severity).toBe(Severity.ERROR)` or undefined option selecting `DEFAULT_TIMEOUT_MS`), an independent brute-force oracle for an optimized algorithm, an explicit idempotency/round-trip property (`decode(encode(x)) === x`), or Jasmine spy interaction checks (`toHaveBeenCalled`, `toHaveBeenCalledWith`, or call order)—**Retain** the spec and state that invariant in one sentence for reviewers.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

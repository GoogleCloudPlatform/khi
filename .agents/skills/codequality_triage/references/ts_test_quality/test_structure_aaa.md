# `ts_test_quality/test_structure_aaa`

## Why This Rule Exists

Chaining multiple `Act -> Assert` sequences or deriving expected values with branching logic inside one `it(...)` block hides which user interaction or state update broke.

## Common Causes and How to Respond

### Multiple independent interactions tested in one `it(...)` spec

Split each behavior into its own focused `it(...)` block separated cleanly into Arrange, Act, and Assert by blank lines:

```ts
// Clears active filters when the reset button is clicked.
it('clears active filters on reset click', () => {
  component.activeFilter.set('error');

  clickResetButton(fixture);

  expect(component.activeFilter()).toBe('');
});
```

### Dynamically computed expectations or blurred phases

Declare literal expected values directly in `expect(...)` instead of computing them via loops or conditionals inside the spec, and separate Arrange, Act, and Assert with blank lines.

### Single multi-step user gesture (`pointerdown -> pointermove -> pointerup`)

When sequential triggers form one cohesive interaction whose final assertion verifies the combined gesture result, **Retain** the spec structure and note the gesture sequence briefly.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

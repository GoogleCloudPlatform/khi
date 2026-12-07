# `ts_test_quality/callback_and_subscription_testing`

## Why This Rule Exists

Placing `expect(...)` or `fail(...)` inside `.subscribe(...)`, DOM listeners, or callbacks allows a Jasmine spec to pass silently whenever the callback never fires.

## Common Causes and How to Respond

### Assertions inside a synchronous `.subscribe(...)` or DOM event callback

Record emitted values into an array (or attach `jasmine.createSpy(...)`) in Arrange, trigger the action in Act, and assert the recorded array or spy outside in Assert:

```ts
// Emits the dragged time range once when the pointer drag completes on the ruler.
it('emits selected time range on pointer up', () => {
  const emittedRanges: TimeRangeNs[] = [];
  component.timeRangeSelected.subscribe((range) => emittedRanges.push(range));

  triggerRangeDrag(fixture, 100, 200);

  expect(emittedRanges).toEqual([{ startNs: 100n, endNs: 200n }]);
});
```

### Assertions inside an asynchronous Observable or Promise callback

Record emissions in Arrange, flush timers or resolve microtasks (`fakeAsync`/`tick` or `await`) in Act, and assert the collected emissions outside in Assert.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --lang=ts --decisions --decisions-rules=ts_test_quality` and `make test-web`.

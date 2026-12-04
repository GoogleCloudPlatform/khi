# `ts_test_quality/callback_and_subscription_testing`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/ts_test_quality.yaml`)
- **Scope**: Touched TypeScript Jasmine spec blocks (`changed_ts_specs` in `web/src/**/*.spec.ts`)
- **Threshold / Trigger**: Evaluated as `assertion_inside_callback` or `unverified_callback_invocation`

## What This Rule Checks

Verifies that callbacks, Angular `output()` subscriptions, RxJS `.subscribe(...)` handlers, and DOM event listeners record calls or emitted values into local test state (or a `jasmine.createSpy`) during Arrange, and that all `expect(...)` assertions execute outside the handler in Assert.

## General Remediation Techniques

1. **Record emissions in Arrange and assert outside in Assert (`assertion_inside_callback`)**:

   ```ts
   // Emits the dragged time range once when the pointer drag completes on the ruler.
   it('emits selected time range on pointer up', () => {
     const emittedRanges: TimeRangeNs[] = [];
     component.timeRangeSelected.subscribe((range) => emittedRanges.push(range));

     triggerRangeDrag(fixture, 100, 200);

     expect(emittedRanges).toEqual([{ startNs: 100n, endNs: 200n }]);
   });
   ```

2. **Use `jasmine.createSpy` for callback arguments and call counts (`unverified_callback_invocation`)**: Pass `const onProgress = jasmine.createSpy('onProgress')` in Arrange, run Act, and verify `expect(onProgress.calls.allArgs()).toEqual([[0.5], [1.0]])` in Assert.
3. **Flush async timers or microtasks deterministically before Assert**: Use Angular `fakeAsync` + `tick()` / `flush()` or `await` on resolved promises so all expected emissions complete before the external Assert block runs.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the closure is a synchronous test wrapper (`fakeAsync`, `runInInjectionContext`, `expect(() => ...).toThrow()`) or a passive dependency stub whose invocation is orthogonal to the tested behavior.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=ts_test_quality` and `make test-web`.

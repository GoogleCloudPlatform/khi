# `ts_double_cast_added`

## Why This Rule Exists

Casting through `as unknown as T` disables TypeScript type safety completely and allows silent runtime shape mismatches to reach production.

## Common Causes and How to Respond

### Narrowing a union, `unknown`, or loosely typed external payload

Write a runtime type guard (`function isEntry(v: unknown): v is Entry`) or narrow individual fields explicitly before use.

### Constructing partial mocks in unit tests

Use typed fakes or `jasmine.createSpyObj<MyService>(...)` inside `*.spec.ts`, keeping production code free of double casts.

### Upstream library or DOM typing gap with verified runtime shape

Isolate the cast in one small, well-documented adapter helper, verify the runtime invariants before casting, and **Retain** the advisory with a concise note citing the upstream typing gap.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=ts`, `make lint-web`, and `make test-web`.

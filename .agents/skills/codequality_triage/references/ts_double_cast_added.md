# `ts_double_cast_added`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: TypeScript production files (`web/src/**/*.ts`, excluding `*.spec.ts`)
- **Threshold / Trigger**: Newly added `as unknown as <Type>` double type assertion on changed lines exceeding the base count

## What This Rule Checks

Flags newly added `as unknown as <Type>` double casts in TypeScript production code. Double casts bypass TypeScript's structural type safety and can hide runtime shape mismatches.

## General Remediation Techniques

1. **Use explicit interfaces and proper generic typing**: Declare or import the official domain interface (matching `.agents/rules/ts-coding-rule.md`) and propagate the exact type through function signatures, `signal<T>()`, or Angular `input<T>()`.
2. **Narrow unknown values with user-defined type guards**: Write a small runtime check function (`function isTimelineItem(value: unknown): value is TimelineItem`) that validates the required properties before returning the narrowed type.
3. **Use discriminated unions or enums for variant payloads**: Model variant structures with an explicit `enum` tag so TypeScript narrows branches automatically in `switch` statements.
4. **Update internal producer types directly**: Per `backward-compatibility-policy`, align the upstream internal TypeScript type directly so downstream code receives the expected type cleanly.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain only when interfacing with an untyped third-party browser or WebGL/Canvas API lacking accurate `.d.ts` definitions, and add a concise comment explaining the verified runtime contract.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=ts`, `make lint-web`, and `make build-web`.

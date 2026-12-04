# `func_params`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: Input parameter count `<= 5` (legacy functions above `5` enforce `after <= before`)

## What This Rule Checks

Counts input parameters on a touched Go production function or method. High parameter counts signal a missing domain request/options struct or pass-through helper splitting.

## General Remediation Techniques

1. **Group related inputs into a cohesive domain struct**: Introduce a typed request, config, or options struct (for example, `evalRequest` or `ParseOptions`) that groups correlated parameters with clear field names and GoDoc.
2. **Attach shared-state helpers as receiver methods**: Place helper functions that operate on the same session, builder, or accumulator as methods on that struct so shared dependencies live on the receiver.
3. **Pass higher-level domain values**: Pass a single structured domain object (such as a parsed header or context bundle) rather than unpacking each individual field at the call site.
4. **Update all internal callers directly**: Per `backward-compatibility-policy`, unify internal signatures directly and update every caller in the same change.

## When to Retain or Escalate

- **Blocking resolution**: Refactor internal functions to `<= 5` parameters and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external interface, callback, or RPC signature requires more than 5 parameters.
- **Ask User (`NEEDS_USER_APPROVAL`)**: When changing a pre-existing exported signature would ripple across out-of-scope packages, ask the user whether to update all callers now or retain the exported signature.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go build ./...`.

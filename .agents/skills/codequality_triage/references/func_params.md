# `func_params`

## Why This Rule Exists

Long positional parameter lists make call sites hard to read, invite argument-swap bugs between same-typed inputs, and often reveal a helper cut along the wrong boundary.

## Common Causes and How to Respond

### Related configuration or domain inputs travel together

Bundle related inputs into a named options or request struct (such as `FilterOptions` or `RenderInput`) and update all internal callers directly per `backward-compatibility-policy`.

### Function operates primarily on one struct's state

Attach the function as a method on that receiver type so shared dependencies live on the receiver rather than repeating at every call site.

### Pass-through helper extracted solely to shrink another function

When extracting a sub-step forces forwarding many local variables, re-cut along a domain phase boundary or use a lightweight internal struct holding the shared state for that workflow.

### External interface or RPC signature

When an external interface or protocol contract dictates the parameter count and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_params, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, reduce parameters until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

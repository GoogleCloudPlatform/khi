# `unregistered-impl-task`

- **Category**: Blocking Convention (`MUSTFIX`, runs in `qa-slow-must` and `make lint-go`)
- **Scope**: `Define*` task variables declared inside `*_impl` packages under `pkg/` and `internal/`
- **Threshold / Trigger**: Every task variable defined in a `*_impl` package is referenced in production code

## What This Rule Checks

Detects DAG task variables (defined via `Define*` constructors) inside `*_impl` packages that have zero production references. Unreferenced task definitions are silently omitted from KHI's inspection task graph at runtime even when unit tests pass.

## General Remediation Techniques

1. **Register the task in `impl/module.go`**: Add the task variable to the package's `Module.Tasks` slice (and run `make generate-backend` when adding a new module so registration code stays in sync).
2. **Delete obsolete task definitions**: When replacing or consolidating a DAG task, delete the superseded task variable and its obsolete tests directly (per `backward-compatibility-policy`).
3. **Move test-only tasks into `*_test.go`**: If a `Define*` variable exists purely as a fixture for unit tests, define it inside `*_test.go`.

## When to Retain or Escalate

- **Blocking resolution**: Register every active production task in `Module.Tasks` or delete obsolete definitions.

## Verification

- Run `make generate-backend`, `go run ./scripts/codequality unused-exports --pkgs=./<pkg>/...`, and `make qa-slow-must BASE=<BASE_REV> QA_LANG=go`.

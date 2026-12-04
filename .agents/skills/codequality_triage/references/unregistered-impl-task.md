# `unregistered-impl-task`

## Why This Rule Exists

Task definitions in `*_impl` packages that are omitted from production registration compile cleanly yet silently stay inactive during KHI inspections.

## Common Causes and How to Respond

### Newly added inspection or form task missing from registration

Register the task inside the feature's `Register(...)` function or task registry, then confirm registration with the package's registration tests.

### Obsolete `*_impl` task left behind after a refactor

Delete the obsolete task definition and update affected references directly per `backward-compatibility-policy`. If removing it affects pre-existing tests from `main`, ask the user before deleting pre-existing tests.

## Verification

- Run `make qa-slow-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

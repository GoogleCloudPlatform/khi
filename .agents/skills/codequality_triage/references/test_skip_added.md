# `test_skip_added`

## Why This Rule Exists

Skipped tests (`t.Skip*`, `xit`, `xdescribe`) silently disable verification and easily remain disabled across future releases.

## Common Causes and How to Respond

### Temporary debug skip left in the diff

Remove `t.Skip*`, `xit`, or `xdescribe`, and fix the underlying test or production bug directly.

### Heavy test skipped to keep `-short` fast

Scale iteration or concurrency counts inside `if testing.Short() { ... }` so the test continues executing every branch and lock path in both `-short` and full runs.

### Environment-gated integration or OS-specific test

When a test genuinely requires external credentials, a live cluster, or a specific OS, keep an explicit environment-variable or `runtime.GOOS` gate with a clear skip message and **Retain** the advisory with a one-sentence explanation for reviewers.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and run the target test suite.

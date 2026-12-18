# `param_nil_check_added`

## Why This Rule Exists

KHI is a single application, not a library. Receivers and parameters are non-nil by default across all internal code; checking `nil` signals an API/loaded-data boundary or an intentional optional parameter.

## Common Causes and How to Respond

### Speculative `nil` guard (receiver, parameter, or `panic`)

Delete the `if x == nil` guard (including `if a == nil` on receivers) and any test added only for it. Do not convert it into `panic(...)` or justify it with `// Panics if ...` in GoDoc.

### API/loaded-data boundary or optional parameter

If `nil` can arrive from untrusted/loaded data (API requests, decoded payloads, optional AST/third-party structs) or is an intentional optional parameter (such as an optional callback), document the `nil` behavior in GoDoc, test it, and **Retain** with a one-sentence note.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

# `go_code_quality/excessive_defensive_checks`

## Why This Rule Exists

In KHI's closed monorepo, all internal callers are maintained together (`backward-compatibility-policy`), so non-nil and non-empty internal contracts are the default. Adding speculative `nil`, empty-string, or empty-collection checks—or converting them into boilerplate `panic(...)` guards—obscures the real contract, adds dead branches, and encourages throwaway tests written solely to cover impossible inputs.

## Common Causes and How to Respond

### Unnecessary `panic` guard (`unnecessary_panic_guard`)

Remove newly added `if x == nil { panic(...) }`, `if s == "" { panic(...) }`, or `if len(xs) == 0 { panic(...) }` guards from internal helpers, methods, unexported `new*` constructors, and functions that immediately dereference `x` (where Go already panics on nil dereference), together with any test added solely to assert that panic. Do not keep a redundant panic guard by merely adding `// Panics if x is nil.` to GoDoc.

```go
// Avoid: immediately dereferenced value behind a redundant panic guard.
func formatNode(node *Node) string {
  if node == nil {
    panic("node must not be nil")
  }
  return node.Name
}

// Prefer: trust the internal contract directly.
func formatNode(node *Node) string {
  return node.Name
}
```

### Speculative fallback, default injection, or synthetic error (`speculative_nil_or_empty_guard`)

When callers are internal and never intentionally pass `nil` or `""`, delete the speculative fallback (`if s == nil { return nil }`, `if s == "" { s = "default" }`, `if x == nil { return errors.New("x is nil") }`) and any unit test written solely to cover it. Validate external input once at the outer boundary rather than re-checking downstream helpers.

### Redundant local or zero-value guard (`redundant_local_guard`)

Delete guards already guaranteed by Go semantics or visible local control flow—such as `if m == nil` before `len`, `range`, or map reads; `if xs == nil` before `len`, `range`, or `append`; `if xs == nil || len(xs) == 0`; `if len(xs) == 0 { return nil }` before a side-effect-free loop returning the same zero value; duplicate checks; checks after `&T{}`/`make(...)`; or checks on an unexported helper whose visible callers always pass non-nil/non-empty values.

### Legitimate boundary, optional contract, or constructor invariant

If the guard genuinely validates external/untrusted or semi-structured input (HTTP/gRPC/Connect/MCP requests, CLI flags, env vars, `.khi` files, JSON/YAML/Protobuf, or raw log fields), skips real work/side effects or prevents index-out-of-bounds, implements a documented caller-used optional contract, enforces a framework/DSL registration or non-trivial invariant, or lives in an exported `New*` constructor storing a required dependency whose absence would otherwise fail much later, keep it (documenting optional `nil`/empty semantics in GoDoc where applicable) and **Retain** the advisory with a one-sentence explanation.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `go test -race -count=1 ./<pkg>/...`.

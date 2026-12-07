# `decl-visibility-order`

## Why This Rule Exists

Consistent top-down ordering—exported API at the top, private implementation details below—lets readers understand a file's public contract immediately before diving into internal helpers.

## Common Causes and How to Respond

### Unexported `const`, `var`, or `type` placed ahead of an exported declaration

Group exported declarations ahead of unexported ones within each `const -> var -> type` section while keeping `iota` enum blocks together.

### Compile-time interface assertion placed after `type`

Place `var _ Interface = (*Impl)(nil)` inside the `var` section ahead of `type` declarations so `decorder` and visibility order align cleanly.

### Unexported functions or methods placed ahead of exported ones

Order functions top-to-bottom as:

1. `init()`
2. Exported functions and exported-receiver groups (`New*`/`new*` constructors, then exported methods, then unexported methods on that receiver)
3. Unexported-receiver groups and unexported helper functions

## Verification

- Run `make lint-go LINT_PKGS=./<pkg>/...` or `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

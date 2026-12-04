# `func_cognitive`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: Cognitive complexity `<= 15` (legacy functions above `15` enforce `after <= before`)

## What This Rule Checks

Measures cognitive complexity in touched Go production functions by weighting nested control flow (`if`, `for`, `switch`, `select`, `func` literals) and mixed boolean chains (`&&` and `||`). Simple early-return guards (`if err != nil { return ... }`) add a flat `+1` with zero nesting penalty, and `else if` chains keep nesting flat.

## General Remediation Techniques

1. **Use early-return guard clauses**: Invert precondition checks and return or `continue` early so the main path stays at top-level indentation.
2. **Extract cohesive domain steps**: Pull a self-contained sub-phase (such as parsing, validation, or formatting) into a named helper function or receiver method with `<= 5` parameters.
3. **Replace branching chains with table or map dispatch**: Convert repetitive `if`/`else` or multi-condition selection into a package-level map or declarative slice lookup.
4. **Use an error-latching recorder struct for sequential fallible steps**: When a function performs many sequential calls that each return an `error`, group them behind a small struct that captures the first `err` and returns early on subsequent steps.
5. **Simplify mixed boolean predicates**: Extract compound `&&`/`||` conditions into a well-named predicate helper function (`isEligibleTarget(...)`).

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant functions to `<= 15` and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: When a flat enum/token/event dispatcher (`dispatch`) or external interface/RPC contract (`protocol`) genuinely exceeds `15` as a `HARD_LIMIT`, a `// CODEQUALITY_ALLOW(func_cognitive, dispatch): <reason>` or `protocol` directive is accepted. Legacy `RATCHET_REGRESSION` findings always require refactoring to `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

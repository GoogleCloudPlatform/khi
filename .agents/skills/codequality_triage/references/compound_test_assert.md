# `compound_test_assert`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` files, skipping `testdata/` and generated files
- **Threshold / Trigger**: `*ast.IfStmt` whose condition combines `>= 3` top-level `||` operators (`>= 4` disjuncts) before calling a testing failure method (`Error`, `Errorf`, `Fatal`, `Fatalf`, `Fail`, `FailNow`), exceeding the per-function base count

## What This Rule Checks

Detects newly added compound assertion guards in Go tests that pack 4 or more independent failure conditions into one `if a || b || c || d { t.Errorf(...) }` branch. Combining many independent field checks into one branch hides which field drifted and often arises while compacting branches under `trun_cognitive`.

## General Remediation Techniques

1. **Compare whole structs, slices, or maps with `cmp.Diff(tc.want, got)`**: Declare a single literal `want` struct in the table and assert with one `cmp.Diff` call so failures show every mismatched field in full context:

   ```go
   if diff := cmp.Diff(tc.want, got); diff != "" {
     t.Errorf("Parse() mismatch (-want +got):\n%s", diff)
   }
   ```

2. **Write one `if` statement per independent contract check**: Keep error presence/type, scalar return values, and recorded side effects as separate focused `if` assertions so each failure message names the exact mismatch.
3. **Split multi-contract tests into dedicated `Test*` functions**: When a single subtest checks many unrelated behaviors, split each behavior into its own `Test<Subject><Behavior>` function so every assertion stays direct and well under `trun_cognitive <= 11`.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the `||` expression checks a single atomic range or membership invariant over one value (where every disjunct describes the same property and the failure message prints the full value), noting that invariant briefly.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

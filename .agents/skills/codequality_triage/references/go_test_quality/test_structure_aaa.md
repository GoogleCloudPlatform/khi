# `go_test_quality/test_structure_aaa`

## Why This Rule Exists

Interleaving multiple `Act -> Assert` cycles or computing expected values with branching logic hides which contract broke and risks mirroring production bugs inside the test.

## Common Causes and How to Respond

### Multiple `Act -> Assert` sequences interleaved in one test

Split independent behaviors into separate table cases or dedicated `Test*` functions so each case exercises one behavior linearly:

```go
cache := NewCache()
cache.Add("k", "v")

cache.Clear()

if got := cache.Len(); got != 0 {
  t.Errorf("Len() = %d, want 0", got)
}
```

### Blurred phases or dynamically computed expected values

Use `t.Fatal`/`t.Fatalf` strictly for Arrange preconditions, invoke the unit under test in Act, declare literal `want` values in `testCases`, and separate the three phases with blank lines.

### Single cohesive stateful lifecycle sequence (`Start -> Work -> Stop -> Restart`)

When a test verifies one multi-step state-transition sequence and each intermediate `t.Fatalf` strictly gates a precondition for the final assertion, **Retain** the structure and note the lifecycle invariant briefly.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality` and `go test -race -count=1 ./<pkg>/...`.

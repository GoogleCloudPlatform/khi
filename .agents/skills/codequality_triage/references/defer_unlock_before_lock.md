# `defer_unlock_before_lock`

## Why This Rule Exists

Deferring `Unlock()` or `RUnlock()` before acquiring `Lock()` or `RLock()` panics with `sync: unlock of unlocked mutex` if an early return or panic happens between the two lines, and leaves the mutex corrupted.

## Common Causes and How to Respond

### Transposed lock and defer statements in a method

Acquire the lock first and place `defer Unlock()` or `defer RUnlock()` immediately on the following line:

```go
s.mu.Lock()
defer s.mu.Unlock()
```

After fixing the reported line, inspect sibling methods touching the same mutex to confirm every lock acquisition follows the same order.

### Conditional lock acquisition (`TryLock()` or branch-local lock)

Place `defer Unlock()` inside the branch immediately after the lock succeeds so unlock runs solely when the lock is actually held:

```go
if !s.mu.TryLock() {
  return false
}
defer s.mu.Unlock()
```

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.

# `exported-member-doc`

- **Category**: Blocking Convention (`MUSTFIX`)
- **Scope**: Exported Go `struct` fields and `interface` methods in production files
- **Threshold / Trigger**: Every exported struct field and interface method has a non-empty GoDoc comment ending with `.`

## What This Rule Checks

Verifies that every exported struct field and every exported interface method on an exported Go type carries a clear GoDoc comment ending with a period (`.`).

## General Remediation Techniques

1. **Write a concise GoDoc sentence starting with the member name**: Follow `.agents/rules/comment-guideline.md` by starting with the exact symbol name followed by a third-person singular verb and ending with a period:

   ```go
   // CacheConfig configures cache capacity and expiration behavior.
   type CacheConfig struct {
     // MaxEntries bounds the maximum number of items retained in memory.
     MaxEntries int
   }

   // EntryStore persists and retrieves normalized entries.
   type EntryStore interface {
     // Get returns the stored entry for key and reports whether it was found.
     Get(key string) (Entry, bool)
   }
   ```

2. **Describe intent, units, and contracts**: State units (such as nanoseconds or milliseconds), default behavior on zero values, or concurrency contracts so readers understand how the field or method behaves.
3. **Unexport package-private members when external access is unnecessary**: If a field or method is only used inside the same package, lowercase its name so the public API stays minimal.

## When to Retain or Escalate

- **Blocking resolution**: Add accurate GoDoc comments ending with `.` (or unexport package-internal members) on every flagged declaration.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`.

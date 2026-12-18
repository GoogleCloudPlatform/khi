---
trigger: always_on
---

# Explicit Limits Rule

Any limit that restricts what a user or caller can do is an explicit specification, not a silent implementation detail.

## Core Principle

Ask one question before adding a threshold: **Does it make something impossible that would otherwise succeed?** (for example, rejecting valid input, returning an error, truncating output, or dropping data—even at API, CLI, MCP, or loaded-data boundaries).

- **If yes:** Do not add it unless the user asked for it (or it is listed under [Approved Exceptions](#approved-exceptions) below). Never invent capability-restricting limits on your own (for example, `MaxDirectives = 200`, `MaxEmbedOutputBytes = 128 * 1024`, or `MaxRenderedReportBytes = 16 * 1024 * 1024`), even defensively or to match nearby code.
- **If no:** No approval is needed. Limits that only tune performance or internal execution without rejecting, failing, truncating, or dropping valid data are fine (for example, initial slice/map capacity, worker concurrency, buffer size, or chunk/page size when all data is still processed).

## When a Limit Seems Functionally Necessary

Only when a capability-restricting limit is genuinely necessary (such as for correctness, an unlisted external/runtime hard limit, or a concrete resource-exhaustion risk), **stop and consult the user before adding it** with:

1. **Why it is necessary:** the concrete constraint or failure mode without it.
2. **Condition and value:** what is bounded, the proposed threshold with units, and whether it is fixed or configurable.
3. **Behavior when exceeded:** for example, returning an error, truncating, or dropping data.

## Approved Exceptions

These standing external or runtime hard limits may be enforced without asking again (documented in `docs/en/architecture/khi-file-format.md`). Prefer splitting or chunking over rejecting data whenever possible so callers can still process full inputs.

- **Protobuf single-message parser limit (64 MiB / `64 * 1024 * 1024` bytes) and 2 GiB single-string or file limit:** e.g., splitting `.khi` chunks or bounding an unsplittable message such as `MetadataChunk` or `TimelineStyleChunk`.
- **Chrome JavaScript runtime string size limit (500 MB):** when loading or parsing serialized text in the browser.

Keep this list limited to small, stable external or runtime constraints. `scripts/codequality` passes this file via `reference_files` from `--trusted-root` (the base branch in PR CI) to evaluate `go_code_quality/unrequested_limits`, so add new standing exceptions here only after user approval (feature-specific limits requested for one feature do not need to be listed).

Leave pre-existing limits untouched unless they are part of the task.

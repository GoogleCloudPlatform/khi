---
name: khi-investigation
description: Investigates Kubernetes cluster incidents and diagnoses unexpected Pod, Node, or resource behavior using Kubernetes History Inspector (KHI) timelines, logs, and resource revisions. Use when KHI is running and the user asks to troubleshoot a cluster issue or analyze cluster history.
---

# Investigating Kubernetes Clusters with KHI

Produce crisp, visual-first troubleshooting reports backed by annotated KHI timeline figures and verified log evidence.

## Investigation Workflow

1. **Locate or create the inspection**:
   - Read `khi://inspections` to find an inspection covering the target cluster and time range with `Status: DONE`.
   - If none matches, follow [Creating an Inspection](#creating-an-inspection). If `Status: RUNNING`, call `wait_inspection` until it completes.
2. **Read inspection metadata and vocabulary first**:
   - Read `khi://inspections/{id}` for core labels, executed queries, log counts, task reports, insights, and `Filter vocabulary` (`path` keys, `timelineType` values, `logType` values, and `severity` constants).
3. **Narrow resources and time windows within budget**:
   - Start with `search_timelines` filtered by namespace, kind, or `minSeverity(WARNING)` to map affected subtrees, event/revision counts, and compressed revision state transitions (`states`).
   - Drill into candidate timelines with narrow-window `get_timeline_logs` and `get_resource_revisions` / `get_resource_diff` / `get_resource_manifest`.
   - Combine related patterns with `||` in `search_logs` (narrowed by `timelineQuery` and time window) rather than running dozens of single-term scans.
   - Use `get_log` selectively when you need the full YAML payload of a key causal log; do **not** call `get_log` in bulk just to collect Cloud Logging `insertId`s — `render_timelines` already echoes resolved `insertId`s and KHI pointers for every marker and excerpt card.
4. **Render focused, annotated timeline figures with `render_timelines`**:
   - Read `references/render-timelines.md` before calling `render_timelines`.
   - Render 2–3 focused figures by default (up to 4 only when distinct phases or failure waves genuinely require it), each with 3–4 bottom-deck excerpt cards (one clean horizontal row).
   - Visually inspect each returned PNG. Call `parentSceneId` refinement **only** when the PNG has actual overlap, clipping, or missing causal context — do not refine for minor cosmetic tweaks.
5. **Write a crisp 2-layer report and validate it**:
   - Follow [2-Layer Report Structure](#2-layer-report-structure) and copy exact `Badge`, `UTC Time`, `KHI Pointer`, and `Cloud Logging insertId` values straight from each figure's `## Resolved evidence` table.
   - Call `validate_report` on the complete draft Markdown report and resolve every finding (0 findings) before delivering the final answer.

## Query & Render Efficiency Budget

- **Stay lean on large inspections**: Aim for **<= 15 `search_logs` calls** total by favoring `search_timelines`, narrow-window `get_timeline_logs` (bounded `filter.startTime`/`filter.endTime` and compact `pageSize`), and combined `||` log queries over repeated full-window `body(...)` scans.
- **Avoid bulk `get_log` harvesting**: Never loop `get_log` across dozens of logs just to assemble the Layer 2 table; rely on `render_timelines`'s `## Resolved evidence` table for resolved `logId`, `revisionIndex`, and `insertId` values.
- **Render intentionally**: Default to **2–3 figures** (max 4 when phases/waves demand separation) with **3–4 excerpt cards per figure** and minimal `parentSceneId` retries.

## Visual-First Reporting Principles

- **Conciseness first (Layer 1 target ~4k–7k chars)**: Lead with conclusions and visuals. Never dump raw logs, multi-line YAML payloads, redundant narrative prose paragraphs, ASCII/Mermaid timelines, or decorative ASCII/Unicode box-drawing banners (`┌───┐`, `═══`) in TL;DR or headings — use clean standard Markdown headings, bold labels, and bullets.
- **1:1 Claim-to-Figure Pairing**: Pair every major causal claim with an inline Markdown image (`![Caption](imageUrl)` — never a bare link or URL alone), its clickable `Interactive URL`, and 3–5 concise single-line badge-keyed bullets (`[1]`, `[E1]`).
- **Split Distinct Phases, Waves, or Comparisons**: Do not cram a multi-hour or multi-phase incident into one overcrowded chart. Separate distinct causal phases (trigger vs. cascade vs. recovery), distinct waves, or failure-vs-control comparisons into tightly framed figures.

## 2-Layer Report Structure

### Layer 1: Concise Human Summary (~4k–7k chars)

1. **TL;DR** (2–3 tight lines): Root cause, blast radius, and exact UTC window.
2. **Claim Blocks** (one per figure / key finding):
   - **Claim heading + 1-sentence conclusion**.
   - **Embedded figure**: `![Figure N: concise descriptive caption](<imageUrl>)`
   - **Interactive link**: `[Open interactive scene in KHI](<interactiveUrl>)`
   - **Badge walkthrough**: 3–5 concise, single-line bullets keyed by chart badges (`[E1]`, `[1]`, `[E2]`) tracing cause -> effect. Do **not** add a duplicate prose paragraph or subsection repeating what the badge bullets already explain.
3. **Ruled-Out Noise & Control Facts**: 2–4 crisp bullets separating coincidental warnings or unaffected controls from the root cause.
4. **Recommended Actions**: 2–4 crisp, actionable remediation and prevention bullets grounded in observed evidence.

### Layer 2: Collapsible Technical Evidence (Bottom of Report)

Place full traceability tables, interactive links, and Web UI filters inside a single collapsible `<details>` block at the end of the report:

````markdown
<details>
<summary>Technical Evidence & Reproducibility</summary>

| Figure | Badge | UTC Time | Resource | KHI Pointer (timelineId / logId / revisionIndex) | Cloud Logging insertId | Summary |
| --- | --- | --- | --- | --- | --- | --- |
| Fig 1 | E1 | 2026-01-15T10:12:04Z | pod · default/api-7f8b | timelineId=42 / logId=910 / revisionIndex=3 | `abc123xyz` | Deployment image updated |

### Interactive Scenes & Applied Filters

- Figure 1: [Open interactive scene](<interactiveUrl>)

```yaml
# Paste the Applied filter YAML from render_timelines / search_timelines here
```

</details>
````

## Tool & Filter Hygiene

- Read `references/cel-timeline.md` before writing `timelineQuery` or `timelineExclusionQuery`, and `references/cel-log.md` before writing `logQuery`.
- **All IDs are strings everywhere**: Pass `timelineId`, `logId`, and `timelineIds` as strings (e.g., `"42"`, `"1089"`, `["42", "57"]`) across every KHI MCP tool, including inside `render_timelines.annotations`. `get_log` accepts a single `logId` string (not a batch array).
- **Nest filter fields under `filter` and use exact schema parameter names**:
  - `get_timeline_logs` accepts `inspectionId`, `timelineId`, `filter: { logQuery, startTime, endTime }`, `pageSize`, and `pageToken` — never pass `startTime`/`endTime`/`logQuery` at the top level, never pass `timelineQuery` or `minSeverity` inside `filter`, and never invent aliases like `limit`, `offset`, `sampleLimit`, `maxResults`, or `startIndex`.
  - `search_timelines` accepts `inspectionId`, `filter`, `maxDepth`, and `maxNodes`; `search_logs` accepts `inspectionId`, `filter`, `maxTimelines`, and `maxSampleLogs`; `render_timelines` also nests query/time fields under `filter`.
  - `get_resource_revisions` is the single exception and takes top-level `startTime`/`endTime` plus `pageSize`/`pageToken`.
- **Keep `path[...]` in timeline queries only**: Never reference `path[...]` inside `logQuery`.
- **Use integer severity constants**: Write `severity >= ERROR` or `minSeverity(WARNING)` without quotes — never string literals like `"ERROR"`. Use `body("severity", "ERROR")` to match the raw Cloud Logging severity field.
- **Use only vocabulary values**: Use only the `path` keys, `timelineType` values, and `logType` values listed in `Filter vocabulary`.

## Report Validation (`validate_report`)

`validate_report` checks every non-fenced inline code span (`` `...` ``) verbatim against the inspection logs (summaries and serialized YAML bodies). KHI synthetic identifiers (`scn_*`, `inspection-*`, `khi://...`), `http://`/`https://` URLs, pointer expressions (`timelineId=...`, `logId=...`, `revisionIndex=...`), wildcard globs (`prefix-*`), standard Kubernetes kind names and manifest field paths (`PodDisruptionBudget`, `limits.cpu`), and UTC time ranges (`07:15:00Z–07:20:00Z`) are automatically exempted, while concrete resource names, error strings, and Cloud Logging `insertId`s remain strictly verified.

- **Backtick verbatim log/manifest values**: exact resource/pod/node/namespace/container names, exact Cloud Logging `insertId`s, exact Kubernetes reasons/error strings, and image tags.
- **Copy `insertId`s from tool text, never OCR from PNGs**: Copy exact `insertId` strings from `render_timelines`'s `## Resolved evidence` table or `get_log` output to avoid character transcription typos.
- **Keep non-log labels plain**: Keep chart badges (`[1]`, `[E1]`), formatted clock times, compact resource paths containing ` · `, and derived counts/percentages out of inline backticks; put `Applied filter` YAML in fenced code blocks (` ```yaml `).
- Resolve every finding reported by `validate_report` and re-run until it returns 0 findings.

## Creating an Inspection

1. Read `khi://inspection-types` to find `inspectionTypeId`, then call `create_inspection` to create a session and list selectable features.
2. Call `update_inspection_features` with the complete list of `enabledFeatureIds`.
3. If a form field has `Type: file`, call `request_file_upload` with `fieldId` for a single-use `PUT` URL, upload with `curl --fail-with-body -X PUT --data-binary @<file> '<URL>'`, and verify `Upload: COMPLETED` in the next `dry_run_inspection` response.
4. Repeat `dry_run_inspection` with `parameters` (strings for text fields, string arrays for sets, booleans for checkboxes; all times in UTC RFC3339) until `Errors: 0`. Pass `fieldId` to expand truncated options. Follow any `Warning` or `Info` hints before running.
5. Call `run_inspection` with the validated `parameters`, then call `wait_inspection` until the status is no longer `RUNNING`. Use `cancel_inspection` to abort if needed.

## Reading More (Pagination and Truncation)

- `pageToken`: When the last line of `get_timeline_logs` or `get_resource_revisions` is `pageToken: "..."`, pass that exact `pageToken` to read the next page.
- `byteOffset`: When the last line of `get_log`, `get_resource_manifest`, or `get_resource_diff` is `byteOffset: N`, pass that `byteOffset` to read the remainder. For `get_resource_manifest`, always pass `byteOffset` together with the `revisionIndex` shown in the response.

## Handling Errors

The first line of a tool error is `Error: <CODE>`.

- `Error: WORKBENCH_LOADING`: The inspection is still loading or indexing. Wait for the duration stated in the error and retry the same tool.
- `Error: INVALID_CEL`: Fix the CEL expression using the error message, `"Did you mean"` suggestions, and `Filter vocabulary`, then retry.
- `Error: NO_TIMELINES_MATCHED`: No timelines matched the `render_timelines` filter or `timelineIds`. Verify the filter and IDs with `search_timelines`, adjust the window or selection, and retry.
- `Error: GOOGLE_CLOUD_AUTH`: Application Default Credentials are missing or expired. Ask the user to run `gcloud auth application-default login` in their terminal, then retry.
- For `render_timelines` annotation and scene errors (`ANCHOR_OUT_OF_VIEWPORT`, `SLICE_QUERY_NOT_FOUND`, `UNKNOWN_PALETTE_ID`, `SCENE_EXPIRED`), see `references/render-timelines.md`.

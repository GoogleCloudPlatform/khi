---
name: khi-investigation
description: Investigates Kubernetes cluster incidents and diagnoses unexpected Pod, Node, or resource behavior using Kubernetes History Inspector (KHI) timelines, logs, and resource revisions. Use when KHI is running and the user asks to troubleshoot a cluster issue or analyze cluster history.
---

# Investigating Kubernetes Clusters with KHI

Produce crisp, visual-first troubleshooting reports backed by annotated KHI timeline figures and verified log evidence.

## Investigation Workflow

1. **Locate or create the inspection**:
   - Read `khi://inspections` to find an inspection covering the target cluster and time range with `Status: DONE`.
   - If the `.khi` archive lives in configured remote storage, read `khi://remote-storage` to verify `Status: ENABLED`, browse with `list_remote_files`, and import it with `import_remote_inspection` (polling with `wait_remote_transfer` or aborting with `cancel_remote_transfer` if a transfer returns `IN_PROGRESS`).
   - If none matches, follow [Creating an Inspection](#creating-an-inspection). If `Status: RUNNING`, call `wait_inspection` until it completes.
2. **Read inspection metadata and vocabulary first**:
   - Read `khi://inspections/{id}` for core labels, executed queries, log counts, task reports, insights, and `Filter vocabulary` covering `path` keys, `timelineType` values, `logType` values, and `severity` constants.
3. **Narrow resources and time windows efficiently**:
   - Start with `search_timelines` filtered by namespace, kind, or `minSeverity(WARNING)` to map affected subtrees, event and revision counts, and compressed revision state transitions in `states`.
   - Drill into candidate timelines with `get_timeline_logs` scoped to narrow time windows and with `get_resource_revisions`, `get_resource_diff`, and `get_resource_manifest`.
   - Combine related patterns with `||` in `search_logs`, scoped by `timelineQuery` and a focused time window.
   - Call `get_log` selectively when you need the full YAML payload of a key causal log; read `render_timelines`'s `## Resolved evidence` table for quick verification of `insertId` values and KHI pointers, and use `khi:embed` directives with `render_report` to insert full evidence into the report.
4. **Render focused, annotated timeline figures with `render_timelines`** (when the renderer is enabled; servers started with `--mcp-disable-renderer`, including the `slim` image, omit `render_timelines`, so rely on structured tool outputs instead):
   - Read `references/render-timelines.md` before calling `render_timelines`.
   - Render one focused figure for each distinct causal phase, failure wave, or affected-versus-control comparison.
   - Place up to 3 bottom-deck excerpt cards and 3–6 markers on each figure so card text stays legible in document viewers; when a phase needs additional evidence cards, render a separate figure.
   - Visually inspect each returned PNG to confirm every pin and badge sits on a visible log dot or revision boundary and that labels do not overlap or clip. Refine a scene with `parentSceneId` when needed.
5. **Write a crisp 2-layer draft, validate, and expand with `render_report`**:
   - Follow [2-Layer Report Structure](#2-layer-report-structure) and place `<!-- khi:embed ... -->` YAML directives starting at column 0 (see `khi://report-embedders`) for Layer 2 traceability tables, raw log excerpts, and log queries instead of transcribing them by hand.
   - For full report files, call `request_report_upload` for a one-time `PUT` URL, upload the draft Markdown file with `curl --fail-with-body -X PUT --data-binary @<file> '<URL>'`, and call `validate_report` with `reportUploadId`, `mode: "draft"` (default), and all consulted `inspectionIds` (or pass inline `report` up to 4 MiB for short writeups).
   - Resolve `error` findings and replace any `raw-log-embed` warnings with `khi:embed` directives, then call `render_report` reusing the same `reportUploadId` (before its 30-minute TTL expires) to expand directives deterministically and download the final Markdown with `curl --fail-with-body -o <file> '<URL>'`.
   - When verifying an already-rendered report after manual edits (or before running `render_report` with `stripMarkers: true`), re-upload the rendered file (which must have been generated with `stripMarkers: false` to preserve markers) and call `validate_report` with `mode: "final"`.

## Query & Render Efficiency

- **Stay lean on large inspections**: Discover affected resources with `search_timelines`, inspect targeted timelines with bounded `filter.startTime`, `filter.endTime`, and compact `pageSize` in `get_timeline_logs`, and combine related log patterns with `||` in `search_logs`.
- **Reuse resolved evidence**: Use `render_timelines`'s `## Resolved evidence` output to read and inspect assigned badges, then embed the Layer 2 traceability table or detail sections with a `timeline_evidence` directive keyed by `sceneId` instead of transcribing every row. Do not loop `get_log` in bulk solely to collect `insertId` values; reserve `get_log` for causal logs whose payload you need to inspect.
- **Frame each figure cleanly**: Render one tightly framed figure per distinct causal phase, wave, or comparison, with up to 3 excerpt cards per figure so every scene is readable on the first render.

## Visual-First Reporting Principles

- **Conciseness first**: Lead Layer 1 with conclusions, visual timelines, and structured tables using standard Markdown headings, bold labels, and bullets. Place multi-line YAML excerpts and full traceability tables in the collapsible Layer 2 appendix.
- **1:1 Claim-to-Figure Pairing**: Pair each causal claim with a dedicated `### Figure N` heading, a 1–2 sentence **What to read** takeaway pointing out the visual contrast or causal signal, an inline Markdown image `![Caption](imageUrl)`, its clickable `Interactive URL`, and a badge-keyed timeline table `| Badge | Time (UTC) | Component | Event |` using short role names.
- **Separate Distinct Phases, Waves, and Comparisons**: Give each distinct causal phase, failure wave, or affected-versus-control comparison its own tightly framed figure.

## 2-Layer Report Structure

### Layer 1: Concise Human Summary

1. **Summary (TL;DR)** — start directly with concise single-sentence bullets and place environment metadata in Layer 2:
   - **Symptom**: Observed user or cluster impact and exact UTC window.
   - **Key finding**: Verified trigger or root cause.
   - **Side finding**: Include when a distinct secondary issue is worth tracking.
   - **Status / Next action**: Current state and immediate next step.
2. **Timeline Overview (`<YYYY-MM-DD>` UTC)** — high-level macro chronology of major incident milestones using short role names from Layer 2:
   `| Time (UTC) | Cluster / Component | Phase | What happened |`
3. **Claim / Figure Blocks** — add one `### Figure N` subsection for each figure:
   - **Figure heading**: `### Figure N: <Claim-driven title>`
   - **What to read**: 1–2 plain-language sentences stating the visual contrast, stall, or state transition to look for in the figure.
   - **Embedded figure and interactive link**: `![Figure N: concise descriptive caption](<imageUrl>)` followed by `[Open interactive scene in KHI](<interactiveUrl>)`.
   - **Per-figure timeline table**: `| Badge | Time (UTC) | Component | Event |` keyed by chart badges `[1]`, `[E1]`, `[E2]` using short role names from Layer 2 to trace cause to effect directly beneath the image.
4. **Ruled-Out Noise & Control Facts**: Concise bullets separating coincidental warnings or unaffected controls from the root cause.
5. **Recommended Actions**: Actionable remediation and prevention bullets grounded in observed evidence.

### Layer 2: Collapsible Appendix & Technical Evidence

Place environment mappings, full traceability tables, pivotal log excerpts, and interactive scene links inside a single collapsible `<details>` block at the end of the report:

````markdown
<details>
<summary>Appendix: Technical Evidence & Reproducibility</summary>

### Environment & Resource Mapping

| Short role | Cluster / Namespace | Full resource name |
| --- | --- | --- |
| API pod | prod-app-cluster / default | `api-7f8b9c6d4-xk2p9` |

### Detailed Timeline & Traceability

<!-- khi:embed
type: timeline_evidence
args:
  sceneId: "<sceneId>"
-->

### Key Log Excerpts & Queries

<!-- khi:embed
type: log
args:
  inspectionId: "<inspectionId>"
  logId: "<logId>"
-->

<!-- khi:embed
type: log_query
args:
  inspectionId: "<inspectionId>"
  logId: "<logId>"
-->

### Interactive Scenes

- Figure 1: [Open interactive scene](<interactiveUrl>)

</details>
````

Include the tool's `Applied filter` YAML in a fenced `yaml` block when paired with a KHI link or when the user asks for the Web UI filter.

## Tool & Filter Hygiene

- Read `references/cel-timeline.md` before writing `timelineQuery` or `timelineExclusionQuery`, and `references/cel-log.md` before writing `logQuery`.
- **Pass all IDs as strings**: Pass `timelineId`, `logId`, and `timelineIds` as strings such as `"42"`, `"1089"`, and `["42", "57"]` across every KHI MCP tool, including inside `render_timelines.annotations`. Call `get_log` with a single `logId` string per invocation.
- **Use exact schema parameter names and nesting**:
  - `get_timeline_logs` accepts `inspectionId`, `timelineId`, `filter: { logQuery, startTime, endTime }`, `pageSize`, and `pageToken`. Do not pass `startTime`, `endTime`, or `logQuery` at the top level or invent aliases such as `limit` or `offset`, because strict schema validation rejects unknown keys; nest query and time bounds inside `filter` and paginate with `pageSize` and `pageToken`.
  - `search_timelines` accepts `inspectionId`, `filter`, `maxDepth`, and `maxNodes`; `search_logs` accepts `inspectionId`, `filter`, `maxTimelines`, and `maxSampleLogs`; `render_timelines` also nests query and time fields under `filter`.
  - `get_resource_revisions` takes top-level `startTime`, `endTime`, `pageSize`, and `pageToken`.
  - `validate_report` accepts `inspectionIds` (a non-empty array of every inspection ID consulted for the report), optional `mode` (`"draft"` default or `"final"`), and either `reportUploadId` (from `request_report_upload` after uploading the Markdown file via HTTP `PUT`) or inline `report` (up to 4 MiB), not both.
  - `render_report` accepts `inspectionIds`, either `reportUploadId` (reusable across `validate_report` and `render_report`) or inline `report`, optional `stripMarkers` (default `false`), optional `outputMode` (`"artifact"` default or `"inline"` up to 64 KiB), and optional `fileName` (default `"report.md"`).
- **Keep `path[...]` in timeline queries**: Do not reference `path[...]` inside `logQuery`, because log CEL evaluates individual log entries rather than timeline hierarchy paths and returns `INVALID_CEL`; filter resource paths in `timelineQuery` instead.
- **Use integer severity constants**: Write unquoted constants such as `severity >= ERROR` or `minSeverity(WARNING)`. Do not quote severity constants as strings such as `"ERROR"`, because `severity` is an integer enum and string comparison fails with `INVALID_CEL`; use `body("severity", "ERROR")` when matching the raw Cloud Logging severity string.
- **Use `Filter vocabulary` values**: Use only the `path` keys, `timelineType` values, and `logType` values listed in `Filter vocabulary`.

## Report Validation & Embedding (`validate_report`, `render_report`)

`validate_report` checks non-fenced inline code spans (`` `...` ``) against the union of logs across all specified `inspectionIds` (`log-existence`), checks `khi:embed` directive syntax and targets (`embed-syntax`, `embed-directive`), and emits `warning` findings for raw log or LQL fenced blocks outside expanded embeds (`raw-log-embed`). Each finding reports a `Severity` (`error` or `warning`). Pass every inspection ID you read during the investigation so cross-inspection reports do not trigger false-positive findings.

- **Use `khi:embed` directives for verbatim evidence**: Read `khi://report-embedders` for the full schema of registered embedders (`log`, `log_query`, `timeline_evidence`). Place each directive starting at column 0 on its own lines with surrounding blank lines, and write valid YAML under `type` and `args` (unknown keys and duplicate keys are rejected; for example, `logId: "1089"`). For `log`, `includeManagedFields` defaults to `false` (stripping `metadata.managedFields` recursively). Note that OSS `render_report` outputs log YAML verbatim without masking credentials or sensitive fields; narrow sensitive logs with `paths` or review output before sharing.
- **Upload once, validate in `draft`, then render**: Call `request_report_upload`, upload the draft with `curl --fail-with-body -X PUT --data-binary @./path/to/report.md '<URL>'`, validate with `validate_report` (`mode: "draft"`), and then call `render_report` with the same `reportUploadId` (reusable until it expires). Download the returned `.md` URL instead of pasting large logs through LLM context. Call `request_report_upload` again after editing the draft file.
- **Verify rendered output in `final` mode when needed**: `validate_report` with `mode: "final"` rejects unexpanded single directives (`UNEXPANDED_DIRECTIVE`) and re-renders every `khi:embed:begin` / `khi:embed:end` block deterministically to catch edits (`EMBED_BODY_MISMATCH`). Run `mode: "final"` on a `stripMarkers: false` rendered report before calling `render_report` with `stripMarkers: true`. If a scene expired after 30 minutes, `mode: "final"` emits a `warning` (`EMBED_UNVERIFIED`) and falls back to `log-existence` / `raw-log-embed`; re-run `render_timelines` and `render_report` when strict verification is required.
- **Backtick verbatim log and manifest values**: Wrap exact resource, pod, node, namespace, and container names, exact Cloud Logging `insertId` values, exact Kubernetes reasons and error strings, verified dotted YAML field paths, and image tags in inline backticks.
- **Copy `insertId` values from tool output**: When citing an `insertId` inline in prose, copy it verbatim from `render_timelines`'s `## Resolved evidence` table or `get_log` output—never transcribe it by visually reading PNG screenshots.
- **Keep non-log labels plain**: Write KHI internal IDs (`inspection-*`, `scn_*`, `timelineId=...`), Markdown links, UTC time ranges, chart badges `[1]` and `[E1]`, compact resource paths containing ` · `, and derived counts or percentages as plain text. Do not wrap non-log labels in inline backticks, because `validate_report` validates every inline code span against inspection logs.
- Resolve every `error` finding reported by `validate_report` and re-run until no unexpected errors or warnings remain.

## Creating an Inspection

1. Read `khi://inspection-types` to find `inspectionTypeId`, then call `create_inspection` to create a session and list selectable features. When running multiple inspections on the same KHI server, inspect and reset sticky default filters such as node-name filters inherited from an earlier inspection.
2. Call `update_inspection_features` with the complete list of `enabledFeatureIds`.
3. If a form field has `Type: file`, call `request_file_upload` with `fieldId` for a single-use `PUT` URL, upload with `curl --fail-with-body -X PUT --data-binary @<file> '<URL>'`, and verify `Upload: COMPLETED` in the next `dry_run_inspection` response.
4. Repeat `dry_run_inspection` with `parameters` — strings for text fields, string arrays for sets, booleans for checkboxes, and UTC RFC3339 timestamps — until `Errors: 0`. Pass `fieldId` to expand truncated options. Review the planned queries and `Warning` or `Info` hints before running; `dry_run_inspection` validates parameters and surfaces general duration guidance rather than log-byte estimates, so size the time window to the target incident on large clusters.
5. Call `run_inspection` with the validated `parameters`, then call `wait_inspection` until the status is no longer `RUNNING`. Use `cancel_inspection` to abort if needed.
6. Optionally, call `export_inspection` with `inspectionId` for a short-lived HTTP `GET` URL to download a completed `.khi` file locally, or call `save_inspection_to_remote` when `khi://remote-storage` is enabled and writable (use `wait_remote_transfer` / `cancel_remote_transfer` for asynchronous transfers).

## Reading More (Pagination and Truncation)

- `pageToken`: When the last line of `get_timeline_logs`, `get_resource_revisions`, or `list_remote_files` is `pageToken: "..."`, pass that exact `pageToken` to read the next page.
- `byteOffset`: When the last line of `get_log`, `get_resource_manifest`, or `get_resource_diff` is `byteOffset: N`, pass that `byteOffset` to read the remainder. For `get_resource_manifest`, always pass `byteOffset` together with the `revisionIndex` shown in the response.

## Handling Errors

The first line of a tool error is `Error: <CODE>`.

- `Error: WORKBENCH_LOADING`: The inspection is still loading or indexing. Wait for the duration stated in the error and retry the same tool.
- `Error: INSPECTION_NOT_READY`: The inspection has not finished with `Status: DONE` (for example, `RUNNING`, `ERROR`, or `CANCELLED`). Wait with `wait_inspection` or inspect why it failed before calling `validate_report` or `export_inspection`.
- `Error: INVALID_PARAMETERS`: One or more values passed to `dry_run_inspection` or `run_inspection` have the wrong type (pass strings, booleans, or string arrays, and upload `Type: file` fields with `request_file_upload`).
- `Error: INVALID_CEL`: Fix the CEL expression using the error message, `"Did you mean"` suggestions, and `Filter vocabulary`, then retry.
- `Error: REPORT_UPLOAD_PENDING` / `REPORT_UPLOAD_EXPIRED` / `REPORT_UPLOAD_NOT_FOUND`: For `PENDING`, finish the HTTP `PUT` to the URL from `request_report_upload` and retry `validate_report`; for `EXPIRED` or `NOT_FOUND`, call `request_report_upload` again and re-upload.
- `Error: NO_TIMELINES_MATCHED`: No timelines matched the `render_timelines` filter or `timelineIds`. Verify the filter and IDs with `search_timelines`, adjust the window or selection, and retry.
- `Error: RENDER_FAILED`: Headless Chrome failed to render the scene; check the error message, reduce scope if needed, or fall back to text evidence.
- `Error: GOOGLE_CLOUD_AUTH`: Application Default Credentials are missing or expired. Ask the user to run `gcloud auth application-default login` in their terminal, then retry.
- `Error: EMBED_VALIDATION_FAILED`: One or more `khi:embed` directives failed validation or rendering (for example, `INVALID_ARGUMENT`, `EMBED_TARGET_NOT_FOUND`, `SCENE_UNAVAILABLE`, `EMBED_LIMIT_EXCEEDED`). No artifact is issued; fix all listed lines, re-upload, and retry.
- `Error: RENDERED_REPORT_TOO_LARGE_FOR_INLINE`: The rendered Markdown exceeded the 64 KiB `outputMode: "inline"` limit. Retry with `outputMode: "artifact"` (the default) to download the file.
- For `render_timelines` annotation and scene errors (`INVALID_ANCHOR`, `ANCHOR_FILTERED_OUT`, `ANCHOR_OUT_OF_VIEWPORT`, `SLICE_QUERY_NOT_FOUND`, `UNKNOWN_PALETTE_ID`, `SCENE_EXPIRED`, `SCENE_NOT_FOUND`), see `references/render-timelines.md`.
- Remote storage tool errors (such as `REMOTE_STORAGE_DISABLED`, `READ_ONLY`, `OUT_OF_SCOPE`, `ALREADY_EXISTS`, `PERMISSION_DENIED`, `UNAUTHENTICATED`, `INVALID_KHI_FILE`, `NOT_FOUND`, `INVALID_ARGUMENT`) include inline recovery hints; check `khi://remote-storage` first for provider capabilities and required parameters.

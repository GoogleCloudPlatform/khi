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
   - Render 2–3 focused figures by default (up to 4 only when distinct phases or failure waves genuinely require it), each with 2–3 bottom-deck excerpt cards (up to 4 max; 4+ side-by-side cards shrink card text in narrow document viewers) and 3–6 markers.
   - Visually inspect each returned PNG. Call `parentSceneId` refinement **only** when the PNG has actual overlap, clipping, or missing causal context — do not refine for minor cosmetic tweaks.
5. **Write a crisp 2-layer report and validate it**:
   - Follow [2-Layer Report Structure](#2-layer-report-structure) and copy exact `Badge`, `UTC Time`, `KHI Pointer`, and `Cloud Logging insertId` values straight from each figure's `## Resolved evidence` table.
   - Call `validate_report` on the complete draft Markdown report and resolve every finding (0 findings) before delivering the final answer.

## Query & Render Efficiency Budget

- **Stay lean on large inspections**: Aim for **<= 15 `search_logs` calls** total by favoring `search_timelines`, narrow-window `get_timeline_logs` (bounded `filter.startTime`/`filter.endTime` and compact `pageSize`), and combined `||` log queries over repeated full-window `body(...)` scans.
- **Avoid bulk `get_log` harvesting**: Never loop `get_log` across dozens of logs just to assemble the Layer 2 table; rely on `render_timelines`'s `## Resolved evidence` table for resolved `logId`, `revisionIndex`, and `insertId` values.
- **Render intentionally**: Default to **2–3 figures** (max 4 when phases/waves demand separation) with **2–3 excerpt cards per figure** (max 4) and minimal `parentSceneId` retries.

## Visual-First Reporting Principles

- **Conciseness first (Layer 1 target ~4k–7k chars)**: Lead with conclusions and visuals. Never dump raw logs, multi-line YAML payloads, redundant narrative prose paragraphs, ASCII/Mermaid timelines, or decorative ASCII/Unicode box-drawing banners (`┌───┐`, `═══`) in TL;DR or headings — use clean standard Markdown headings, bold labels, and bullets.
- **1:1 Claim-to-Figure Pairing**: Pair every major causal claim with a dedicated `###` figure heading, a 1–2 sentence **What to read** takeaway pointing out the visual contrast or causal signal, an inline Markdown image (`![Caption](imageUrl)` — never a bare link or URL alone) with its clickable `Interactive URL`, and a compact badge-keyed timeline table (`| Badge | Time (UTC) | Component | Event |`, 3–6 rows using short role names).
- **Split Distinct Phases, Waves, or Comparisons**: Do not cram a multi-hour or multi-phase incident into one overcrowded chart. Separate distinct causal phases (trigger vs. cascade vs. recovery), distinct waves, or failure-vs-control comparisons into tightly framed figures.

## 2-Layer Report Structure

### Layer 1: Concise Human Summary (~4k–7k chars)

1. **Summary (TL;DR)** — start directly with 4 single-sentence bullets (keep project/cluster metadata in Layer 2):
   - **Symptom**: Observed user or cluster impact and exact UTC window.
   - **Key finding**: Verified trigger or root cause.
   - **Side finding** *(optional)*: Distinct secondary issue worth tracking.
   - **Status / Next action**: Current state and immediate next step.
2. **Timeline Overview (<YYYY-MM-DD> UTC)** — compact macro chronology (typically 5–8 milestone rows) using short role names (keep full generated names, hashes, and `insertId`s in Layer 2):
   `| Time (UTC) | Cluster / Component | Phase | What happened |`
3. **Claim / Figure Blocks** (one `###` subsection per figure / key finding):
   - **Figure heading**: `### Figure N: <Claim-driven title>`
   - **What to read**: 1–2 plain-language sentences stating what visual contrast, stall, or transition the reader should look for in the figure.
   - **Embedded figure & interactive link**: `![Figure N: concise descriptive caption](<imageUrl>)` followed by `[Open interactive scene in KHI](<interactiveUrl>)`.
   - **Per-figure timeline table**: compact 3–6 row table (`| Badge | Time (UTC) | Component | Event |`) keyed by chart badges (`[1]`, `[E1]`, `[E2]`) using short role names from Layer 2 so readers can trace cause -> effect directly beneath the image without raw node hashes or duplicate prose paragraphs.
4. **Ruled-Out Noise & Control Facts**: 2–4 crisp bullets separating coincidental warnings or unaffected controls from the root cause.
5. **Recommended Actions**: 2–4 crisp, actionable remediation and prevention bullets grounded in observed evidence.

### Layer 2: Collapsible Appendix & Technical Evidence (Bottom of Report)

Place environment mappings, full traceability tables, pivotal log excerpts, and interactive scene links inside a single collapsible `<details>` block at the end of the report:

````markdown
<details>
<summary>Appendix: Technical Evidence & Reproducibility</summary>

### Environment & Resource Mapping

| Short role | Cluster / Namespace | Full resource name |
| --- | --- | --- |
| API pod | prod-app-cluster / default | `api-7f8b9c6d4-xk2p9` |

### Detailed Timeline & Traceability

| Figure | Badge | UTC Time | Resource | KHI Pointer (timelineId / logId / revisionIndex) | Cloud Logging insertId | Summary |
| --- | --- | --- | --- | --- | --- | --- |
| Fig 1 | E1 | 2026-01-15T10:12:04Z | pod · default/api-7f8b | timelineId=42 / logId=910 / revisionIndex=3 | `abc123xyz` | Deployment image updated |

### Key Log Excerpts & Diffs

Include 3–6 pivotal excerpts fetched selectively with `get_log` or `get_resource_diff` (strip `managedFields`, credentials, and tokens) inside fenced code blocks.

### Interactive Scenes

- Figure 1: [Open interactive scene](<interactiveUrl>)

</details>
````

Include the tool's `Applied filter` YAML in a fenced `yaml` block only when paired with a KHI link or explicitly requested for Web UI reproduction.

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

`validate_report` checks every non-fenced inline code span (`` `...` ``) against the inspection logs (summaries and serialized YAML bodies), supporting verbatim matches, log-grounded wildcard globs (`prefix-*`), composite `ns/name` or `key=value` notations, and dotted YAML field paths (`$.spec.containers[0].image`, `status.exitCode`) whose keys exist in the logs.

- **Backtick verbatim log/manifest values**: exact resource/pod/node/namespace/container names, exact Cloud Logging `insertId`s, exact Kubernetes reasons/error strings, verified dotted YAML field paths, and image tags.
- **Copy `insertId`s from tool text, never OCR from PNGs**: Copy exact `insertId` strings from `render_timelines`'s `## Resolved evidence` table or `get_log` output to avoid character transcription typos.
- **Keep non-log labels plain**: Keep KHI internal IDs (`inspection-*`, `scn_*`, `timelineId=...`), URLs (use Markdown links instead), UTC time ranges, chart badges (`[1]`, `[E1]`), compact resource paths containing ` · `, and derived counts/percentages out of inline backticks; put multi-line YAML excerpts or filters in fenced code blocks (` ```yaml `).
- Resolve every finding reported by `validate_report` and re-run until it returns 0 findings.

## Creating an Inspection

1. Read `khi://inspection-types` to find `inspectionTypeId`, then call `create_inspection` to create a session and list selectable features. When running multiple inspections on the same KHI server, verify and explicitly reset any sticky default filters (such as node-name filters) inherited from an earlier inspection.
2. Call `update_inspection_features` with the complete list of `enabledFeatureIds`.
3. If a form field has `Type: file`, call `request_file_upload` with `fieldId` for a single-use `PUT` URL, upload with `curl --fail-with-body -X PUT --data-binary @<file> '<URL>'`, and verify `Upload: COMPLETED` in the next `dry_run_inspection` response.
4. Repeat `dry_run_inspection` with `parameters` (strings for text fields, string arrays for sets, booleans for checkboxes; all times in UTC RFC3339) until `Errors: 0`. Pass `fieldId` to expand truncated options. Review the planned queries and any `Warning` or `Info` hints before running (note that `dry_run_inspection` validates parameters and surfaces general duration hints rather than exact log-byte estimates, so keep windows focused on large clusters).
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

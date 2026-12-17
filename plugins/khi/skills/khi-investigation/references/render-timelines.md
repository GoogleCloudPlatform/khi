# Rendering Annotated Timeline Figures (`render_timelines`)

Use `render_timelines` to turn verified KHI timelines, resource diffs, manifests, and logs into focused, self-explanatory visual evidence for your report.

## Visual Storytelling Checklist

1. **Render one focused figure per causal phase, wave, or comparison**:
   - Separate distinct causal phases such as trigger, failure cascade, and recovery, distinct failure waves, or affected-versus-control comparisons into individual tightly framed figures.
   - Place up to 3 bottom-deck excerpt cards and 3–6 markers on each figure so card text stays legible when embedded in document viewers. Do not place 4 or more excerpt cards on one figure when readers inspect it inline, because horizontal card compression shrinks the font; split additional evidence cards into a separate figure instead.
2. **Frame each figure tightly**:
   - Set `filter.startTime` and `filter.endTime` in UTC RFC3339 closely around the target phase with a brief pre- and post-event buffer so state transitions, markers, and X-axis ticks stay separated horizontally. When an incident spans multi-week mostly-empty gaps, summarize the gap in the macro Timeline Overview table and render tightly framed figures for each active window so X-axis date ticks stay clear.
   - Pass explicit `timelineIds`, `filter.timelineQuery`, or `filter.timelineExclusionQuery` with `maxNodes` set to 10–30 to show causal resources and immediate context rows. Do not use a narrow `filter.logQuery` to narrow rows when it hides anchored logs; `render_timelines` rejects explicit `logId` anchors excluded by `filter.logQuery` with `Error: ANCHOR_FILTERED_OUT`.
   - `rowHighlights` with `includeSubtree: true` highlights already-rendered descendants while preserving your timeline filtering.
3. **Annotate for instant visual reading**:
   - Define semantic roles in `annotations.palette` such as `trigger`, `impact`, `victim`, `recovery`, and `control`, and apply them via `rowHighlights` with `dimUnlistedRows: true`. Co-anchored markers, callouts, spans, connectors, and excerpt cards inherit colors automatically when `paletteId` is omitted.
   - Follow [Anchoring Rules](#anchoring-rules) so every pin and excerpt badge sits on a real log dot or revision boundary rather than floating on an empty row.
   - Add 1–3 bottom-deck evidence cards using `diffExcerpts`, `manifestExcerpts`, and `logExcerpts` to prove the decisive diff, manifest field, or error log directly beneath the timeline.
4. **Inspect the PNG and refine when needed**:
   - Visually inspect every returned PNG before embedding it, checking that:
     - Every pin, dot, and excerpt badge sits directly on a visible log dot or revision boundary (no dots or badges floating on blank rows or mid-bar without a transition).
     - Labels, callouts, and X-axis ticks do not overlap or clip, and the time window frames the causal sequence tightly.
   - Refine a scene with `parentSceneId` when the PNG shows floating pins, label overlap, clipping, overly wide zoom, or missing causal context.
5. **Read `## Resolved evidence` for verification; embed it with `timeline_evidence`**:
   - Every annotated `render_timelines` response includes a deduplicated `## Resolved evidence` Markdown table echoing the exact resolved `Badge`, `Kind`, `UTC Time`, `Resource`, `Principal`, `KHI Pointer (timelineId / logId / revisionIndex)`, `Cloud Logging insertId`, and `Label` for every marker and excerpt card. Co-anchored marker and excerpt pairs sharing one badge merge into a single row, and revision anchors resolve their backing audit log `logId`, `insertId`, and acting `Principal`.
   - Treat `## Resolved evidence` as a read-only reference for checking badges, timestamps, and anchors. When inserting the full evidence table or per-badge detail sections into your report, emit a `timeline_evidence` directive (referencing `sceneId`) and let `render_report` expand it deterministically rather than transcribing rows by hand. Do not call `get_log` solely to collect `insertId` values or OCR UUIDs from PNG screenshots.

## Anchoring Rules

Follow these rules so pins, dots, and excerpt badges always point to real visible timeline evidence:

1. **Combine `logId` only with a linked `timelineId`**:
   - A single log can link to multiple timelines (for example, a kubelet log linked to both a Node row and a Pod or Container row). Setting `timelineId` alongside `logId` is valid to choose which linked row displays the pin or badge.
   - Never guess or pair a `logId` with an unrelated row's `timelineId`. Choose `timelineId` only from timelines actually linked to that `logId`, verified from `search_logs` (`Timelines` column), `get_timeline_logs` (the queried timeline or the `Also on` column), or `get_log` (`## Linked timelines`), or omit `timelineId` to auto-select the most specific linked row.
   - When a log exists only on one row (such as a Node row) and you want to show its impact on another row (such as a Pod row), pin the log on its own linked row and draw a causal arrow to the affected row with `connectors`.
2. **Use `style: "reference"` or `caliper` connectors for timestamps with no backing log**:
   - For back-calculated, estimated, or external timestamps (alerts, tickets, inferred timeouts) that have no log dot or revision boundary on a row, do not use `style: "pin"` (`anchor.time` + `timelineId`), because that draws a dot on empty space.
   - Use `style: "reference"` with `anchor.time` and no `timelineId` (a full-height dash-dot reference line), or use `connectors` with `style: "caliper"` to show elapsed duration.
3. **Prefer `revisionIndex` on `manifestExcerpts`**:
   - When showing a revision transition, pass `revisionIndex` instead of `time` so the badge anchors to an actual revision boundary instead of floating mid-bar on an unchanged state.
   - Use `time` on `manifestExcerpts` only when intentionally showing a static or steady-state configuration active during an unchanged interval.
4. **Do not hide anchored logs with `filter.logQuery`**:
   - Use `filter.timelineQuery`, `filter.timelineExclusionQuery`, or `timelineIds` to narrow visible rows instead of a narrow `filter.logQuery` that filters out anchored log dots.
   - Explicit `logId` anchors excluded by `filter.logQuery` fail with `Error: ANCHOR_FILTERED_OUT`; revision-boundary `revisionIndex` anchors remain allowed.

## Schema & Type Cheat Sheet

Follow these schema rules when building `render_timelines` arguments:

1. **Pass all IDs as strings**: Pass `timelineIds`, `timelineId`, and `logId` as strings such as `"42"`, `"1089"`, and `["42", "57"]` at both the top level and inside `annotations` (`anchor`, `revision`, `manifestExcerpts`, `logExcerpts`, `spans`, `rowHighlights`).
2. **Nest filter fields under `filter`**: Place `timelineQuery`, `timelineExclusionQuery`, `logQuery`, `startTime`, `endTime`, and `excludeTimelinesWithoutLogs` inside `filter: { ... }`. Do not pass them at the top level, because strict schema validation rejects unknown top-level keys; nest all filter parameters under `filter`.
3. **Nest overlay layers and patch directives under `annotations`**: Place `palette`, `markers`, `spans`, `rowHighlights`, `dimUnlistedRows`, `diffExcerpts`, `manifestExcerpts`, `logExcerpts`, `connectors`, `callouts`, `clearLayers`, and `removeIds` inside `annotations: { ... }`, including on `parentSceneId` refinement calls. Do not pass them at the top level, because the schema rejects top-level annotation keys; keep them inside `annotations`.
4. **Specify either `revisionIndex` or `time` per anchor**: On `manifestExcerpts` and anchors, pass `revisionIndex` when showing a revision transition, and use `time` only when intentionally querying a steady-state manifest or an external timestamp. Do not set both `revisionIndex` and `time` on the same object, because `render_timelines` rejects ambiguous dual selectors with `INVALID_ARGUMENT`.

### Limits and Defaults

| Field | Limit / Default | Notes |
| --- | --- | --- |
| `maxNodes` | Default `50`, max `150` | Set to 10–30 rows per figure for readability. |
| `annotations.palette` | Max `16` entries | Presets: `blue`, `amber`, `red`, `green`, `purple`, `teal`, `indigo`, `pink`, `brown`, `slate`, or `#RRGGBB`. |
| `annotations.markers` | Max `12` | `style`: `pin` (default; use with `logId` or `revisionIndex`) or `reference` (dash-dot full-height line without `timelineId` for external or inferred times). `label` max 120 chars. |
| `annotations.spans` | Max `6` | `pattern`: `solid` (default), `hatched` (missing-log gap), or `outline`. `labelPlacement`: `auto`, `above`, `inside`. `label` max 120 chars. |
| `annotations.rowHighlights` | No hard cap | `roleLabel` max 40 chars such as `TRIGGER · Deploy`. Set `dimUnlistedRows: true` to focus attention. |
| `annotations.connectors` | Max `8` | `style`: `curve` (default causal arrow), `step` (elbow arrow), or `caliper` (duration bar). `label` max 120 chars. |
| `annotations.callouts` | Max `8` | `placement`: `auto`, `left`, `right`, `above`, `below`. Set `dashed: true` for secondary context. `label` max 120 chars. |
| Excerpt deck total (`diffExcerpts` + `manifestExcerpts` + `logExcerpts`) | No hard cap; use 1–3 for inline legibility | `note` max 120 chars. `paths` required on diff and manifest excerpts, evaluated on `managedFields`-stripped YAML. |
| Excerpt `callouts` (`diffExcerpts[].callouts`, `manifestExcerpts[].callouts`, `logExcerpts[].callouts`) | No hard cap | Inline underline-and-annotation callouts targeting rendered excerpt lines. Specify `path`, `text`, or both; optional diff-only `side` (`added`, `deleted`, `context`); optional 1-based `occurrence` (omit to require a unique match); optional `label` max 120 chars (omit for underline-only); optional `paletteId` inherits the parent excerpt card color. On `logExcerpts`, `text`-only callouts also search `SUMMARY`, while `path` searches structured YAML only. |

## Badge Rules

- **Let KHI auto-number excerpt badges**: Leave `badge` unset on `diffExcerpts`, `manifestExcerpts`, and `logExcerpts` so KHI sorts all excerpt cards chronologically and assigns `E1`..`En` automatically. Do not supply manual `E<n>` badges on excerpts when multiple cards are present, because out-of-order manual badges trigger `Error: INVALID_ARGUMENT`; rely on automatic chronological numbering.
- **Let co-anchored markers inherit excerpt badges**: Leave `badge` unset on markers sharing the exact same anchor (`timelineId + revisionIndex` or `logId`) as an excerpt card so KHI gives the top marker pin the matching `E<n>` badge and numbers remaining markers `1`..`N` from left to right.
- Set an explicit custom `badge` such as `"ALERT"` or `"T0"` on standalone reference markers using `style: "reference"`.
- Read the exact assigned badges from `## Resolved evidence` and verify them on the PNG before writing your figure timeline table and Layer 2 table.

## Minimal Annotated Example

### Initial Scene

```json
{
  "inspectionId": "inspection-1",
  "filter": {
    "startTime": "2026-01-15T10:10:00Z",
    "endTime": "2026-01-15T10:20:00Z"
  },
  "timelineIds": ["42", "57", "61"],
  "maxNodes": 25,
  "annotations": {
    "palette": [
      { "id": "trigger", "color": "amber" },
      { "id": "impact", "color": "red" }
    ],
    "rowHighlights": [
      { "timelineIds": ["42"], "roleLabel": "TRIGGER · Deploy", "paletteId": "trigger" },
      { "timelineIds": ["57"], "roleLabel": "VICTIM · Pod", "paletteId": "impact" }
    ],
    "dimUnlistedRows": true,
    "markers": [
      {
        "anchor": { "timelineId": "42", "revisionIndex": 3 },
        "label": "Rollout updates image tag"
      },
      {
        "anchor": { "timelineId": "61", "logId": "1089" },
        "label": "Container OOMKilled (exit 137)"
      }
    ],
    "spans": [
      {
        "start": { "timelineId": "42", "revisionIndex": 3 },
        "end": { "timelineId": "61", "logId": "1089" },
        "label": "Degraded window",
        "timelineIds": ["57"],
        "paletteId": "impact"
      }
    ],
    "connectors": [
      {
        "from": { "timelineId": "42", "revisionIndex": 3 },
        "to": { "timelineId": "61", "logId": "1089" },
        "style": "curve",
        "label": "Triggers OOM"
      }
    ],
    "diffExcerpts": [
      {
        "revision": { "timelineId": "42", "revisionIndex": 3 },
        "paths": ["$.spec.template.spec.containers[0].image"],
        "note": "Deployment rolled out new image before OOMs began"
      }
    ],
    "logExcerpts": [
      {
        "logId": "1089",
        "timelineId": "61",
        "windows": [
          { "query": "OOMKilled", "beforeLines": 1, "afterLines": 2 }
        ],
        "note": "Kernel terminated container at 512Mi limit"
      }
    ]
  }
}
```

### Refining a Scene (`parentSceneId`)

Use `parentSceneId` when a rendered PNG shows overlap, clipping, or missing context, keeping `clearLayers`, `removeIds`, and layer patches nested under `annotations`:

```json
{
  "parentSceneId": "scn_abc123",
  "filter": {
    "startTime": "2026-01-15T10:11:30Z",
    "endTime": "2026-01-15T10:16:00Z"
  },
  "annotations": {
    "clearLayers": ["spans"],
    "removeIds": ["E2"]
  }
}
```

## Embedding Figures and Citing Badges

Embed the static `imageUrl` inline with Markdown image syntax (`![...](...)`), lead with a 1–2 sentence **What to read** takeaway right below the `###` figure heading, and follow the image with the `interactiveUrl` and a compact badge-keyed timeline table using short role names:

```markdown
### Figure 1: Rollout at 10:12Z triggered container OOM kills

**What to read:** Compare the highlighted API pod against its deployment revision—90 seconds after the image rollout at [E1], the container hits its 512Mi limit and terminates with `OOMKilled` at [E2].

![Figure 1: Deployment image update followed by pod OOMKilled termination](http://127.0.0.1:8080/api/v1/mcp-assets/...)

[Open interactive scene in KHI](http://127.0.0.1:8080/render/mcp-timeline?sceneId=...)

| Badge | Time (UTC) | Component | Event |
| --- | --- | --- | --- |
| [E1] | 10:12:04Z | API Deployment | Rollout updated the container image (revision 3). |
| [E2] | 10:13:34Z | API pod | Container exceeded 512Mi memory limit and exited with `OOMKilled`. |
```

## Troubleshooting `render_timelines` Errors

- `Error: NO_TIMELINES_MATCHED`: The filter and `timelineIds` matched 0 timelines. Confirm valid IDs and time range with `search_timelines`, adjust the window or selection, and retry.
- `Error: INVALID_ANCHOR`: An anchor is missing `logId`/`revisionIndex`/`time`, omits `timelineId` with `revisionIndex`, has reversed span bounds, or pairs a `logId` with a `timelineId` that is not linked to that log. When `logId` and `timelineId` do not match, pick one of the linked `timelineId` values listed in the error message, omit `timelineId` to auto-select the most specific linked row, or pin the log on a linked row and use `connectors` to point to another row.
- `Error: ANCHOR_FILTERED_OUT`: A log explicitly referenced by `logId` (on `markers`, `spans`, `connectors`, `callouts`, or `logExcerpts`) does not match `filter.logQuery` and would not appear on the timeline. Relax or remove `filter.logQuery` so anchored logs stay visible, and narrow rows with `filter.timelineQuery`, `filter.timelineExclusionQuery`, or `timelineIds` instead.
- `Error: ANCHOR_OUT_OF_VIEWPORT`: An annotation anchor falls outside `[filter.startTime, filter.endTime]`. Expand the window to cover the anchor or move that anchor to a separate phase figure.
- `Error: SLICE_QUERY_NOT_FOUND`: A JSONPath `paths` entry on a diff or manifest excerpt, or `windows[].query` / `windows[].path` on a log excerpt, matched 0 lines in the target revision or log. Verify exact YAML paths or text via `get_resource_diff`, `get_resource_manifest`, or `get_log` first.
- `Error: EXCERPT_CALLOUT_NOT_FOUND`: An excerpt `callouts[]` entry matched 0 spans inside the rendered excerpt lines (targets outside `paths`/`windows` are not eligible, and `path` does not search log `SUMMARY`), or requested an `occurrence` exceeding the total match count. Widen `paths`/`windows`, use a `text`-only callout for log `SUMMARY`, or pick a valid 1-based `occurrence`.
- `Error: AMBIGUOUS_EXCERPT_CALLOUT`: An excerpt `callouts[]` entry without `occurrence` matched more than 1 span (for example, a diff `path` matching both `-` and `+` lines). Narrow it with `path`, diff-only `side` (`added`/`deleted`/`context`), longer `text`, or a 1-based `occurrence`.
- `Error: UNKNOWN_PALETTE_ID`: A `paletteId` was not declared in `annotations.palette`. Declare `{ "id": "...", "color": "..." }` in `annotations.palette` or omit `paletteId` to inherit automatically.
- `Error: INVALID_ARGUMENT`: Pass all `timelineId` and `logId` values as positive integer strings, leave `badge` unset on excerpts so KHI auto-numbers `E1`..`En`, and pass only one of `revisionIndex` or `time` on `manifestExcerpts`.
- `Error: SCENE_EXPIRED` / `Error: SCENE_NOT_FOUND`: The `parentSceneId` expired or is invalid; re-create the scene from `inspectionId`.

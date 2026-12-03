# Rendering Annotated Timeline Figures (`render_timelines`)

Use `render_timelines` to turn verified KHI timelines, resource diffs/manifests, and logs into focused, self-explanatory visual evidence for your report.

## Visual Storytelling Checklist

1. **Default to 2–3 focused figures (max 4 for multi-phase/multi-wave incidents)**:
   - Split distinct causal phases (e.g., trigger/change, failure cascade, recovery), separate failure waves, or affected-vs-control comparisons into separate tightly framed figures.
   - Aim for **2–3 excerpt cards per figure** (up to 4 max) and **3–6 markers** so the bottom evidence deck stays legible even when embedded in wide document viewers (4+ side-by-side cards shrink card font size noticeably).
2. **Frame each figure tightly**:
   - Always set `filter.startTime` and `filter.endTime` (UTC RFC3339) closely around the target phase with only a brief pre/post buffer so state transitions, markers, and X-axis time ticks stay cleanly separated horizontally (avoid spanning multi-week mostly-empty gaps in one chart; summarize multi-week gaps in the macro Timeline Overview table instead).
   - Pass explicit `timelineIds` (and/or `filter.timelineExclusionQuery`) with `maxNodes` around 10–30 to show only causal resources and immediate context rows.
   - `rowHighlights` with `includeSubtree: true` (default) highlights already-rendered descendants without pulling excluded or unrequested sub-rows back into the scene.
3. **Annotate for instant visual reading**:
   - Define 2–4 semantic roles in `annotations.palette` (e.g., `trigger`, `impact`, `victim`, `recovery`, `control`) and apply them via `rowHighlights` (with `dimUnlistedRows: true`). Co-anchored markers, callouts, spans, connectors, and excerpt cards inherit colors automatically when `paletteId` is omitted.
   - Anchor markers, connectors, callouts, and spans with `timelineId + logId` or `timelineId + revisionIndex` whenever possible — avoid bare `time` fallback anchors.
   - Add 1–4 bottom-deck evidence cards (`diffExcerpts`, `manifestExcerpts`, `logExcerpts`) proving the smoking-gun diff, manifest field, or error log directly beneath the timeline.
4. **Inspect the PNG and refine only when needed**:
   - Visually inspect every returned PNG before embedding it.
   - Call `render_timelines` with `parentSceneId` **only** when the PNG has actual label overlap, clipping, overly wide zoom, or missing causal context — skip refinement for minor cosmetic tweaks.
5. **Copy traceability straight from `## Resolved evidence`**:
   - Every annotated `render_timelines` response includes a deduplicated `## Resolved evidence` Markdown table echoing the exact resolved `Badge`, `Kind`, `UTC Time`, `Resource`, `KHI Pointer (timelineId / logId / revisionIndex)`, `Cloud Logging insertId`, and `Label` for every marker and excerpt card (merging co-anchored marker+excerpt pairs sharing the same badge into one row and resolving backing audit log `logId` + `insertId` for revision anchors).
   - Copy exact `Badge`, `UTC Time`, `KHI Pointer`, and `Cloud Logging insertId` values straight from that table into your Layer 2 evidence table — do **not** call `get_log` solely to fetch `insertId`s, and never OCR UUIDs from PNG screenshots.

## Schema & Type Cheat Sheet

Avoid the most common parameter mistakes:

1. **All IDs are strings everywhere**: Pass `timelineIds`, `timelineId`, and `logId` as **strings** (e.g., `"42"`, `"1089"`, `["42", "57"]`) at both the top level and inside `annotations` (`anchor`, `revision`, `manifestExcerpts`, `logExcerpts`, `spans`, `rowHighlights`).
2. **Nest filter fields under `filter`**: Pass `timelineQuery`, `timelineExclusionQuery`, `logQuery`, `startTime`, `endTime`, and `excludeTimelinesWithoutLogs` inside `filter: { ... }`, never at the top level.
3. **Nest overlay layers and patch directives under `annotations`**: Always place `palette`, `markers`, `spans`, `rowHighlights`, `dimUnlistedRows`, `diffExcerpts`, `manifestExcerpts`, `logExcerpts`, `connectors`, `callouts`, `clearLayers`, and `removeIds` inside `annotations: { ... }`, never at the top level (especially when calling with `parentSceneId`).
4. **Never pass both `revisionIndex` and `time` together**: On `manifestExcerpts` and anchors, specify either `revisionIndex` (preferred) or `time`, never both.

### Limits and Defaults

| Field | Limit / Default | Notes |
| --- | --- | --- |
| `maxNodes` | Default `50`, max `150` | Keep compact (~10–30 rows) per figure for readability. |
| `annotations.palette` | Max `16` entries | Presets: `blue`, `amber`, `red`, `green`, `purple`, `teal`, `indigo`, `pink`, `brown`, `slate`, or `#RRGGBB`. |
| `annotations.markers` | Max `12` | `style`: `pin` (default) or `reference` (dash-dot full-height line). `label` max 120 chars. |
| `annotations.spans` | Max `6` | `pattern`: `solid` (default), `hatched` (missing-log gap), or `outline`. `labelPlacement`: `auto`, `above`, `inside`. `label` max 120 chars. |
| `annotations.rowHighlights` | No hard cap | `roleLabel` max 40 chars (e.g., `TRIGGER · Deploy`). Set `dimUnlistedRows: true` to focus attention. |
| `annotations.connectors` | Max `8` | `style`: `curve` (default causal arrow), `step` (elbow arrow), or `caliper` (duration bar). `label` max 120 chars. |
| `annotations.callouts` | Max `8` | `placement`: `auto`, `left`, `right`, `above`, `below`. `dashed: true` for secondary context. `label` max 120 chars. |
| Excerpt deck total (`diffExcerpts` + `manifestExcerpts` + `logExcerpts`) | Max `6` total (aim for 2–3) | `note` max 120 chars. `paths` required on diff/manifest excerpts (evaluated on `managedFields`-stripped YAML). |

## Badge Rules (Avoid Out-of-Order Errors)

- **Always omit `badge` on `diffExcerpts`, `manifestExcerpts`, and `logExcerpts`**: KHI sorts all excerpt cards chronologically and automatically assigns `E1`..`En`. Supplying manual `E<n>` badges out of chronological order triggers `Error: INVALID_ARGUMENT`.
- **Omit `badge` on co-anchored `markers` too**: When a marker shares the exact same anchor (`timelineId + revisionIndex` or `logId`) as an excerpt card and omits `badge`, KHI automatically gives the top marker pin the same `E<n>` badge as the bottom card, linking them visually 1:1. Remaining markers without excerpts are automatically numbered `1`..`N` from left to right.
- Only set an explicit custom `badge` (such as `"ALERT"` or `"T0"`) on standalone non-excerpt markers (e.g., `style: "reference"`).
- Read the exact assigned badges from the `## Resolved evidence` table (and verify them on the PNG) before writing your walkthrough bullets and Layer 2 table.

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

Use `parentSceneId` only when the rendered PNG shows overlap, clipping, or missing context; always keep `clearLayers`, `removeIds`, and layer patches nested under `annotations`:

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

Always embed the static `imageUrl` inline with Markdown image syntax (`![...](...)`), lead with a 1–2 sentence **What to read** takeaway right below the `###` figure heading, and follow the image with the `interactiveUrl` and a compact badge-keyed timeline table using short role names:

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

- `Error: NO_TIMELINES_MATCHED`: The filter and `timelineIds` matched 0 timelines. Confirm valid IDs and time range with `search_timelines` before retrying.
- `Error: ANCHOR_OUT_OF_VIEWPORT`: An annotation anchor falls outside `[filter.startTime, filter.endTime]`. Expand the window to cover the anchor or move that anchor to a separate phase figure.
- `Error: SLICE_QUERY_NOT_FOUND`: A JSONPath `paths` entry (diff/manifest excerpt) or `windows[].query` / `windows[].path` (log excerpt) did not match the target revision or log. Verify exact YAML paths/text via `get_resource_diff`, `get_resource_manifest`, or `get_log` first.
- `Error: UNKNOWN_PALETTE_ID`: A `paletteId` was not declared in `annotations.palette`. Declare `{ "id": "...", "color": "..." }` in `annotations.palette` or omit `paletteId` to inherit automatically.
- `Error: INVALID_ARGUMENT` (ID format / badge ordering / dual selector): Pass all `timelineId`/`logId` values as positive integer strings, omit manual `badge` on excerpts so KHI auto-numbers `E1`..`En`, and pass only one of `revisionIndex` or `time` on `manifestExcerpts`.
- `Error: SCENE_EXPIRED` / `Error: SCENE_NOT_FOUND`: The `parentSceneId` expired or is invalid; re-create the scene from `inspectionId`.

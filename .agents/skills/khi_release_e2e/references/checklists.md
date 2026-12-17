# Lane Verification Checklists

Run each required lane against the single user-specified `{target}`. Save screenshots under `{evidence_dir}/screenshots/` using the filenames below (insert `-fail` before `.png` for failure captures). On failure, save evidence and continue with remaining independent checks.

For container targets, use `docker` by default and substitute `podman` only when `docker` is unavailable.

## Preflight: Target Version (Coordinator)

Before starting any lane, verify and record the version reported by the target artifact:

```bash
# Container target (add --pull=always for mutable tags like beta or latest; omit for local-only images)
docker run --rm {target} --version

# Binary target
{target} --version
```

Expected: Exit code `0` with `Kubernetes History Inspector (version: {expected_version})` matching the target release tag or commit.

---

## Lane 1: Cloud Shell Startup and Core GKE Web UI (Coordinator)

Verify the steps documented in `README.md`, `docs/en/guide/02-inspection.md`, and `docs/en/guide/user-guide.md`.

### 1A. Startup and Initial Access

- **Container target (Cloud Shell)**:
  1. Open `<https://shell.cloud.google.com>` with the available browser automation tool. If Google login or Cloud Shell authorization is required, pause and ask the user to complete it without entering credentials yourself.
  2. If a leftover KHI container occupies port `8080` in Cloud Shell, stop it only if it is clearly from an earlier E2E run (otherwise ask).
  3. Run the exact command from `README.md`, replacing only the image tag with `{target}` (add `--pull=always` for mutable registry tags such as `beta` or `latest`):

     ```bash
     docker run --rm -p 127.0.0.1:8080:8080 {target}
     ```

  4. Wait for the startup banner containing `http://localhost:8080` and save `01-cloudshell-startup.png`.
  5. Click the `http://localhost:8080` link in Cloud Shell (if not clickable, open Web Preview on port `8080` and note the difference).
  6. Confirm the KHI welcome screen opens without `403` (`Forbidden: host not allowed` / `Forbidden: cross-origin request rejected`) or redirect loops, and save `02-ui-welcome.png`.
- **Binary target**:
  - Mark Cloud Shell `docker run` as `N/A` (a local binary cannot be run via `docker run`).
  - Open the locally started binary's URL (`<http://localhost:8080>` or the chosen port) and confirm the welcome screen renders, saving `02-ui-welcome.png`.

### 1B. New Inspection Wizard (Real GKE Data)

1. Click **New Inspection**.
2. On **Select the inspection target**, select **Google Kubernetes Engine**.
3. On **Select what you want to query**, keep the defaults (unless the user's scenario specifies otherwise), save `03-ui-wizard-features.png`, and click **Next**.
4. On **Input parameters**, enter `{project_id}`, `{cluster_name}`, `{cluster_location}` (if required), `{end_time}`, `{duration}`, and any extra user-specified parameters.
   - Confirm autocomplete suggestions appear (verifies Cloud Monitoring / discovery integration; if missing due to IAM permissions, record as a permission issue rather than an app bug).
   - Confirm the **Query** card in the right pane previews Cloud Logging filters and estimated log counts in real time without validation errors.
   - Copy the generated CLI command from the **Run as job command** card in the right pane (below **Query** and above **Task graph**) so `job-mode` (Lane 4) can reuse exact parameter keys.
   - Save `04-ui-wizard-params.png`.
5. Click **Run** and confirm progress updates stream on the start screen without UI freezes or unhandled errors. After completion, save `05-ui-inspection-done.png`.

### 1C. Core Views and Filtering

1. Click **Open** on the completed inspection, confirm the URL updates to `/session/{id}?inspectionId=...` (typically `/session/0?inspectionId=...`), and confirm real resource timelines render (WebGL/Canvas is not blank). Save `06-ui-timeline.png`.
2. **Timeline interaction**: Verify zoom in/out (`Shift` + scroll — confirm via canvas/DOM change or before/after screenshot comparison), hover tooltips on revisions/events, and clicking a resource row to select it.
3. **Filtering**: Use **Add filter** (and **Search in log body...** or **Min Severity**) to narrow timelines and logs, confirming displayed counts and rows update. Save `07-ui-filtered.png`.
4. **Logs / History panes**: Confirm the **Logs** and **History** panes on the right show logs and revision history for the selected resource (clear filters first if needed). Save `08-ui-log-history.png`.
5. **Diff view**: On a resource with at least two revisions, open `/session/{id}/diff` from the History diff toolbar and confirm the manifest diff renders properly (not empty `+++ 0 --- 0` and with controls unclipped). Save `09-ui-diff.png`.
6. **Graph view**: Open **View** -> **Open graph view** (or `/session/{id}/graph`). Note that the Graph pane stays on `Rendering...` until a revision/timestamp is selected, and you may need to click **Fit to view** to bring the diagram into frame. Confirm it renders without crashing and save `10-ui-topology.png`.
7. Inspect browser console logs and failed network requests across 1A–1C and confirm zero unexpected `console.error` entries, uncaught exceptions, or `5xx` responses (distinguish optional-permission `403` errors such as Cloud Asset Inventory).

### 1D. Same-Release `.khi` Export and Re-Import

1. Return to the start screen (**File** -> **Open inspection dialog**) and click **Download** on the completed GKE inspection; confirm a non-empty `.khi` file downloads.
2. Optionally rename the inspection title inline once and confirm the change persists.
3. Click **Open from local file**, upload the `.khi` file downloaded in step 1 (**same release only**; do not use archives from older versions), and wait for import/indexing to finish.
4. Click **Open** on the imported inspection and confirm the timeline renders the same dataset. Save `11-ui-khi-reimport.png`.

### 1E. Browser Handoffs from Lanes 2–4

Verify on the local KHI instance (or active Cloud Shell session):

- **MCP `interactiveUrl` (from Lane 2, renderer enabled)**: Open the returned `/render/mcp-timeline` URL in a browser, confirm timelines and annotations render cleanly, and save `14-mcp-interactive.png`.
- **Job Mode `.khi` re-import (from Lane 4)**: Open the `.khi` exported by `job-mode` via **Open from local file**, confirm timelines load, and save `16-jobmode-reimport.png`.
- **OSS log upload (from Lane 3, only if `oss-logs` lacked a CLI browser)**: Upload `{oss_log_path}` via **New Inspection** -> **OSS Kubernetes Log Files** (or open the inspection created via MCP `request_file_upload`), confirm rendering, and save `15-oss-upload-timeline.png`.

---

## Lane 2: MCP End-to-End (Coordinator, Built-in MCP Tools Only)

Run against the exact `{target}` on local `127.0.0.1:8080` using **only the agent's built-in MCP tools** (never send raw JSON-RPC to `/mcp` with `curl` or Python). Follow `plugins/khi/skills/khi-investigation/SKILL.md` for CEL syntax, string ID conventions, and `render_timelines` annotations.

1. **Resources**:
   - Read `khi://inspection-types`, confirm expected OSS inspection types (such as GKE and OSS Kubernetes Log Files) are present, and record the GKE `inspectionTypeId`.
   - Read `khi://inspections` and confirm it succeeds.
   - Read `khi://remote-storage` and confirm it succeeds (on a default OSS build with no provider configured, `- Status: DISABLED` is expected; mark remote transfer tools `N/A`).
2. **Inspection lifecycle (real GKE data)**:
   - Call `create_inspection` with the GKE `inspectionTypeId`.
   - Call `update_inspection_features` with the full list of `enabledFeatureIds`.
   - Repeat `dry_run_inspection` with `{project_id}`, `{cluster_name}`, `{cluster_location}`, `{end_time}`, `{duration}`, and required fields until `Errors: 0`. Confirm the planned Cloud Logging queries look valid.
   - Call `run_inspection` with the validated parameters, then poll `wait_inspection` until status is no longer `RUNNING` (the 45-second timeout is normal; keep calling until `DONE` or error).
   - Read `khi://inspections/{id}` and confirm `Status: DONE`, log counts (non-zero when logs exist in the window), and populated `Filter vocabulary`.
   - Start one short throwaway inspection and call `cancel_inspection` while it is running to confirm cancellation works (if it finishes before cancellation lands, note that).
3. **Workbench and search tools**:
   - Call `search_timelines` with a `Filter vocabulary` path/kind/namespace filter and record one `timelineId` **as a string**.
   - Call `search_logs` with a real log filter or severity threshold and confirm severity counts and sample logs return.
   - Call `get_timeline_logs` for that `timelineId` with a bounded `filter` (`startTime`, `endTime`, optional `logQuery`) and a small `pageSize`, and record one `logId` **as a string**. If `pageToken` is returned, fetch one next page to confirm pagination.
   - Call `get_log` for that `logId` and confirm metadata and YAML body return.
   - Call `get_resource_revisions` for that `timelineId`, then `get_resource_manifest` (for a valid `revisionIndex`) and `get_resource_diff` (for a revision that has a predecessor).
   - If `Error: WORKBENCH_LOADING` is returned, wait the reported duration and retry.
4. **Timeline rendering (`render_timelines`)**:
   - **Renderer enabled (default container or binary with Chrome)**:
     - Call `render_timelines` using real data from step 3 with at least one `timelineId`, one annotation (such as a marker or span), and one excerpt card.
     - Confirm the response includes `sceneId`, `imageUrl`, `interactiveUrl`, and a `## Resolved evidence` table.
     - Download `imageUrl` via plain HTTP `GET` to `{evidence_dir}/screenshots/12-mcp-render.png` and visually inspect it for legibility, pin/badge placement, overlap, and blank areas.
     - Call `render_timelines` again with `parentSceneId` to verify incremental refinement, saving and inspecting `{evidence_dir}/screenshots/13-mcp-render-refined.png`.
     - Pass `interactiveUrl` to step 1E (`14-mcp-interactive.png`).
   - **Renderer disabled (`-slim` image or `--mcp-disable-renderer`)**:
     - Confirm `render_timelines` is **omitted** from the exposed MCP tool list and that the server started cleanly without Chromium. Mark `render_timelines` rendering and `14-mcp-interactive.png` as `N/A`, and the tool-omission check itself as `PASS`.
5. **Report validation (`request_report_upload` / `validate_report`)**:
   - Write a short 3–5 line Markdown draft to `{evidence_dir}/mcp-validation-draft.md` containing 2–3 verbatim backticked tokens copied directly from tool text output in steps 3–4 (such as resource names or Cloud Logging `insertId` values; do not transcribe from PNGs).
   - Call `request_report_upload` (when exposed), upload the draft via HTTP `PUT` to the returned one-time URL, and call `validate_report` with `reportUploadId` and `inspectionIds: ["{id}"]`. Confirm 0 findings.
   - Also call `validate_report` with an inline `report` containing an obviously nonexistent backticked token (for example, `` `nonexistent-release-e2e-token-99999` ``) and confirm it reports a finding.
6. **Export (`export_inspection`)**:
   - Call `export_inspection` for `{id}` and download the returned URL via HTTP `GET` to `{evidence_dir}/mcp-export.khi` (or a temp path). Confirm HTTP `200` and non-zero size; remove the archive afterwards if it is large and not needed for debugging.

---

## Lane 3: OSS Kubernetes Log Upload (`oss-logs` worker + Coordinator handoff)

Verify file-upload ingestion of JSON Lines `kube-apiserver` audit logs (`docs/en/setup-guide/oss-kubernetes-clusters.md`).

1. **Prepare input**:
   - Confirm `{oss_log_path}` is readable, non-empty JSON Lines (one `audit.k8s.io/v1` `Event` JSON object per line).
   - Prefer an input with at least two distinct timestamps, since a 1-line (0-second-span) input can produce a blank timeline canvas unless you are explicitly testing that edge case.
   - If not provided, check for existing JSONL samples and ask the user via the Coordinator before generating a minimal JSONL file (note that `test/logs/oss/test-log.yaml` is YAML, not JSONL).
2. **Upload and run inspection**:
   - **With a CLI browser**: Either reuse the Coordinator's already-running local KHI instance in a separate browser session, or start an auxiliary local KHI on an unused port `{aux_port}` (for containers, match both `-e PORT={aux_port}` and `-p 127.0.0.1:{aux_port}:{aux_port}` so generated URLs stay reachable; for binaries, pass pre-created `--data-destination-folder` and `--temporary-folder` under `{evidence_dir}`). Navigate **New Inspection** -> **OSS Kubernetes Log Files** -> **Next** -> upload `{oss_log_path}` under **Audit Log Files** -> **Run** -> **Open**. Confirm timelines render without console errors, save `{evidence_dir}/screenshots/15-oss-upload-timeline.png`, and stop any auxiliary server afterward.
   - **Without a CLI browser**: Report the validated `{oss_log_path}` and line count to `@coordinator`. The Coordinator ingests it via built-in MCP (`create_inspection` with `oss-kubernetes-from-files` -> `request_file_upload` -> HTTP `PUT` -> `dry_run_inspection` showing `Upload: COMPLETED` -> `run_inspection` -> `wait_inspection` -> `search_timelines`) and/or Web UI, and captures `15-oss-upload-timeline.png`.

---

## Lane 4: Job Mode (`job-mode` worker + Coordinator re-import)

Verify non-interactive `.khi` generation (`docs/en/setup-guide/job-mode.md`, `pkg/parameters/job.go`).

1. Receive the exact `inspectionTypeId`, feature IDs, and JSON parameter keys (or the generated Web UI command) from the Coordinator's Lane 1 form or `khi://inspection-types`. If `docs/en/setup-guide/job-mode.md` differs, report the discrepancy for Lane 5.
2. Create dedicated directories `{job_out_dir}` (for example, `{evidence_dir}/job-mode`), and for binary targets also create `{job_out_dir}/data` and `{job_out_dir}/tmp` beforehand—kept separate from `{evidence_dir}/data` and `{evidence_dir}/tmp` so Job Mode does not collide with `inspection-1.khi` written by the concurrently running local KHI server (the native binary does not auto-create `--data-destination-folder` or the export parent directory, and leaving `--data-destination-folder` unset defaults to `./data` in the current working directory). Run Job Mode:

   ```bash
   # Container target (also verifies local ADC mounting)
   docker run --rm \
     -v "${HOME}/.config/gcloud/application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro" \
     -v "{job_out_dir}:/output" \
     {target} \
     --job-mode \
     --job-inspection-type="{inspection_type_id}" \
     --job-inspection-features="{feature_ids_or_ALL}" \
     --job-inspection-values='{validated_json_values}' \
     --job-export-destination="/output/result.khi"

   # Binary target
   {target} \
     --job-mode \
     --job-inspection-type="{inspection_type_id}" \
     --job-inspection-features="{feature_ids_or_ALL}" \
     --job-inspection-values='{validated_json_values}' \
     --job-export-destination="{job_out_dir}/result.khi" \
     --temporary-folder="{job_out_dir}/tmp" \
     --data-destination-folder="{job_out_dir}/data"
   ```

   Add `--quota-project-id="{quota_project_id}"` if specified by the user.
3. Confirm exit code `0`, no panic or fatal errors in stdout/stderr, and a non-empty `{job_out_dir}/result.khi`. Record file size, elapsed time, and the exact command (also note any leftover staging files such as `inspection-1.khi` inside `--data-destination-folder`).
4. Report `{job_out_dir}/result.khi` to `@coordinator` for Web UI re-import in step 1E (`16-jobmode-reimport.png`).

---

## Lane 5: Documentation Drift Audit (`docs-drift` worker)

Compare user-facing documentation and the bundled MCP skill against `{target} --help`, `--version`, `pkg/parameters/*.go`, `web/src/app/app.route.ts`, and observed behavior from Lanes 1–4. **Do not edit any files.**

Run `{target} --help` directly (or read stdout redirected verbatim to `{evidence_dir}`) rather than relying on manually transcribed output.

Check at minimum:

- `README.md` (and `README.ja.md` for command/tag/feature parity)
- `docs/en/tutorial/getting-started.md`
- `docs/en/setup-guide/google-cloud-permissions.md`
- `docs/en/setup-guide/job-mode.md` (flags, example `--job-inspection-type` such as `gcp-gke` / `oss-kubernetes-from-files`, `--job-inspection-values` keys)
- `docs/en/setup-guide/oss-kubernetes-clusters.md` (inspection type display name, upload steps, startup banner)
- `docs/en/guide/02-inspection.md` and `docs/en/guide/user-guide.md` (button labels, 3-step wizard wording, documented views)
- Matching files under `docs/ja/` where present (for major parity gaps)
- `plugins/khi/skills/khi-investigation/SKILL.md` (MCP tool names, resource URIs, error codes)

Classify each finding as:

- `Broken command / wrong ID`: Commands or IDs that fail when copied directly.
- `Stale UI label / copy`: Wording or labels that do not block execution but differ from the live UI or code.
- `Missing doc`: Release-relevant behavior or flags missing from the docs (for example, `render_timelines`, `request_report_upload`, `--allowed-hosts`, or `--google-drive-*`).

---

## Optional: Extra Cluster Types

Run for Managed Airflow (Cloud Composer), GKE on AWS, GKE on Azure, GDCV for Baremetal, or GDCV for VMware **only when the user explicitly provides inputs**.

1. Read the exact `inspectionTypeId` from `khi://inspection-types`.
2. Run one inspection for the user-supplied project, cluster, and time range via the Web UI wizard or the Coordinator's built-in MCP tools (noting any extra IAM permissions such as `container.clusters.list` for Managed Airflow).
3. Open the result in the Web UI (and call `search_timelines` if run via MCP), confirming timelines render without unexpected console errors.
4. Save `{evidence_dir}/screenshots/17-extra-{cluster_type}.png`.

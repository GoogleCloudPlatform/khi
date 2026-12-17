# MCP and Swarm Coordination

## Local Target Startup and MCP Self-Recovery

Start `{target}` locally on `127.0.0.1:8080` so the Coordinator's built-in MCP client can connect to the default URL in `plugins/khi/.mcp.json` (`http://127.0.0.1:8080/mcp`, or `KHI_MCP_URL` when configured).

### 1. Check Port `8080` Before Starting

Inspect whether a process or container is already listening on `127.0.0.1:8080`:

```bash
curl -sI http://127.0.0.1:8080/
docker ps --format "table {{.ID}}\t{{.Image}}\t{{.Names}}\t{{.Ports}}"
```

- If nothing is listening, start `{target}` directly.
- If `khi-release-e2e` (or a container clearly launched by this workflow) is running an older or different image, stop and remove it before starting `{target}`.
- If an **unrelated or unknown** process or container holds port `8080`, ask the user before stopping it (or whether to point `KHI_MCP_URL` to another port). If the user asks to keep it running and the built-in MCP client cannot be repointed, run `{target}` on an unused port `{port}` for non-MCP lanes and mark Lane 2 `BLOCKED`.

### 2. Start `{target}` Locally

For container targets, first confirm `${HOME}/.config/gcloud/application_default_credentials.json` exists (if missing or expired, ask the user to run `gcloud auth application-default login`). Add `--pull=always` for mutable registry tags such as `beta` or `latest` (omit for local-only images):

```bash
docker run -d --rm --name khi-release-e2e \
  -p 127.0.0.1:8080:8080 \
  -v "${HOME}/.config/gcloud/application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro" \
  {target}
```

For binary targets, create `{evidence_dir}/data` and `{evidence_dir}/tmp` first, then start in the background with explicit directories so KHI neither writes `./data` into the current working directory nor exits if `./data` is missing (redirect logs to `{evidence_dir}/local-khi.log`):

```bash
mkdir -p "{evidence_dir}/data" "{evidence_dir}/tmp"
{target} \
  --host=127.0.0.1 \
  --port=8080 \
  --data-destination-folder="{evidence_dir}/data" \
  --temporary-folder="{evidence_dir}/tmp" \
  > "{evidence_dir}/local-khi.log" 2>&1
```

Add `--quota-project-id={quota_project_id}` when specified by the user.

Wait until `http://127.0.0.1:8080/` returns `302` or `200` (if it does not come up within 30 seconds, inspect `docker logs khi-release-e2e` or `{evidence_dir}/local-khi.log`). Unless `--mcp-disable-renderer` or `KHI_MCP_DISABLE_RENDERER=true` is set, startup launches headless Chromium and can take a few seconds.

> **Auxiliary container port-matching rule**: When a worker starts an extra container on a non-default port `{aux_port}`, set **both** `-e PORT={aux_port}` and `-p 127.0.0.1:{aux_port}:{aux_port}` to the same number (do not use `-p 127.0.0.1:{aux_port}:8080`). KHI constructs `imageUrl`, `interactiveUrl`, upload URLs, and export URLs from its own `PORT` setting (`pkg/core/init/default/mcp.go`), so mismatched ports break generated URLs. Alternatively, workers running UI checks (such as `oss-logs`) can share the Coordinator's already-running local KHI instance using a separate browser session.

### 3. Connect Built-in MCP Tools (No Raw JSON-RPC Scripts)

Always invoke KHI MCP through the Coordinator's **built-in agent MCP tools**. Do not write Python scripts or `curl` commands that post raw JSON-RPC directly to `/mcp` or `/mcp/sse`, as that bypasses real-client schema negotiation, session handling, and tool rendering.

(Using plain HTTP `curl` for one-time URLs **returned by** MCP tools—such as `request_file_upload`, `request_report_upload`, `export_inspection`, and `render_timelines`'s `imageUrl`—is fine.)

If built-in KHI MCP tools are missing or fail to connect:

1. Confirm `http://127.0.0.1:8080/` responds and is actually `{target}`.
2. Confirm `plugins/khi/.mcp.json` (`type: "http"`, `url: "${KHI_MCP_URL:-http://127.0.0.1:8080/mcp}"`) or `plugins/khi/gemini-extension.json` is registered in the harness.
3. Check logs for startup failures (Chromium launch failure in the default image, insufficient `/dev/shm`, or port bind error).
4. If the server just started and the harness requires a reload, reconnect, or plugin enablement, fix what is permitted and pause to ask the user only when human action is required. Mark Lane 2 `BLOCKED` only if the user declines or the environment cannot connect.

---

## OSS KHI MCP Reference

Endpoints mounted in non-job mode (`pkg/core/init/default/mcp.go`):

- Streamable HTTP: `/mcp`
- SSE: `/mcp/sse`
- Generated assets: `/api/v1/mcp-assets/{fileName}`
- Scene documents: `/api/v1/mcp-scenes/{sceneId}`
- Report uploads: `/api/v1/mcp-report-uploads/{uploadToken}`

Resources:

- `khi://inspection-types` — Available inspection types and IDs.
- `khi://inspections` — Existing inspections and statuses.
- `khi://inspections/{id}` — Summary, executed queries, log counts, task reports, insights, and `Filter vocabulary`.
- `khi://remote-storage` — Remote storage capability status (default OSS builds with no provider configured return `- Status: DISABLED`; when disabled, mark `list_remote_files`, `import_remote_inspection`, `save_inspection_to_remote`, `wait_remote_transfer`, and `cancel_remote_transfer` as `N/A`).

Core tools:

- **Inspection lifecycle**: `create_inspection`, `update_inspection_features`, `dry_run_inspection`, `request_file_upload`, `run_inspection`, `wait_inspection`, `cancel_inspection`, `export_inspection`
- **Workbench & search**: `search_timelines`, `search_logs`, `get_timeline_logs`, `get_log`, `get_resource_revisions`, `get_resource_manifest`, `get_resource_diff`
- **Rendering & validation**: `render_timelines` (exposed only when the headless Chrome renderer is enabled; omitted on `-slim` or with `--mcp-disable-renderer` / `KHI_MCP_DISABLE_RENDERER=true`), `request_report_upload`, `validate_report`

---

## Swarm Coordinator Protocol

Call `swarm` from the **root conversation** (subagents cannot create a swarm). Omit `model` in `swarm` `add` calls so workers inherit the Coordinator's model.

### Turn 1 (Creation Turn)

Board tools (`read_board`, `post_message`, `swarm_wait`) are **not available** on the creation turn (they appear on Turn 2).

1. Call `swarm` with `action: "title"` (for example, `KHI release E2E: {target_short}`).
2. Call `swarm` with `action: "add"` and `workspace: "inherit"` for each worker:
   - `job-mode`
   - `oss-logs`
   - `docs-drift`
   - Optional `extra-{cluster_type}` (lowercase `a-z`, digits `0-9`, `-`, `_`, max 24 chars)
3. Each worker starts with a fresh conversation, so embed `{target}`, `{target_kind}`, `{evidence_dir}`, and lane-specific inputs directly in `brief`.
4. Print any non-empty `open_board` returned by `add` on its own line, then end the turn promptly so workers start and board tools activate on Turn 2.

### Turn 2+ (Coordination and Shutdown)

- **Read the board**: `read_board(since={last_seen_seq})`. Reference earlier messages as `#{seq}` rather than quoting them in full.
- **Message a worker**: `post_message(text="@{worker_name} ...")`. `@name` wakes a waiting worker; mention only the intended recipient.
- **Wait silently**: Call `swarm_wait(since={highest_seq_read}, mentions_only=true)` only when no Coordinator work remains and you are waiting on active workers. It ends the turn immediately, so send any `post_message` first in the same turn.
- **Terminate workers**: Call `swarm(action: "kill", name="{worker_name}")` only after collecting all outputs and screenshots into `{evidence_dir}`. Because `kill` is irreversible and does not stop helpers spawned by a worker, instruct workers not to spawn helpers.
- **Single-agent fallback**: If `swarm` is unavailable, run worker lanes sequentially as the Coordinator and note this in `report.md`.

---

## Worker Brief Templates

Fill every `{placeholder}` before sending. Because the board is shared across all members, never include credentials or raw tokens.

### `job-mode` Brief

```text
You own Lane 4 (Job Mode) of the KHI release E2E verification. Do not edit repository files and do not spawn helper workers.
- Target ({target_kind}): {target}
- Project ID: {project_id}
- Cluster name: {cluster_name} ({cluster_location})
- End time (UTC RFC3339): {end_time}
- Duration: {duration}
- Quota project (optional): {quota_project_or_none}
- Output directory: {evidence_dir}/job-mode
- Reference: .agents/skills/khi_release_e2e/references/checklists.md (Lane 4)
Wait for @coordinator to post the validated inspectionTypeId, feature IDs, and JSON parameter keys (or Web UI generated command), or use them if already posted, then run Job Mode. For binary targets, pre-create {evidence_dir}/job-mode/data and {evidence_dir}/job-mode/tmp (separate from {evidence_dir}/data and {evidence_dir}/tmp used by the running local KHI server) and pass --data-destination-folder and --temporary-folder. Confirm exit code 0 and a non-empty result.khi, leaving no container behind. Reply only to @coordinator with [done] / [failed] / [blocked], the exact command executed, exit code, output file path, byte size, elapsed time, any errors or leftover staging files, and any drift noticed in docs/en/setup-guide/job-mode.md.
```

### `oss-logs` Brief

```text
You own Lane 3 (OSS Kubernetes log upload) of the KHI release E2E verification. Do not edit repository files and do not spawn helper workers.
- Target ({target_kind}): {target}
- Coordinator local KHI URL (if reusable): {local_khi_url_or_none}
- OSS audit log file: {oss_log_path_or_none}
- Evidence directory: {evidence_dir}
- Reference: .agents/skills/khi_release_e2e/references/checklists.md (Lane 3)
Verify the input file is readable JSON Lines (audit.k8s.io/v1 Event objects), preferably with at least two distinct timestamps. If you have a CLI browser automation tool, either reuse {local_khi_url_or_none} in a separate browser session or start an auxiliary local KHI on an unused port (matching both -e PORT={aux_port} and -p 127.0.0.1:{aux_port}:{aux_port} for containers), upload the log, verify the timeline renders, save and visually inspect {evidence_dir}/screenshots/15-oss-upload-timeline.png, and stop any auxiliary server afterward. Do not write Python or curl scripts sending raw JSON-RPC to /mcp. Without a CLI browser, validate the input file only and hand off to @coordinator. Reply only to @coordinator with status ([done] / [handoff] / [failed] / [blocked]), input path and line count, screenshot path (if captured), console errors, and notes.
```

### `docs-drift` Brief

```text
You own Lane 5 (Documentation drift audit) of the KHI release E2E verification. Stay strictly read-only: do not edit repository files and do not spawn helper workers.
- Target ({target_kind}): {target}
- Evidence directory: {evidence_dir}
- Reference: .agents/skills/khi_release_e2e/references/checklists.md (Lane 5)
Run `{target} --help` and `{target} --version` directly (via `docker run --rm` for containers; do not rely on transcribed copies) and compare against the listed docs plus pkg/parameters/*.go, web/src/app/app.route.ts, pkg/task/inspection/**/inspection_type.go, and any live UI labels shared by @coordinator. Classify each finding as `Broken command / wrong ID`, `Stale UI label / copy`, or `Missing doc` with file path, line/section, documented text, and actual behavior. Reply only to @coordinator with [done] and a concise Markdown table (or `None`).
```

### Optional `extra-{cluster_type}` Brief

```text
You own the optional {cluster_type} lane of the KHI release E2E verification. Do not edit repository files, do not mutate the cluster unless explicitly authorized below, and do not spawn helper workers.
- Target ({target_kind}): {target}
- Cluster type: {cluster_type}
- Inputs: {cluster_type_inputs}
- Authorized scenario: {authorized_scenario}
- Evidence directory: {evidence_dir}
- Reference: .agents/skills/khi_release_e2e/references/checklists.md (Optional: Extra Cluster Types)
If you have a CLI browser, reuse the Coordinator's local KHI in a separate session or launch an auxiliary server on an unused port (matching both -e PORT={aux_port} and -p 127.0.0.1:{aux_port}:{aux_port}); otherwise hand off to @coordinator for built-in MCP or browser execution. Do not write Python or curl scripts sending raw JSON-RPC to /mcp. Stop any server you start when finished. Reply only to @coordinator with status, screenshot path ({evidence_dir}/screenshots/17-extra-{cluster_type}.png), and findings.
```

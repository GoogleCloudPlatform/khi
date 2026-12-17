---
name: khi-release-e2e
description: >-
  Run an end-to-end automated verification pass before a release and collect
  screenshot evidence and a reproducible report. Use for pre-release checks
  such as release candidates or betas. Do not use for routine PR checks.
---

# KHI Release E2E Verification

Verify a **single** user-specified open-source KHI release artifact (container image tag or binary) against real cluster data, real Cloud Shell startup, real browser rendering, and KHI's built-in MCP server. Save screenshot evidence and a reproducible Markdown report outside the repository.

## Scope and CI Gaps

Skip checks already covered by CI (`.github/workflows/pullrequest.yaml` and `.cloudbuild/github-vrt.yaml`), and focus on paths that require real external data, real container packaging, or a real browser.

| Covered by CI (skip) | Verified by this skill (real data & environment) |
| --- | --- |
| Go unit tests (`KHI_SKIP_CLOUD_LOGGING=true go test -race ./...`) | Real Cloud Logging, Cloud Monitoring autocomplete, Cloud Asset Inventory, and real Google Cloud auth (Cloud Shell metadata server and local ADC) |
| Angular / Karma unit tests (`make test-web`) | Real-browser Web UI flows, routing, streaming progress, WebGL/Canvas rendering, and absence of unexpected console/JS errors |
| Storybook VRT (`github-vrt.yaml`) | Full E2E screens loaded with real cluster data, plus same-release `.khi` export and re-import |
| MCP renderer test (`timeline_renderer_e2e_test.go` is skipped in `backend-tests` without Chrome) | Headless Chromium startup and `render_timelines` inside the target artifact (or confirming the tool is omitted on renderer-disabled builds) |
| Lint / format / proto / license / codequality / binary build | Cloud Shell `docker run`, Web Preview proxy, `Host` / cross-origin middleware, `--version`, Job Mode, OSS log upload, and documentation drift |

### Explicitly Out of Scope

- **Backward compatibility with `.khi` files exported by older KHI releases.**
- Editing KHI source code or documentation during verification. Record every bug or doc drift item in the report instead.
- Non-OSS KHI distributions or private extensions.
- **Inventing or running workload-generation scenarios (such as creating or deleting resources with `kubectl`).** Only run scenarios explicitly requested or authorized by the user.

## Inputs to Confirm Before Starting

Before executing, ask once concisely for any missing required or optional inputs instead of guessing.

| Input | Required | Notes |
| --- | --- | --- |
| Target artifact (`{target}`) | Required | **One** container image and tag (for example, `gcr.io/kubernetes-history-inspector/release:{tag}`, `develop:{sha}`) or a binary path / download URL (or request to build locally from `main`). Do not test extra variants unless asked. |
| GCP project ID (`{project_id}`) | Required | Project holding the target cluster's logs. |
| GKE cluster name (`{cluster_name}`) | Required | Also confirm `{cluster_location}` if needed by the form. If the user explicitly delegates selection, list clusters (for example, via `gcloud container clusters list`) and record the choice. |
| Time range (`{end_time}`, `{duration}`) | Required | UTC RFC3339 end time and duration (for example, `1h`). If the user explicitly delegates selection, inspect recent cluster operations to pick a window containing real activity and record it. |
| Authorized scenario | Required | Read-only inspection of existing logs, or a user-specified scenario. If omitted after confirming read-only intent, treat as read-only inspection of existing logs. |
| Quota project ID (`{quota_project_id}`) | Optional | Only when different from `{project_id}` (passed via `--quota-project-id`). |
| OSS audit log file (`{oss_log_path}`) | Optional | JSON Lines `kube-apiserver` audit log for the OSS upload lane. Prefer at least two distinct timestamps (a single-line, 0-second-span input can trigger an empty timeline canvas). Ask before generating a sample file. |
| Extra cluster types | Optional | Only when verifying Managed Airflow (Cloud Composer), GKE on AWS/Azure, or GDCV for Baremetal/VMware; supply project, cluster, and time range. |
| Evidence directory (`{evidence_dir}`) | Optional | Must live **outside** the Git repository. Defaults to the agent's session artifact directory or a fresh `mktemp -d`. |

## Lane Ownership

This skill **explicitly uses the `swarm` tool** to run independent verification lanes in parallel.

Swarm workers typically do not inherit user-configured MCP servers or interactive browser subagents, and Google Cloud Shell provides one VM per user. To avoid missing tools or Cloud Shell port `8080` conflicts, **the Coordinator owns authenticated browser interactions and built-in MCP tool calls**, while Swarm workers run parallel CLI, log-upload, and documentation-audit lanes.

| Lane | Owner | Responsibility |
| --- | --- | --- |
| Lane 1: Cloud Shell & core GKE Web UI | Coordinator | Documented Cloud Shell startup, Web Preview access, core GKE UI views, console errors, same-release `.khi` export/re-import, Job Mode `.khi` re-import, and MCP `interactiveUrl` check |
| Lane 2: MCP end-to-end | Coordinator | Full KHI MCP verification against `{target}` running locally on `127.0.0.1:8080` (**built-in agent MCP tools only**) |
| Lane 3: OSS Kubernetes log upload | `oss-logs` worker (or hand off to Coordinator without a CLI browser) | Validate the JSONL input and verify OSS log upload (directly if the worker has a CLI browser, reusing the Coordinator's running local KHI in a separate browser session or an unused auxiliary port; otherwise hand off to Coordinator Web UI / MCP `request_file_upload`) |
| Lane 4: Job Mode | `job-mode` worker (re-import by Coordinator) | Run `--job-mode` on `{target}`, confirm a non-empty `.khi` output, and pass the output path to the Coordinator for Web UI re-import |
| Lane 5: Documentation drift audit | `docs-drift` worker | Compare `{target} --help` and observed runtime behavior against commands, flags, URLs, and UI labels in the docs |
| Optional: Extra cluster types | `extra-{cluster_type}` worker / Coordinator | Run only when the user supplies inputs for an extra cluster type |

## Execution Order

Read [Lane Verification Checklists](references/checklists.md) before running checks, [MCP and Swarm Coordination](references/mcp-and-swarm.md) before starting the local server or spawning workers, and [Evidence Report Template](references/report-template.md) before writing the final report.

1. **Confirm inputs and create `{evidence_dir}`**
   - Resolve every missing input from the table above.
   - Create `{evidence_dir}` and `{evidence_dir}/screenshots` outside the Git repository so real project IDs, cluster names, and screenshots are never committed.
   - Determine `{target_kind}` (`container` or `binary`) and whether the headless renderer is disabled (for example, `-slim` image or `--mcp-disable-renderer`).

2. **Check environment capabilities and prepare the local target**
   - Check available browser automation (browser MCP server, interactive browser subagent, or CLI browser) and confirm that the built-in KHI MCP tools are registered.
   - If building from source, run `make build` on the requested revision (note that code generation may touch `pkg/generated` and `web/src/app/generated`; restore any unintended diffs during cleanup).
   - Run `{target} --version` and record the reported version string.
   - Follow [MCP and Swarm Coordination](references/mcp-and-swarm.md) to ensure `{target}` is running locally on `127.0.0.1:8080` (with ADC mounted for containers, and pre-created `--data-destination-folder` / `--temporary-folder` under `{evidence_dir}` for binaries). Never silently test a different KHI instance already listening on port `8080`.
   - If the user authorized a specific cluster-operation scenario, execute only those operations and record exact UTC timestamps.

3. **Launch the Swarm (Turn 1)**
   - From the root conversation, call `swarm` with `action: "title"`, then `action: "add"` for `job-mode`, `oss-logs`, and `docs-drift` (plus `extra-{cluster_type}` if requested). Because workers do not edit the repository, use `workspace: "inherit"` and omit `model` so workers inherit the Coordinator's model.
   - Do not call `read_board`, `post_message`, or `swarm_wait` during the creation turn (they become available on Turn 2). Print any non-empty `open_board` on its own line; see [MCP and Swarm Coordination](references/mcp-and-swarm.md).
   - If `swarm` is unavailable in the current harness, run Lanes 3–5 sequentially and record the fallback in `report.md`.

4. **Run Coordinator lanes in parallel with workers**
   - Refer to `plugins/khi/skills/khi-investigation/SKILL.md` for KHI MCP CEL syntax, string ID rules, and `render_timelines` annotations instead of guessing.
   - Execute **Lane 1** (Cloud Shell and core GKE Web UI) and **Lane 2** (built-in MCP end-to-end) following [Lane Verification Checklists](references/checklists.md).
   - Cloud Shell runs on a remote VM's port `8080`, so it does not conflict with the local KHI instance on `127.0.0.1:8080`.
   - Coordinate handoffs as results arrive:
     - Once Lane 1 or Lane 2 confirms the `inspectionTypeId`, feature IDs, and JSON parameters (or the generated Job Mode command), post them to `@job-mode`.
     - Re-import the `.khi` produced by `job-mode` in the Web UI and capture a screenshot.
     - If `oss-logs` lacks a CLI browser, complete OSS upload and screenshot capture via Web UI or MCP `request_file_upload`.
     - When the renderer is enabled, open the `interactiveUrl` returned by `render_timelines` in a browser and capture a screenshot.
     - Share observed UI labels and command discrepancies with `@docs-drift` before Lane 5 closes. Do not manually transcribe `--help` output for workers; let them run `{target} --help` directly or read stdout redirected to a file.

5. **Collect results, visually inspect screenshots, and write `report.md`**
   - Read worker updates with `read_board`, and call `swarm_wait` only when Coordinator work is finished and you are waiting solely on workers.
   - Open and visually inspect every captured PNG (including `render_timelines` outputs) before marking a visual check `PASS`. Check for blank canvases, garbled text, missing labels, clipped panels, and unexpected error banners.
   - Write `{evidence_dir}/report.md` using [Evidence Report Template](references/report-template.md).

6. **Clean up**
   - Stop and remove all local containers and background KHI processes started by this run.
   - Stop any KHI container or process started inside Cloud Shell (`Ctrl+C`, `docker stop`, etc.) to free port `8080`.
   - Close browser automation sessions opened for this run.
   - Remove temporary files created outside `{evidence_dir}` (keep `{evidence_dir}` for the user to inspect).
   - After collecting all outputs into `{evidence_dir}`, call `swarm` with `action: "kill"` for each worker (confirming no worker-spawned helpers remain).
   - Check `jj status` / `git status` to verify the repository working tree is clean (restoring `pkg/generated` / `web/src/app/generated` if a local build dirtied them).

## Environment Self-Recovery and Failure Policy

**Recover from environment, startup, and connectivity issues yourself before escalating to the user.**

- **Local KHI is not running**: Pull the image using the available container runtime (`docker`, or `podman` if unavailable), mount ADC read-only, and launch `{target}` on `127.0.0.1:8080` (or launch the binary directly with pre-created data and temp directories).
- **Another version or stale container occupies port `8080`**: Stop and replace it if it was launched by this workflow (or is clearly an idle container from an earlier E2E run). If an unrelated or unknown process holds port `8080`, ask the user before stopping it; if the user wants to keep it running, launch `{target}` on an unused port (for Web UI, Job Mode, and OSS lanes) and mark Lane 2 `BLOCKED` unless the built-in MCP client can be pointed to that port.
- **MCP tools are missing or disconnected**: Confirm the target responds on its MCP endpoint (default `http://127.0.0.1:8080/mcp`), verify `plugins/khi/.mcp.json` (or `plugins/khi/gemini-extension.json`) matches the harness MCP configuration, and retry. **Never bypass MCP by sending raw JSON-RPC requests to `/mcp` with `curl` or a Python script.**
- **Transient delays**: Wait and retry image pulls, Cloud Shell provisioning, `WORKBENCH_LOADING`, and `wait_inspection` timeouts.
- **When to pause and ask the user**: Escalate only actions requiring a human, such as interactive Google login / 2FA in Cloud Shell, refreshing expired ADC (`gcloud auth application-default login`), stopping an unknown process on port `8080`, missing IAM permissions, or restarting/reloading the session to pick up a newly configured MCP server. Never ask the user to paste passwords, raw IAM tokens, or ADC JSON into chat.
- **KHI bugs and documentation drift**: Do not edit repository files during the run. Record each issue as `FAIL` (or a drift item) with reproduction steps, command output, console errors, and screenshots, and continue remaining independent lanes (fail-continue).

### Status Definitions

- `PASS`: Completed against real data and environment, with visual inspection confirming expected output where applicable.
- `FAIL`: Error, regression, missing feature, broken rendering, unexpected console error, or documentation mismatch in the target artifact.
- `BLOCKED`: Preconditions could not be met even after self-recovery and escalation (for example, no browser automation tool, unauthenticated, insufficient IAM permissions, or unmovable port `8080` conflict for MCP).
- `N/A`: Not applicable to `{target}` (for example, Cloud Shell `docker run` for a local binary, or `render_timelines` on a renderer-disabled build).

## Evidence Rules

- Save all screenshots and `report.md` in `{evidence_dir}` outside the Git repository.
- Keep `{project_id}`, `{cluster_name}`, timestamps, `{target}`, and executed commands intact in `report.md` for local reproducibility.
- Never include credentials, access tokens, cookies, or raw ADC JSON in `report.md` or screenshots. Preserve the template's warning to redact private project and cluster names before sharing publicly.

## References

- [Lane Verification Checklists](references/checklists.md) — Detailed steps, pass criteria, and screenshot checkpoints for Lanes 1–5 and optional cluster types.
- [MCP and Swarm Coordination](references/mcp-and-swarm.md) — Local KHI startup, MCP self-recovery, OSS MCP tool/resource inventory, `swarm` turn protocol, and worker brief templates.
- [Evidence Report Template](references/report-template.md) — `{evidence_dir}` layout, screenshot naming conventions, and `report.md` template.

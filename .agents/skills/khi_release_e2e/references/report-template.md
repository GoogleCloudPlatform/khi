# Evidence Report Template

## Directory Layout

Always create `{evidence_dir}` outside the Git repository:

```text
{evidence_dir}/
├── report.md
├── local-khi.log              # Binary target only (or saved container logs on failure)
├── mcp-validation-draft.md    # Draft Markdown passed to request_report_upload / validate_report
├── data/                      # Binary target only: local server --data-destination-folder
├── tmp/                       # Binary target only: local server --temporary-folder
├── job-mode/
│   ├── data/                  # Binary target only: isolated Job Mode --data-destination-folder (avoids inspection-1.khi collision)
│   ├── tmp/                   # Binary target only: isolated Job Mode --temporary-folder
│   └── result.khi             # Optional to delete after re-import verification if large
└── screenshots/
    ├── 01-cloudshell-startup.png
    ├── 02-ui-welcome.png
    ├── 03-ui-wizard-features.png
    ├── 04-ui-wizard-params.png
    ├── 05-ui-inspection-done.png
    ├── 06-ui-timeline.png
    ├── 07-ui-filtered.png
    ├── 08-ui-log-history.png
    ├── 09-ui-diff.png
    ├── 10-ui-topology.png
    ├── 11-ui-khi-reimport.png
    ├── 12-mcp-render.png
    ├── 13-mcp-render-refined.png
    ├── 14-mcp-interactive.png
    ├── 15-oss-upload-timeline.png
    ├── 16-jobmode-reimport.png
    └── 17-extra-{cluster_type}.png   # Optional
```

When any checkpoint fails, save `{NN}-{lane}-{checkpoint}-fail.png` (and place any extra screenshots under `screenshots/` as well).

---

## `report.md` Template

Copy the template below to `{evidence_dir}/report.md` and fill every `{placeholder}`. Keep `{project_id}`, `{cluster_name}`, timestamps, and executed commands intact for local reproducibility. Never include credentials, access tokens, cookies, or raw ADC JSON.

````markdown
# KHI Release E2E Verification Report

> **Local reproducibility notice**: This report contains real project IDs, cluster names, and executed commands. Redact any private identifiers before posting to a public GitHub Release, Issue, or PR.

## Metadata

- **Target artifact**: `{target}` (`{target_kind}`)
- **Reported `--version`**: `{reported_version}`
- **Renderer state**: `enabled` | `disabled`
- **Executed at (UTC)**: `{utc_timestamp}`
- **Reference repo revision (doc audit)**: `{repo_rev}`
- **GCP project ID**: `{project_id}`
- **GKE cluster**: `{cluster_name}` (`{cluster_location}`)
- **Time window**: end `{end_time}`, duration `{duration}`
- **Authorized scenario**: `{read_only_or_user_scenario}`
- **Execution mode**: `swarm` | `single-agent fallback`
- **Overall verdict**: `PASS` | `FAIL` | `BLOCKED`

## Environment and Self-Recovery Notes

- **Browser automation**: `{tool_or_unavailable}`
- **Built-in MCP client**: `{connected_url_or_unavailable}`
- **Container runtime**: `{docker_or_podman_or_none}`
- **Self-recovery actions taken**:
  - {Example: pulled `{target}` and started it on `127.0.0.1:8080`, or `None`}

## Summary Matrix

| Lane | Check | Status | Evidence | Notes |
| --- | --- | --- | --- | --- |
| Preflight | `--version` matches target | `PASS` | — | `{reported_version}` |
| Lane 1 | Cloud Shell startup & Web Preview | `PASS` | [01](screenshots/01-cloudshell-startup.png), [02](screenshots/02-ui-welcome.png) | |
| Lane 1 | New Inspection wizard & autocomplete | `PASS` | [03](screenshots/03-ui-wizard-features.png), [04](screenshots/04-ui-wizard-params.png), [05](screenshots/05-ui-inspection-done.png) | |
| Lane 1 | Timeline rendering & interaction | `PASS` | [06](screenshots/06-ui-timeline.png) | |
| Lane 1 | Filtering (timeline / log body) | `PASS` | [07](screenshots/07-ui-filtered.png) | |
| Lane 1 | Logs / History panes | `PASS` | [08](screenshots/08-ui-log-history.png) | |
| Lane 1 | Diff view | `PASS` | [09](screenshots/09-ui-diff.png) | |
| Lane 1 | Graph view | `PASS` | [10](screenshots/10-ui-topology.png) | |
| Lane 1 | Browser console & network errors | `PASS` | — | |
| Lane 1 | Same-release `.khi` export / re-import | `PASS` | [11](screenshots/11-ui-khi-reimport.png) | |
| Lane 2 | MCP resources (`inspection-types`, `inspections`, `remote-storage`) | `PASS` | — | |
| Lane 2 | MCP inspection lifecycle & cancel | `PASS` | — | |
| Lane 2 | MCP search, logs, revisions, manifest, diff | `PASS` | — | |
| Lane 2 | MCP `render_timelines` + `parentSceneId` | `PASS` | [12](screenshots/12-mcp-render.png), [13](screenshots/13-mcp-render-refined.png) | `N/A` when renderer disabled (record tool omission check) |
| Lane 2 | MCP `interactiveUrl` in browser | `PASS` | [14](screenshots/14-mcp-interactive.png) | `N/A` when renderer disabled |
| Lane 2 | MCP `request_report_upload` + `validate_report` | `PASS` | — | 0 findings on real draft; finding reported on dummy token |
| Lane 2 | MCP `export_inspection` download | `PASS` | — | |
| Lane 3 | OSS Kubernetes log upload | `PASS` | [15](screenshots/15-oss-upload-timeline.png) | |
| Lane 4 | Job Mode execution & `.khi` output | `PASS` | — | `{byte_size}` bytes, `{duration}` |
| Lane 4 | Job Mode `.khi` Web UI re-import | `PASS` | [16](screenshots/16-jobmode-reimport.png) | |
| Lane 5 | Documentation drift audit | `PASS` | — | `{finding_count}` findings |

## Failure and Blocker Details

List every `FAIL` or `BLOCKED` row with reproduction steps, output/errors, console logs, and screenshot links. Write `None.` if all passed.

### {Short issue title}

- **Lane / Check**: `{lane_check}`
- **Status**: `FAIL` | `BLOCKED`
- **Screenshot**: [screenshot](screenshots/{filename})
- **Commands / Steps**:
  1. `{step_or_command}`
- **Expected**: `{expected}`
- **Observed**: `{observed}`

## Documentation Drift

Write `None.` if no drift was found.

| Severity | File / Section | Documented | Actual |
| --- | --- | --- | --- |
| `Broken command / wrong ID` | `docs/en/...` | `{doc_text}` | `{actual}` |

## Commands Executed

Record the main startup and verification commands verbatim (excluding credentials):

```bash
{commands}
```

## Cleanup Checklist

- [ ] Stopped and removed local KHI containers / processes
- [ ] Stopped KHI containers / processes in Cloud Shell
- [ ] Closed browser automation sessions
- [ ] Killed all Swarm workers (`swarm` `status` shows no active workers)
- [ ] Verified the repository working tree is clean (`jj status` / `git status`)
````

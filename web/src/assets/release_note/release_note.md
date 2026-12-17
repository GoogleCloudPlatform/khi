These release notes only include featured changes. For other minor changes and bug fixes, please see the [GitHub Releases](https://github.com/GoogleCloudPlatform/khi/releases) page.

# Unreleased

## Remote Inspection Storage (Google Drive)

KHI can now browse, import, and save `.khi` archives directly against a confined Google Drive folder using `--google-drive-folder-id` (with optional `--google-drive-read-only` and `--google-drive-display-name`). Remote storage works from both the Web UI (including deep-link loading) and the MCP server (`khi://remote-storage` and the remote transfer tools).

## Cloud Load Balancing Log Inspection

Added support for Cloud Load Balancing L7 access logs (with Cloud Asset Inventory IP lease discovery) and Cloud Load Balancing L4 Passthrough flow logs (with optional Dataplane V2 Pod correlation).

## MCP Export, Report Validation, and Rendering Improvements

- Added `export_inspection` to issue short-lived HTTP download URLs for completed `.khi` archives.
- Enhanced `validate_report` with multi-inspection grounding, uploaded Markdown report artifacts via `request_report_upload`, and log-grounded wildcard globs and dotted YAML field paths.
- Improved `render_timelines` with right-side timeline legends, YAML ancestor context in evidence cards, and acting principals on rendered evidence.

## Memory-Budget Workbench Management and Rendering Updates

- Loaded workbenches are now managed by a memory budget (`--max-loaded-workbench-memory-mb`) that automatically respects host RAM, container cgroup memory limits, and `GOMEMLIMIT`.
- Upgraded timeline rendering with SDF event markers, physical-pixel antialiasing, hierarchy boundary highlights, viewport-pinned revision labels, and a WebGL timeline background.
- Removed the deprecated `--access-token` CLI flag in favor of runtime access token overrides via `AccessTokenService`.

# v0.62.1 (November 27 2026)

## Unicode and CJK Fonts for Timeline Rendering

Bundled Unicode and CJK fallback fonts in the default container image so headless Chrome renders non-ASCII labels cleanly in `render_timelines` output.

# v0.62.0 (November 20 2026)

## Annotated MCP Timeline Rendering and Agent Skill

Added annotated timeline scenes (markers, spans, connectors, callouts, row highlights, and diff/manifest/log excerpts with co-anchored badge synchronization) to `render_timelines`, along with the bundled agent extension and `khi-investigation` skill under `plugins/khi/`.

## String Masking and Masked `.khi` Export

Added the **Mask** view (**File** -> **Mask & Export .khi...**) with string pool masking, live preview, and masked `.khi` export for sharing sanitized inspections.

## Dataplane V2, Cilium, and Managed CSM Log Support

Added Dataplane V2 network policy logs, `CiliumEndpoint` / `cilium-agent` / `cilium-cni` log enrichment and Pod linking, and managed Cloud Service Mesh control plane (`istio_control_plane`) log support.

## Host and Origin Header Validation

Added `Host` and `Origin` header validation on HTTP and MCP routes to protect local servers. Requests for custom hostnames can be allowed via `--allowed-hosts` (`KHI_ALLOWED_HOSTS`).

# v0.61.1 (October 29 2026)

## Actionable IAM Permission Errors

Google Cloud permission errors now report the missing IAM permission and recommended IAM roles to grant.

# v0.61.0 (October 26 2026)

## Built-in Model Context Protocol (MCP) Server

Added an embedded MCP server at `/mcp` (Streamable HTTP) and `/mcp/sse` (SSE) enabling AI agents to create inspections and query timelines, logs, manifests, and diffs.

## Toggleable Cloud Asset Inventory Snapshots and Serial Port Linking

Made **Cloud Asset Inventory Resource Snapshots** a toggleable feature in the New inspection wizard, and linked Pod and Node timelines via Pod UIDs in serial port logs.

# v0.60.1 (October 22 2026)

## Timeline Time Range Filtering and Task Graph Diagnostics

Added **Time range** filtering in the toolbar, an inspection name field with uniqueness validation, and direct links from the New inspection dialog to the Task Graph Diagnostics view (`/debug/task-graph`).

# v0.59.0 (September 17 2026)

## Initial Resource State via Cloud Asset Inventory

KHI can now fetch supplementary snapshots from Cloud Asset Inventory to reconstruct the initial state of pre-existing GKE clusters, node pools, and Kubernetes resources before the inspection window begins.

## Start from a Job Mode Command and Expanded Log Support

- Added **Or start from a job command** on the start screen and included generated job commands in inspection metadata.
- Added HPA controller logs, NEG endpoint lifecycle tracking (`GCE_VM_IP`), in-cluster CSM control plane logs, handling for truncated Kubernetes audit logs, and container/pod sandbox ID binding across node logs.
- Defaulted the Kubernetes kind filter to exclude `leases`, added inline editable filter chips and multi-term log search, and displayed Cloud Logging fetch ETA.

# v0.58.0 (August 31 2026)

## Log Volume Estimation Before Inspection

When setting up a new inspection, KHI now estimates the matching log volume in real time based on your selected parameters, namespaces, and log types. You can quickly see the estimated total logs and individual query volumes before starting the inspection, making it easy to fine-tune query ranges and avoid unexpectedly large queries.

<img src="assets/release_note/log-volume-estimation.png" alt="Real-time log volume estimation in the new inspection dialog" width="512px">

## Backend-Powered Processing Architecture

Heavy computation workloads—such as log filtering, CEL expression evaluation, architecture graph generation, and structured manifest handling—have been migrated from the browser frontend to the backend server. Powered by Connect-RPC streaming and services, this backend-driven architecture allows KHI to process and manage large datasets much more efficiently.

## Blazing-Fast Search with Full-Text Indexing

KHI now builds a high-performance full-text search index on the backend during data ingestion (using Trigram indexing backed by Roaring Bitmaps). This enables near-instant text and regular expression searches across millions of log entries, significantly speeding up timeline exploration and troubleshooting.

## Drastically Reduced Frontend Memory and Improved Responsiveness

With heavy processing and full dataset storage offloaded to the backend, structured data and manifests are now loaded on demand. This substantially reduces browser memory consumption, prevents UI freezing, and ensures a smooth, lightweight experience even when exploring massive log files.

# v0.57.0 (July 9 2026)

## Enhanced Diff View Tooltips

We have added new tooltips to the Diff view to provide more context about changes.

><img src="assets/release_note/diff-managed-field.png" alt="Managed fields tooltip showing editor information" width="512px">
>
> **Field Editor Information**
>
> You can now see who edited each field by hovering your mouse over it in the Diff view. This information is extracted from `metadata.managedFields`, which would be almost impossible to read manually.

> <img src="assets/release_note/diff-mutating-webhook.png" alt="Mutating webhook tooltip showing mutation source" width="512px">
>
> **Mutating Webhook Identification**
>
> If a change was made by a `MutatingWebhookConfiguration`, a tooltip will now show this information. This is parsed from the JSONPatch payload log label in the audit log, which would be practically impossible to read manually. This feature helps you easily identify which change was caused by which webhook, even when original requests and multiple webhook mutations are mixed.

# v0.56.6 (July 1 2026)

## Job Mode Command Generator

In the dialog to start a new inspection, KHI now generates a copy-pasteable CLI command based on your selected inspection target, enabled features, and parameter inputs. You can easily copy the command to execute KHI in job mode in automated environments.

<img src="assets/release_note/job_mode.png" alt="Job mode command generation UI" width="512px">

Copy the comand after filling out the parameters on the forms.

# v0.56.0 (June 20 2026)

## Breaking changes on `.khi` File Schema

**[IMPORTANT] Compatibility Warning: This version includes breaking changes with no backwards compatibility for older `.khi` files.**

If you need to open `.khi` files created with previous versions, please continue to use v0.55.x.  
This format update significantly reduces file sizes, allowing much larger log datasets to be rendered smoothly in the frontend.

| Scenario |   Logs    | Old Format | New Format | Reduction |
| :------: | :-------: | :--------: | :--------: | :-------: |
|  Basic   |  223,464  |  128.2 MB  |  19.4 MB   |   x6.6    |
|  Large   | 1,386,843 |  885.3 MB  |  144.4 MB  |   x6.1    |

The new file schema is organized based on Protocol Buffers, enabling future updates while maintaining compatibility.  
Previously, the timeline data structure strictly assumed Kubernetes resource hierarchies (`APIVersion` -> `Kind` -> `Namespace` -> `Resource` -> `Subresource`). This made it difficult to properly visualize logs from non-Kubernetes environments like Cloud Service Mesh or Managed Airflow without forcing them into virtual namespaces. This release introduces intuitive timeline structures to resolve this issue and support a wider variety of service logs in the future.

## Enhanced Timeline and Log Search

<img src="assets/release_note/filter_ui.png" alt="New filter UI overview" width="512px">

> **New Filter UI**

With the introduction of various timeline structures, we overhauled the timeline filtering experience. Beginners can simply click `+ Add filter` to add a filter builder and narrow down displayed timeline events.

In addition to traditional group selection filters, we added support for complex search queries essential for real-world troubleshooting, such as "timelines containing Pods with a specific IP" or "Pods with specific labels."

<img src="assets/release_note/advanced_filter_ui.png" alt="Advanced Filter UI supporting CEL expressions" width="512px">

> **Advanced Filter UI**

The Advanced Filter UI allows you to write flexible query conditions using Common Expression Language (CEL) expressions.

- _(Example)_ `revision_body("metadata.labels.role", "critical-component")` : Filters timelines that have a moment with a specific label.

_Note: For a detailed guide on writing CEL expressions, click the help button in the top-right toolbar._

<img src="assets/release_note/context_menu.png" alt="Context menu added to the right of timeline names" width="512px">

> **Context Menu for Timelines**

You can now exclude specific timelines directly from the view by clicking the three-dot menu marker to the right of a timeline name. This allows you to intuitively hide unnecessary noise without writing filters.

## In-View Search Support (Ctrl + F)

Previously, searching within manifests or log messages required relying on browser-native search. You can now search directly inside each view.

<img src="assets/release_note/body-search.png" alt="Search UI inside log view and history view" width="512px">

> **In-View Search UI**

Pressing `Ctrl + F` (or `Cmd + F` on Mac) inside the log view or history view opens a dedicated search UI. Matches are highlighted and you can jump between search results.

## Integrated Topology View

The topology view, which visualizes resource relationships at a specific point in time, has been integrated into the main window as a docking pane.

<img src="assets/release_note/topology.png" alt="Topology view showing cluster resource relationships interactively" width="512px">

> **Topology View**: Clicking any position on the timeline interactively draws the cluster resource relationship diagram at that exact moment.

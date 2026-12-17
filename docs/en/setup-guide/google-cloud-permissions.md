Language: English | [日本語](/docs/ja/setup-guide/google-cloud-permissions.md)

# Google Cloud Permissions & Configuration Guide

Kubernetes History Inspector (KHI) fetches Kubernetes audit logs from Google Cloud Logging. To run inspections on GKE clusters or Google Cloud environments, the identity running KHI requires appropriate IAM permissions and Google Cloud Audit Logging configurations.

## IAM Permissions

### Required & Recommended Permissions

To allow KHI to query Cloud Logging and provide autocomplete candidates in the New Inspection dialog:

* **Required Permission**:
  * `logging.logEntries.list` - Used to query log entries from Cloud Logging.
* **Recommended Permissions**:
  * `monitoring.timeSeries.list` - Used to fetch autocomplete candidates for cluster names and resources and to estimate matching log volumes before running an inspection.
  * `container.clusters.list` - Used for cluster metadata discovery when using **Managed Airflow** (Cloud Composer) features.
  * `compute.regions.list` - Used to fetch Compute Engine region autocomplete candidates for the `Location` field.
  * `cloudasset.assets.listResource` - Used to fetch initial snapshots of GKE clusters, node pools, and Kubernetes resources that existed at the inspection start time (including resources deleted before the inspection runs).
  * `logging.views.access` - Used when querying restricted or custom Cloud Logging log views.
  * `serviceusage.services.use` - Required on the quota project when using `--quota-project-id` or when Google Cloud checks API usage against a separate consumer project.

### Recommended IAM Roles

Instead of assigning individual permissions, you can assign standard IAM roles matching the features you use:

| IAM Role | Role ID | Purpose |
| --- | --- | --- |
| **Logs Viewer** | `roles/logging.viewer` | Allows querying standard logs in Cloud Logging. |
| **Private Logs Viewer** | `roles/logging.privateLogViewer` | Allows querying audit logs containing sensitive payload data. (Recommended for full audit log access) |
| **Logs View Accessor** | `roles/logging.viewAccessor` | Grants access to specific Cloud Logging log views (`logging.views.access`). |
| **Monitoring Viewer** | `roles/monitoring.viewer` | Allows reading monitoring time series for autocomplete and pre-inspection log volume estimation. |
| **Kubernetes Engine Viewer** | `roles/container.viewer` | Allows listing cluster metadata (for example, Managed Airflow cluster discovery). |
| **Compute Viewer** | `roles/compute.viewer` | Allows listing Compute Engine regions for `Location` autocomplete. |
| **Cloud Asset Viewer** | `roles/cloudasset.viewer` | Allows fetching supplementary initial resource snapshots from Cloud Asset Inventory. |
| **Service Usage Consumer** | `roles/serviceusage.serviceUsageConsumer` | Allows using a project as the quota/billing project (`serviceusage.services.use`). |

### Supplementary Resource State via Cloud Asset Inventory

KHI can query Cloud Asset Inventory (CAI) to reconstruct the initial state of Kubernetes resources, GKE clusters, and node pools that existed prior to your inspection time window. In the New inspection wizard, **Cloud Asset Inventory Resource Snapshots** is enabled by default on **Select what you want to query** and can be toggled off per inspection.

> [!NOTE]
> **Cloud Asset Inventory is strictly a supplementary data source.**
> Audit logs in Cloud Logging remain the primary, authoritative source of truth for KHI because they capture every API operation with exact timestamps. In contrast, Cloud Asset Inventory records periodic, asynchronous snapshots; short-lived resources or rapid state transitions may not be captured, and snapshot timestamps may experience slight ingestion lag.
>
> KHI uses CAI solely to establish baseline resource states at the start of an inspection via `ListAssets`. KHI does not pre-check Cloud Asset Inventory's 35-day snapshot retention window before calling the API; if `ListAssets` returns an error (for example, because the start time is outside CAI's retention period or the identity lacks `roles/cloudasset.viewer`), KHI logs a warning and continues the inspection using Cloud Logging audit logs alone.

---

## Authentication Methods

KHI uses Google Cloud Application Default Credentials (ADC) to authenticate API requests to Cloud Logging.

### 1. Cloud Shell (No setup required)

When running KHI in Google Cloud Shell, KHI automatically uses the Cloud Shell default compute metadata service. No additional credential file mounting is needed.

```bash
docker run -p 127.0.0.1:8080:8080 gcr.io/kubernetes-history-inspector/release:latest
```

### 2. Local Environment via User Credentials (gcloud ADC)

When running KHI on your local workstation (Linux, macOS, or Windows), generate ADC credentials using `gcloud` and mount the credentials file into the container:

1. Generate Application Default Credentials:

   ```bash
   gcloud auth application-default login
   ```

2. Run KHI container with mounted credentials:

   **Linux / macOS / WSL:**

   ```bash
   docker run \
     -p 127.0.0.1:8080:8080 \
     -v ~/.config/gcloud/application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro \
     gcr.io/kubernetes-history-inspector/release:latest
   ```

   **Windows PowerShell:**

   ```bash
   docker run `
     -p 127.0.0.1:8080:8080 `
     -v $env:APPDATA\gcloud\application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro `
     gcr.io/kubernetes-history-inspector/release:latest
   ```

### 3. Service Account Key

If running KHI on a VM instance (e.g., GCE) or with a dedicated Service Account, assign the required permissions to the attached service account or mount the key file:

```bash
docker run \
  -p 127.0.0.1:8080:8080 \
  -e GOOGLE_APPLICATION_CREDENTIALS=/tmp/sa-key.json \
  -v /path/to/sa-key.json:/tmp/sa-key.json:ro \
  gcr.io/kubernetes-history-inspector/release:latest
```

### 4. Service Account Impersonation

If you need to impersonate a service account using `gcloud`:

```bash
gcloud auth application-default login --impersonate-service-account=<SERVICE_ACCOUNT_EMAIL>
```

### 5. OAuth 2.0, Project Flags, and Google Drive Remote Storage

* **OAuth 2.0**: Configure `--oauth-client-id` (`KHI_OAUTH_CLIENT_ID`), `--oauth-client-secret` (`KHI_OAUTH_CLIENT_SECRET`), and `--oauth-redirect-uri` to obtain access tokens via OAuth 2.0 (optional: `--oauth-redirect-target-serving-path`, default `/oauth/callback`, and `--oauth-state-suffix`).
* **Project flags**:
  * `--quota-project-id`: Specifies a separate Google Cloud project used as the quota project for API requests (requires `serviceusage.services.use` on that project).
  * `--fixed-project-id` (`KHI_FIXED_PROJECT_ID`): Prefills and locks the Google Cloud project ID in the New inspection form.
* **Google Drive remote storage** (optional, server mode only):
  * `--google-drive-folder-id` (`KHI_GOOGLE_DRIVE_FOLDER_ID`): Enables the built-in Google Drive provider and confines browsing, importing, and saving `.khi` archives to that concrete folder and its descendants (reserved aliases such as `root`, `appDataFolder`, and `appData` are rejected).
  * `--google-drive-read-only` (`KHI_GOOGLE_DRIVE_READ_ONLY`): Disables saving `.khi` archives and requests the read-only Google Drive OAuth scope.
  * `--google-drive-display-name` (`KHI_GOOGLE_DRIVE_DISPLAY_NAME`): Customizes the provider display name shown in the UI and MCP (default: `Google Drive`).
  * When OAuth 2.0 is enabled, KHI automatically adds the required Drive OAuth scope. Otherwise, it uses a runtime access token override or ADC with that Drive scope (and `--quota-project-id` if set).

---

## Audit Logging Configuration

### Kubernetes Engine API Audit Logs

* **Default**: KHI fully functions with default Google Cloud audit logging configuration.
* **Recommended**: Enable `DATA_WRITE` Data Access audit logs for Kubernetes Engine API.

> [!TIP]
> Enabling `DATA_WRITE` audit logs records patch requests to Pod or Node `.status` fields.
> KHI uses these logs to display detailed container status histories. If disabled, KHI infers container state from Pod deletion logs, but status changes during Pod execution may not be fully captured.

### Setup Instructions

1. Go to the [Audit Logs page](https://console.cloud.google.com/iam-admin/audit) in the Google Cloud Console.
2. In the Data Access audit logs configuration table, select **Kubernetes Engine API** from the Service column.
3. In the Log Types tab, select the **Data write** Data Access audit log type.
4. Click **Save**.

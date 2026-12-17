# Job Mode Guide (For CI/CD and Automation)

KHI includes a **Job mode** that performs log analysis and exports a `.khi` file to a specified path without starting the web server.

Job mode is useful for automated workflows, such as generating `.khi` files when alerts are triggered or capturing inspection snapshots during CI/CD pipeline runs (deployments, tests, etc.). The generated `.khi` file can later be uploaded to the KHI Web UI for interactive analysis.

## Obtaining Job Mode Commands from the Web UI

When you fill out the parameters on the **New inspection** dialog in the KHI Web UI, a Job mode CLI command representing those parameters is generated in the **Run as job command** card in the right pane (below **Query** and above **Task graph**). You can also paste an existing job command via **Or start from a job command** on the start screen to prefill the wizard.

![Job Mode in KHI UI](../../images/job-mode.png)

> [!NOTE]
> The CLI command displayed in the UI uses a direct binary execution format (e.g., `./khi ...`).
> When running the native binary directly, ensure that both `--data-destination-folder` (default: `./data`) and the parent directory of `--job-export-destination` already exist, because KHI does not create them automatically. KHI first writes `inspection-1.khi` inside `--data-destination-folder` and then copies it to `--job-export-destination` (leaving `inspection-1.khi` behind). The official Docker image avoids the missing `./data` error by setting `--temporary-folder=/` and `--data-destination-folder=/` in its entrypoint.

## Running in Docker Containers

Mount the output directory into the container (e.g., `-v $(pwd):/output`). If you run outside an environment with a Google Cloud metadata server (such as Cloud Shell), also mount your Application Default Credentials (ADC) file or pass `GOOGLE_APPLICATION_CREDENTIALS`:

```bash
docker run --rm \
  -v $(pwd):/output \
  -v ~/.config/gcloud/application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro \
  gcr.io/kubernetes-history-inspector/release:latest \
  --job-mode \
  --job-inspection-type="gcp-gke" \
  --job-inspection-features="ALL" \
  --job-inspection-values='{"cloud.google.com/common/input-project-id":"my-gcp-project","cloud.google.com/k8s/input-cluster-name":"my-cluster","cloud.google.com/common/input-location":"us-central1"}' \
  --job-export-destination="/output/result.khi"
```

Parameter keys in `--job-inspection-values` use KHI's full form task IDs (for example, `cloud.google.com/common/input-end-time` and `cloud.google.com/common/input-duration` for the query time range). Copy the command from the Web UI to get the exact keys and default values for your selected inspection type and features. If `--job-export-destination` points to a subdirectory (for example, `/output/subdir/result.khi`), create that parent directory beforehand.

> [!IMPORTANT]
> **Replacing File Placeholders and Mounting Input Files**
>
> When the inspection parameters include local files (such as uploaded log files), the generated command contains `"path/to/file"` as a placeholder in `--job-inspection-values`.
> When executing via Docker, replace `"path/to/file"` with the actual input file path mounted inside the container:
>
> ```bash
> docker run --rm \
>   -v $(pwd):/output \
>   -v /path/to/local/audit.log:/input/audit.log:ro \
>   gcr.io/kubernetes-history-inspector/release:latest \
>   --job-mode \
>   --job-inspection-type="oss-kubernetes-from-files" \
>   --job-inspection-features="ALL" \
>   --job-inspection-values='{"khi.google.com/oss/form/kube-apiserver-audit-log-files":"/input/audit.log"}' \
>   --job-export-destination="/output/result.khi"
> ```

## Parameter Details

- `--job-inspection-features`: Pass a comma-separated list of feature IDs (as shown in the Web UI command), or `"ALL"` (case-insensitive) to enable every feature available for the chosen inspection type.
- Common companion flags: `--data-destination-folder`, `--temporary-folder` (for isolating staging and temporary files), and `--quota-project-id` (for billing/quota attribution on Google Cloud API calls).

For the full definitions and specifications of all flags, see [pkg/parameters/job.go](../../../pkg/parameters/job.go), [pkg/parameters/common.go](../../../pkg/parameters/common.go), and [pkg/parameters/auth.go](../../../pkg/parameters/auth.go).

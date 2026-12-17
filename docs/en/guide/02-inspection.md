# Inspection

[< Previous: UI Layout](./01-ui-overview.md) | [Next: Timeline View >](./03-timeline-view.md)

---

When you start KHI, the welcome screen appears. From this screen, you can create new inspections or load previously exported `.khi` inspection files.

## Start Screen Structure

![Start Screen Structure](/docs/en/images/startup-elements.png)

| Number | Component | Description |
| :--- | :--- | :--- |
| **1** | **New Inspection** | Collects and processes logs from sources like Cloud Logging or JSON Lines audit log files to create a new inspection dataset. Below it, **Or start from a job command** lets you reopen and run a previously generated Job Mode CLI command. |
| **2** | **Open from local file** | Loads and reopens a previously exported `.khi` file. When remote storage (such as Google Drive) is configured, an **Open from &lt;provider&gt;** button also appears. |
| **3** | **Available inspection data** | Displays active and completed inspections. Click **Open** to launch the visualization view, **Download** to export as a `.khi` file, **Save to &lt;provider&gt;** (when remote storage is enabled), or **Cancel** while running. The icon buttons on the right open the run task graph and inspection metadata. |

## Managing Inspections

### Renaming an Inspection

Clicking the title of an inspection card in the list allows you to edit its name inline.

![Renaming an Inspection](/docs/en/images/startup-rename-inspection.png)

This is useful for tagging datasets with cluster names, incident IDs, or investigation notes for easy identification.

## Creating a New Inspection

In KHI, the process of collecting logs and preprocessing them into a structured dataset (`.khi` file) is called an "inspection". Unless you already have an exported `.khi` file, creating a new inspection is the first step toward visualizing your cluster logs.

Clicking the **New Inspection** button on the start screen launches a 3-step setup wizard.

### 1. Select the inspection target

Choose the inspection target you want to analyze (for example, Google Kubernetes Engine, Managed Airflow, or OSS Kubernetes Log Files).

![Select Cluster Type](/docs/en/images/startup-new-inspection-cluster.png)

### 2. Select what you want to query

A list of available log sources and supplementary data sources (such as Cloud Asset Inventory snapshots) appears as selectable cards based on the chosen target. Select the cards you wish to include and click **Next**.

![Select Log Types](/docs/en/images/startup-new-inspection-log-types.png)

### 3. Input parameters

Enter the required query parameters based on the selected features, such as the time window, Project ID, Cluster name, Location, and resource Kinds.

![Input Parameters and Filter Preview](/docs/en/images/startup-new-inspection-parameters.png)

As you fill in the parameters, the **Query** card on the right pane previews the generated Cloud Logging filter expressions along with estimated log counts in real time.

> [!NOTE]
> If you select **OSS Kubernetes Log Files**, you will be prompted to upload local JSON Lines audit log files instead of entering Cloud Logging query parameters.

### Command for Job Mode and Task Graph

In the right pane, below **Query** and above **Task graph**, the **Run as job command** card generates the equivalent CLI command for running this inspection in Job Mode. Below it, the **Task graph** card provides **Open Task Graph Diagnostics** to inspect the resolved task execution graph.

To automate `.khi` file generation within CI/CD pipelines or automated incident response scripts, see the [Job Mode Guide](../setup-guide/job-mode.md).

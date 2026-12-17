# User guide

> [!NOTE]
> This document explains how to use KHI after running it. If you haven't run KHI, please check [README](/README.md). For the full multi-chapter user guide, see [Introduction](./00-introduction.md).

## Query logs with KHI

Once you run KHI and open the page served by it, you will see the welcome page.
You can query your logs by clicking the **New Inspection** button, or click **Open from local file** to load an existing `.khi` file (you can also reopen a previous command via **Or start from a job command**).
After starting a query, you will see the inspection under **Available inspection data** on the right side.

![User guide: start screen](/docs/en/images/guide-start-screen.png)

To query your cluster logs, you would need to fill few information with 3 steps.

1. **Select the inspection target**
1. **Select what you want to query**
1. **Input parameters**

![User guide: query logs](/docs/en/images/guide-query.png)

After clicking the `Run` button on the query dialog, you will see progress bars on the start screen.
Once the query done, you can open the visualization result with hitting the `Open` button.

## Understanding the visualization

After opening the log, you will see a colorful visualization.
This is the main view of KHI, and you can see the timeline diagram on the left side, which reveals the macroscopic behavior of resources in your cluster.
The right side is dedicated to details of each resource. You can see detailed information by selecting a resource in the timeline.

![User guide timeline screens](/docs/en/images/guide-timeline-screen.png)

### Timeline view

Timelines in the diagram are displayed in hierarchical order (Kind > Namespace > Resource name > Subresource).
To scale the timeline diagram in or out, hold the Shift key and scroll your mouse. KHI will scale the view around the time point at your mouse pointer location.

![User guide timeline diagram](/docs/en/images/guide-timeline-diagram.png)

The colorful belts on the timelines are called `revisions`. Each revision represents a state that continues from its left edge (start time) to its right edge (end time).
You can see the meaning of each color by hovering your mouse pointer over the revision.

KHI also shows several supplemental timelines as pseudo-subresource timelines. These pseudo-subresources are not actual subresources in Kubernetes, but KHI associates these complementary timelines with resources for better visualization. The color meanings of these pseudo-subresources may vary depending on their relationship with their parent resource.
This relationship is indicated by a colorful chip next to the subresource name on the left side.

![User guide timeline revisions](/docs/en/images/guide-timelines-revisions.png)

Diamond shapes on the timelines are called `events` in KHI (note that these are not Kubernetes events). These indicate that a log was associated with the resource at that specific time.
The colors of the events indicate their severity and log type. Hover your mouse pointer over an event to see its details.

![User guide timeline events](/docs/en/images/guide-timelines-events.png)

Clicking on a timeline's name or any element within it will select that timeline. The log view and history view on the right side of the timeline diagram will then display data corresponding to the selected timeline.

![User guide timeline selection](/docs/en/images/guide-timeline-selection.png)

### Logs pane (Log view)

The **Logs** pane automatically shows only the logs related to the selected timeline.

![User guide log-view](/docs/en/images/guide-log-view.png)

### History view

The history view shows the modification history of the selected timeline.

![User guide history-view](/docs/en/images/guide-history-view.png)

### Filtering features

The toolbar above the timeline provides chip-based filtering controls:

- **Time range**: Narrow displayed timelines and logs to a specific start and end time.
- **Add filter**: Add include or exclude timeline filters by timeline type using selection or regular expressions.
- **Min Severity**: Show only logs at or above the selected severity level.
- **Search in log body...**: Filter logs by keywords or patterns in the log body.
- **UTC+**: Adjust the displayed timezone offset in hours.
- **Switch to advanced filter mode** (search-gear icon on the left): Write Common Expression Language (CEL) expressions directly for timeline inclusion, timeline exclusion, and log filtering.

For details, see [Filtering](./04-filtering.md).

![User guide filtering](/docs/en/images/guide-filtering.png)

### Graph view

The **Graph** pane (opened via **View** -> **Open graph view**, or via **Topology view layout** with `Ctrl+3` / `Cmd+3`) provides a visual representation of the relationships between Kubernetes resources at a specific point in time.

![User guide topology-view](/docs/en/images/guide-topology-view.png)

### Additional views and layouts

- **Layout presets**: Switch between **Default layout** (`Ctrl+1` / `Cmd+1`), **State view layout** (`Ctrl+2` / `Cmd+2`), and **Topology view layout** (`Ctrl+3` / `Cmd+3`) from the **View** menu.
- **Diff view**: Open a standalone revision diff tab (`/session/:sessionId/diff`) from the History pane's diff toolbar.
- **Mask view**: Open via **File** -> **Mask & Export .khi...** (or **View** -> **Open mask view**) to redact strings in a `.khi` file and export a masked copy.
- **Task Graph Diagnostics**: Inspect the resolved task DAG at `/debug/task-graph` (linked from the New inspection dialog's **Task graph** card).

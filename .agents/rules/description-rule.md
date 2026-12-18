---
trigger: glob
globs:
  - pkg/task/**/*.go
  - pkg/model/khifile/v6/style/**/*.go
---

# KHI Description Standards

When developing or modifying task, inspection, or style definitions in the KHI project, you **must** adhere to the following standards for `description` fields and labels.

## 1. RevisionState

When registering a `RevisionState`, both `label` and `description` must be provided according to their display context:

### Label

- **Display Context**: Rendered as a concise legend item in the UI.
- **Style**: Short phrase expressing the status clearly (e.g., `Processing operation`, `Component is running`).

### Description

- **Display Context**: Rendered as a tooltip providing deeper context.
- **Style**: Complete sentence or detailed markdown text (starting with a capital letter and ending with a period). If the description spans multiple lines, use Go raw string literals (``` ` ```) to format multiline text clearly.
- **Format**: `The [resource/component] [is/has] [state description].`
- **Example**:

  ```go
  `The condition is set to **True**.

  **Note**: **True** does not always indicate a healthy state (e.g., Ready=True is healthy, but DiskPressure=True is unhealthy).`
  ```

## 2. TimelineType Descriptions

- **Grammar Style**: Noun phrase (starting with a capital letter and ending **without** a period).
- **Role and Format**:
  - **Grouping Timelines**: If the element purely groups child timelines hierarchically.
    - **Format**: `Grouping timeline for [category/resource types]`
    - **Example**: `"Grouping timeline for GKE nodepools"`
  - **Entity Representation Timelines**: If the timeline represents an abstract or standalone entity as a whole.
    - **Format**: `Timeline representing [a/an entity]`
    - **Example**: `"Timeline representing a Multi-Cloud cluster"`
  - **Lifecycle, State Transitions & Field History Timelines**: If the timeline tracks specific state changes, life cycles, or log events of an entity.
    - **Format**: Directly describe the tracked states or events (e.g., `Lifecycle states and logs of...`, `Phase transitions of...`).
    - **Examples**:

      ```go
      "Lifecycle states and logs of the container"
      "Phase transitions of the pod (from .status.phase)"
      ```

- **Intent**: Clearly state the role and entity the timeline represents. Avoid using the word `Container` to describe grouping elements, as it can be confused with Kubernetes containers.

## 3. FeatureTask Title and Description

Keep user-facing feature metadata cleanly separated across `Title`, `Description`, `Labels`, and `Notes` so caveats are never duplicated. Both the Step 2 feature selector UI and the MCP `inspection_features.md.tmpl` table surface `Cost` and `Notes` alongside `Description`.

### Feature Title

- **Style**: Title Case, **without** a trailing period, targeting 2–5 words (ideally `<= 35` characters).
- **Format**: `[Product or Scope] [Subject] [Kind]`, where `Kind` is `Audit Logs`, `Logs`, or `Snapshots`.
- **Self-Contained**: Always keep the product or scope prefix because titles also appear outside grouped headers (for example, in the selected-features popover, under `By source` / `By cost`, and in MCP output).
- **Naming**: Use `Managed Airflow` (avoid legacy `Cloud Composer`; formally Managed Service for Apache Airflow), `Compute Engine`, and `GDCV` (avoid legacy `Anthos`). Do not embed status or category markers in brackets (use an axis or note instead) or redundant `OSS` prefixes when the inspection type already distinguishes the environment. Only add a parenthetical qualifier when disambiguating an identical title.

### Feature Description

- **Grammar Style**: Front-loaded, concrete **noun phrase** describing what data the feature contains and which resources it covers, starting with a capital letter and ending **with** a period.
- **Format Constraints**: Single-line plain text (no leading/trailing whitespace, no newlines, no Markdown syntax, and no raw internal constant names). Prefer Go double-quoted string literals (`"`), using raw strings only when the text contains `"`.
- **Length**: Prefer 1 sentence (50–130 characters). Use a second sentence (at most 200 characters total) only for conditional timeline additions (such as optional fields or cross-feature enrichment).
- **Avoid**:
  - Repetitive boilerplate such as `Gather ... to visualize ... on timelines.` and repeating the title verbatim.
  - Vague words (`associated`), heavy nominalizations (`the provisioning of`), unnatural plurals (`behaviors`, `histories`), and internal implementation terms (`Parser`, `timeline mapping`).
  - `Note:` suffixes, volume warnings, opt-in prerequisites, or secondary API notices (place those in `cost` label tooltips or `Notes`).
- **Examples**:

  ```go
  "API requests, errors, and resource changes (such as create, update, and delete) for each cluster resource."
  "Application stdout and stderr output from containers, shown per Pod."
  "Snapshot of existing Kubernetes and GKE resources at the inspection start time, so unchanged resources still appear."
  ```

### Terminology

- Write `kubelet` and `containerd` in lowercase (do not list `Docker`); never start a sentence with a lowercase identifier.
- Spell out `Kubernetes` (not `K8s`) and `HTTP and HTTPS` (not `HTTP(S)`).
- Capitalize Kubernetes resource kinds (`Pod`, `Node`, `Service`, `Namespace`, `NetworkPolicy`).
- Use `and` (not `&`) inside prose and descriptions, and `such as` for examples (at most 3 items).

## 4. InspectionType Descriptions

- **Grammar Style**: Imperative verb phrase (starting with `Gather and parse`, etc., and ending with a period).
- **Format**: `Gather and parse [product] logs ([supported log types]) to visualize [overall operations] on timelines.`
- **Example**:

  ```go
  "Gather and parse Google Kubernetes Engine (GKE) cluster logs (Kubernetes audit, event, node, container, GCE audit, Network, and Cluster Autoscaler logs) to visualize cluster operations on timelines."
  ```

- **Intent**: Describe the full scope of gathered log sources and the primary visualization goal of the inspection.

## 5. FeatureAxis, FeatureLabel, and FeatureNote

### FeatureAxis and FeatureAxisValue

- **`FeatureAxis.Label`**: `By [singular noun]` in sentence case without a trailing period (for example, `By domain`, `By source`, `By cost`).
- **`FeatureAxisValue.Value`**: Proper noun or Title Case without a trailing period (1–3 words).
- **`FeatureAxisValue.Description`**: Short sentence-case noun phrase (15–60 characters), single-line, **without** a trailing period. Use `and` instead of `&`, and put brief guidance in parentheses instead of comma splices. **Never** include an em-dash (`—`), because the UI automatically prefixes group-header descriptions with `—`.
  - Good: `"Low volume and fast (safe to leave on)"`

### FeatureLabel.Tooltip

- **Scope**: For `cost` (`Medium` / `Heavy`), explain only volume or fetch-time drivers, default exclusions, and how to narrow the query in Step 3. Do not repeat secondary sources or opt-in requirements covered by `Notes`.
- **Style**: 1–3 short plain-text sentences (at most 180 characters), single-line, separated by periods (no semicolons or em-dashes), ending with a period. Do not repeat `axis: value` or `(Click to filter)`, which the UI adds automatically.
- **Template**:
  1. Driver: `Volume grows with ...`, `Can be very large ...`, `Volume depends on ...`, or `Fetch time grows with ...`.
  2. Default exclusion (if any): `Excludes ... by default.`
  3. Filtering: `Filter by "<exact Step 3 form label>" in Step 3.` (or `Cannot be filtered in Step 3. Use a short time range.` when no filter exists).
- **Accuracy**: Always verify quoted filter names and default exclusions against the package's `DefineSetForm` / `DefineTextForm` and `query.go` implementation before writing a tooltip.

### FeatureNote

- **`Label`**: Short sentence-case phrase (2–4 words, `<= 24` characters), single-line, without a trailing period. Reuse shared helpers/icons for recurring concepts (for example, `gcpcommon.NewOptInLogNote` for `Opt-in log` / `tune`, and `Also uses CAI` / `layers`). Do not add notes that only duplicate a `cost` tooltip.
- **`Tooltip`**: 1–2 standalone single-line sentences (`<= 130` characters), starting with a third-person singular verb (`Requires ... to be enabled ...`, `Queries ...`), ending with a period. Avoid `Please` and `may` for possibility.

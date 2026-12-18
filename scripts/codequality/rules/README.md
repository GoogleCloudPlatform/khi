# Declarative Gemini Decisions Rules

This directory (`scripts/codequality/rules/`) stores declarative YAML rules evaluated by `scripts/codequality` via the Gemini Decisions API (`gemini-decision-2`).

Adding a new semantic check requires **no Go code changes**: create a `*.yaml` file in this directory and run `go test ./scripts/codequality/internal/decisioncheck/...` to validate its schema and templates offline.

## Built-in Rules

- **`go_code_quality.yaml`**: Verifies comment-to-logic alignment, accurate naming, and (via diff hunks) absence of excessive `nil` (including receiver), empty-string, empty-collection, or `panic` guards and unrequested limits that reject, fail, truncate, or drop valid data on modified Go production files (loading `.agents/rules/explicit-limits-rule.md` via `reference_files` for approved standing exceptions).
- **`go_refactor_safety.yaml`**: Verifies via diff hunks that modified Go production functions do not silently alter lock ordering, lock scope, or documented concurrency/error invariants.
- **`go_test_quality.yaml`**: Verifies preceding test-case explanation comments and logic alignment, linear Arrange-Act-Assert structure, callback testing practices (recording inside callbacks and asserting outside), whole-struct `want` and `cmp.Diff`/scalar assertion conventions, inline-first assertions (flagging newly added trivial `assert*` helpers via diff hunks), clear naming, and independent expectations without mirror tests or logic-free static declaration copies on modified Go `*_test.go` files.
- **`ts_code_quality.yaml`**: Verifies TSDoc and inline comment-to-logic alignment and clear, accurate function/method/parameter/variable naming on modified TypeScript production files (`web/src/**/*.ts`).
- **`ts_test_quality.yaml`**: Verifies preceding spec explanation comments and logic alignment, linear Arrange-Act-Assert structure, callback and subscription testing practices (recording inside callbacks/`.subscribe(...)` and asserting outside), clear naming, and independent expectations without mirror tests or logic-free static declaration copies on modified TypeScript `*.spec.ts` files.

## Running Rules Locally

Configure one of the following backends in `~/.config/khi/codequality.mk` (ignored in CI environments) or via environment variables / `--decisions-*` flags. When multiple backends are configured, the first match wins:

1. **Command adapter (stdio JSON)**: `CODEQUALITY_DECISIONS_COMMAND=/path/to/decisions-adapter` (pipes `DecisionRequest` JSON to `stdin` and decodes `DecisionResponse` JSON from `stdout`).
2. **Gemini API key**: `CODEQUALITY_DECISIONS_API_KEY=<api-key>` (or `GEMINI_API_KEY` / `GOOGLE_API_KEY`).
3. **Vertex AI (ADC)**: `CODEQUALITY_DECISIONS_PROJECT=<gcp-project-id>` (targets `https://aiplatform.googleapis.com/v1/projects/<project>/locations/global/decisions` using `cloud-platform` ADC; sends `x-goog-user-project` only for `authorized_user` credentials so service accounts and workload identity need only `roles/aiplatform.user`).
4. **Custom HTTP endpoint**: `CODEQUALITY_DECISIONS_ENDPOINT=http://127.0.0.1:8080/v1beta/decisions` (also usable alongside an API key or `CODEQUALITY_DECISIONS_PROJECT` to target regional endpoints such as `us`/`eu`; auth headers are omitted when targeting a non-default endpoint without credentials or a project).

- **Model override (optional)**: `CODEQUALITY_DECISIONS_MODEL=<model-id>` (defaults to `gemini-decision-2`).

Responses flagged with `prompt_feedback.block_reason` return an error and are not written to the local cache. In pull request CI, Cloud Build (`github-codequality`) runs Decisions via Vertex AI (`CODEQUALITY_DECISIONS_PROJECT`) using the base branch as `--trusted-root` and `--decisions-continue-on-error`, embedding the report in the sticky PR comment envelope.

Then run:

```bash
# Run all enabled Gemini Decisions rules on current VCS diff
CODEQUALITY_DECISIONS=true make qa-fast-advisory

# Run a single rule on current VCS diff
go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_test_quality
```

Responses are cached in `~/.cache/khi/decisions/decisions_v1.db` keyed by the SHA-256 hash of the model, shared input, and rendered question JSON. Editing a rule YAML file or any target/reference file automatically invalidates stale cache entries.

## YAML Rule Schema

### 1. Top-Level Metadata

- `id` (required): Unique `snake_case` identifier.
- `name` (required): Short human-readable title.
- `description`: Summary of the invariant checked by the rule.
- `enabled`: `true` (default) or `false`.
- `enforcement`: `advisory` (default; reports warnings) or `blocking` (exits with code `1`).

### 2. `target` (Bundle Grouping)

Each resolved target bundle is sent once as shared `input` in a single Gemini Decisions API call:

- `kind` (required):
  - `go_logical_package`: Groups a Go package root together with its `impl/` and `internal/` subdirectories.
  - `changed_file`: Evaluates each matching modified file as an individual bundle (works for Go, TypeScript, Protobuf, Markdown, HTML, and config files).
- `include` / `exclude`: Slash-separated path globs supporting `*`, `?`, and `**` (`*.go` matches direct children only; `**/*_test.go` matches any depth).
- `require_files`: Relative files that must exist in a package directory for the rule to apply (for example `["README.md"]`).

### 3. `context` (Shared Input Assembly)

- `include_files` / `exclude_files`: Target-relative globs controlling which files are included in a `go_logical_package` bundle.
- `include_companion_go`: When `true` on `changed_file` targets ending in `_test.go`, automatically prepends the sibling `<base>.go` file if present.
- `include_companion_ts`: When `true` on `changed_file` targets ending in `.spec.ts`, automatically prepends the sibling `<base>.ts` file if present.
- `reference_files`: Repository-relative Markdown/doc files (such as `.agents/rules/description-rule.md`) prepended to the shared input from the trusted repository root.
- `include_diff`: Appends unified VCS diff hunks for the target when `true`.
- `line_numbers`: Prefixes file lines with 1-based line numbers (`true` by default).
- `include_go_ast_summary`: Appends a compact Go AST declaration and struct-field index when `true`.

### 4. `questions` and Outcome-Specific `fix_hint`

Each question supports `for_each` expansion and Go `text/template` variables:

| `for_each` Extractor | Expanded Scope | Template Variables |
| :--- | :--- | :--- |
| `bundle` (or omitted) | 1 question per bundle | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `markdown_sections` | Each substantive Markdown heading section | `.Target`, `.File`, `.Heading`, `.Line`, `.StartLine`, `.EndLine` |
| `go_substantive_units` | `Module.Tasks` entries or Go source-file subsystems | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind` |
| `changed_go_decls` | Top-level production Go declarations overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_go_funcs` | Production Go functions and methods overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_go_test_funcs` | Go unit test functions (`Test*`) overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_go_test_cases` | Table-driven test cases and standalone `Test*` functions overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_ts_decls` | Production TypeScript declarations (classes, interfaces, enums, types, functions, and methods) overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_ts_funcs` | Production TypeScript functions and class methods overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |
| `changed_ts_specs` | Jasmine spec blocks (`it`, `fit`, `xit`) in `*.spec.ts` files overlapping the VCS diff | `.Target`, `.File`, `.Line`, `.StartLine`, `.EndLine`, `.Name`, `.Kind`, `.Doc` |

TypeScript extractors (`changed_ts_decls`, `changed_ts_funcs`, `changed_ts_specs`) parse ASTs via the Node.js TypeScript Compiler API (`web/node_modules/typescript`).

Supported `type` primitives and required `fix_hint` placement:

1. **`noul` (Yes/No)**:
   - Optional `criteria.true_description` and `criteria.false_description`.
   - Requires question-level `fix_hint` and `pass: { expect: true|false, min_probability: 0.50 }`.
2. **`choice` (Multiple Choice, 2..255 options)**:
   - `options` map where each key defines `description` and (for every non-passing option) an outcome-specific `fix_hint` explaining how to resolve that specific failure mode.
   - Requires `pass: { expected_choice: <key>, min_probability: 0.50 }` (or `allowed_choices`).
3. **`score` (Rubric Rating, 2..255 ordered levels)**:
   - `levels` list (`0..N-1`) where each failing level defines `description` and `fix_hint`.
   - Requires `pass: { min_score: <float> }` (and/or `max_score`).

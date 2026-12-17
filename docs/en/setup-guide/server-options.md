Language: English | [日本語](/docs/ja/setup-guide/server-options.md)

# Server Options & Container Variants

This guide covers container image variants and common server-mode options for Kubernetes History Inspector (KHI).

## Container Variants

| Image Tag | Description |
| --- | --- |
| `gcr.io/kubernetes-history-inspector/release:latest` | Default image (built from the `default` target in [Dockerfile](../../../Dockerfile)). Bundles Chromium and Unicode/CJK fallback fonts for MCP timeline image rendering (`render_timelines`). |
| `gcr.io/kubernetes-history-inspector/release:latest-slim` | Smaller image (built from the `slim` target in [Dockerfile](../../../Dockerfile)). Sets `KHI_MCP_DISABLE_RENDERER=true` and omits Chromium and the `render_timelines` MCP tool. |

## Running a Native Binary Without Chrome

By default, server mode launches headless Chrome/Chromium at startup and exits if it cannot be started. Pass `--mcp-disable-renderer` (or set `KHI_MCP_DISABLE_RENDERER=true`) to start without Chrome and omit the `render_timelines` MCP tool.

## Host Header Validation

KHI validates incoming HTTP `Host` headers and allows only loopback hosts (`localhost` and loopback IPs) and the configured listen host by default, returning HTTP `403` (`Forbidden: host not allowed`) for other hosts.

When accessing KHI through a reverse proxy or custom hostname, set `--allowed-hosts` (or `KHI_ALLOWED_HOSTS`) to a comma-separated list of host patterns (for example, `khi.example.com,*.proxy.example.com`), or `*` to allow all syntactically valid hosts.

## MCP Server & Agent Skill

In server mode (when `--job-mode` is not set), KHI exposes a built-in Model Context Protocol (MCP) server:

- Streamable HTTP: `/mcp`
- SSE: `/mcp/sse`

A bundled extension manifest and investigation skill are provided under [`plugins/khi/`](../../../plugins/khi/) (see [`SKILL.md`](../../../plugins/khi/skills/khi-investigation/SKILL.md)).

## Google Drive Remote Storage

Pass `--google-drive-folder-id` (with optional `--google-drive-read-only` and `--google-drive-display-name`) in server mode to browse, import, and save `.khi` files inside a specific Google Drive folder. See the [Google Cloud Permissions & Configuration Guide](./google-cloud-permissions.md) for authentication and flag details.

## Full Flag Reference

For all server-mode flags and defaults, see [pkg/parameters/server.go](../../../pkg/parameters/server.go) and [pkg/parameters/remote_storage.go](../../../pkg/parameters/remote_storage.go).

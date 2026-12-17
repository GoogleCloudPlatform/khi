Language: [English](/docs/en/setup-guide/server-options.md) | 日本語

# サーバオプションとコンテナイメージガイド

このガイドでは、Kubernetes History Inspector (KHI) のコンテナイメージの種類と、サーバモードでよく使うオプションを説明します。

## コンテナイメージの種類

| イメージタグ | 説明 |
| --- | --- |
| `gcr.io/kubernetes-history-inspector/release:latest` | 既定イメージ（[Dockerfile](../../../Dockerfile) の `default` ターゲット）。MCP のタイムライン画像レンダリング（`render_timelines`）用に Chromium と Unicode/CJK フォールバックフォントを同梱しています。 |
| `gcr.io/kubernetes-history-inspector/release:latest-slim` | 軽量イメージ（[Dockerfile](../../../Dockerfile) の `slim` ターゲット）。`KHI_MCP_DISABLE_RENDERER=true` が設定されており、Chromium と `render_timelines` MCP ツールを省略します。 |

## Chrome 不在環境でのネイティブバイナリ起動

既定のサーバモードでは起動時にヘッドレス Chrome / Chromium を起動するため、起動できない環境では終了します。`--mcp-disable-renderer`（または `KHI_MCP_DISABLE_RENDERER=true`）を指定すると Chrome なしで起動し、`render_timelines` MCP ツールが省略されます。

## Host ヘッダ検証

KHI は受信 HTTP リクエストの `Host` ヘッダを検証し、既定ではループバックホスト（`localhost` およびループバック IP）と設定されたリッスンホストのみを許可します。それ以外は HTTP `403`（`Forbidden: host not allowed`）を返します。

リバースプロキシや独自ホスト名経由でアクセスする場合は、`--allowed-hosts`（または `KHI_ALLOWED_HOSTS`）にカンマ区切りのホストパターン（例: `khi.example.com,*.proxy.example.com`）、または構文上有効なすべてのホストを許可する `*` を指定してください。

## MCP サーバとエージェントスキル

サーバモード（`--job-mode` 未指定時）では、組み込みの Model Context Protocol (MCP) サーバが公開されます。

- Streamable HTTP: `/mcp`
- SSE: `/mcp/sse`

同梱の拡張マニフェストと調査用スキルは [`plugins/khi/`](../../../plugins/khi/) にあります（[`SKILL.md`](../../../plugins/khi/skills/khi-investigation/SKILL.md) を参照）。

## Google Drive リモートストレージ

サーバモードで `--google-drive-folder-id`（任意で `--google-drive-read-only`、`--google-drive-display-name`）を指定すると、特定の Google Drive フォルダ配下で `.khi` ファイルの参照・インポート・保存ができます。認証やフラグの詳細は [Google Cloud 権限設定および認証・監査ログガイド](./google-cloud-permissions.md) を参照してください。

## フラグ一覧

サーバモードのすべてのフラグと既定値については、[pkg/parameters/server.go](../../../pkg/parameters/server.go) および [pkg/parameters/remote_storage.go](../../../pkg/parameters/remote_storage.go) を参照してください。

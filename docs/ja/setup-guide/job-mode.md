# Job モードガイド（CI/CD・自動化向け）

KHI には、Web サーバを起動せずに指定したログの分析・可視化処理を行い、指定パスへ `.khi` ファイルを出力する **Job モード** が用意されています。

Job モードを使用すると、アラート通知時や CI/CD パイプライン（デプロイ時・テスト時等）のトリガーに合わせて自動的に `.khi` ファイルを生成・保存できます。生成された `.khi` ファイルは、後から KHI Web UI にアップロードしてインタラクティブに分析できます。

## Job モードのコマンドを取得する方法

KHI Web UI の **New inspection** ダイアログでパラメータを入力すると、右側ペインの **Run as job command** カード（**Query** の下、**Task graph** の上）に同等の設定で実行できる Job モードの CLI コマンドが表示されます。スタート画面の **Or start from a job command** から既存のコマンドを貼り付けてウィザードを開くこともできます。

![Job Mode in KHI UI](../../images/job-mode.png)

> [!NOTE]
> UI 上に表示されるコマンド例ではバイナリ直実行（`./khi ...` 等）の形式となっています。
> ネイティブバイナリを直接実行する場合は、`--data-destination-folder`（既定: `./data`）と `--job-export-destination` の親ディレクトリを事前に作成してください（KHI はこれらを自動作成しません）。KHI はまず `--data-destination-folder` 内に `inspection-1.khi` を書き出してから `--job-export-destination` へコピーします（`inspection-1.khi` は自動削除されません）。公式 Docker イメージはエントリポイントで `--temporary-folder=/` と `--data-destination-folder=/` を指定しているため、`./data` 不在エラーは発生しません。

## Docker コンテナでの実行例

出力先ディレクトリをコンテナにマウント（例: `-v $(pwd):/output`）して実行します。Cloud Shell など Google Cloud のメタデータサーバがない環境で実行する場合は、アプリケーションのデフォルト認証情報（ADC）ファイルをマウントするか、`GOOGLE_APPLICATION_CREDENTIALS` を指定してください。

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

`--job-inspection-values` のキーには KHI の完全なフォームタスク ID を指定します（例: クエリ期間用の `cloud.google.com/common/input-end-time` や `cloud.google.com/common/input-duration`）。選択したインスペクション種別・機能に対する正確なキー名や既定値を得るには、Web UI で生成されたコマンドをコピーしてください。`--job-export-destination` にサブディレクトリ（例: `/output/subdir/result.khi`）を指定する場合は、あらかじめ親ディレクトリを作成しておく必要があります。

> [!IMPORTANT]
> **入力ファイルパスの置き換えとマウントについて**
>
> ログファイルのアップロード等、パラメータにローカルファイルが含まれる場合、生成されるコマンドの `--job-inspection-values` 内には `"path/to/file"` というプレースホルダーが出力されます。
> Docker コンテナで実行する際は、この `"path/to/file"` を実際の入力ファイルのパス（コンテナ内にマウントしたパス）へ置き換える必要があります。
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

## パラメータ詳細

- `--job-inspection-features`: カンマ区切りの機能 ID（Web UI で生成されたコマンドを参照）を指定するか、選択したインスペクション種別で利用可能なすべての機能を有効にする `"ALL"`（大文字・小文字を区別しません）を指定します。
- よく併用されるフラグ: `--data-destination-folder`、`--temporary-folder`（中間ファイルや一時ファイルの出力先分離）、`--quota-project-id`（Google Cloud API 呼び出し時のクォータプロジェクト指定）。

すべてのフラグの定義と仕様については [pkg/parameters/job.go](../../../pkg/parameters/job.go)、[pkg/parameters/common.go](../../../pkg/parameters/common.go)、[pkg/parameters/auth.go](../../../pkg/parameters/auth.go) を参照してください。

Language: [English](/docs/en/setup-guide/google-cloud-permissions.md) | 日本語

# Google Cloud 権限設定および認証・監査ログガイド

Kubernetes History Inspector (KHI) は、Google Cloud Logging から Kubernetes 監査ログを取得します。GKE クラスタや Google Cloud 環境に対するインスペクション（解析）を実行するには、KHI を実行するアカウントに適切な IAM 権限と監査ログの設定が必要です。

## IAM 権限設定

### 必須・推奨権限

KHI が Cloud Logging をクエリし、New Inspection ダイアログでの入力補完候補を取得するために以下の権限が必要です。

* **必須権限**:
  * `logging.logEntries.list` - Cloud Logging からログエントリを取得するために使用します。
* **推奨権限**:
  * `monitoring.timeSeries.list` - New Inspection ダイアログでのクラスタ名等の自動補完候補の取得と、実行前の推定ログ件数の算出に使用します。
  * `container.clusters.list` - **Managed Airflow**（Cloud Composer）向け機能利用時のクラスタメタデータ取得に使用します。
  * `compute.regions.list` - `Location` 欄での Compute Engine リージョン補完候補の取得に使用します。
  * `cloudasset.assets.listResource` - インスペクション開始時刻時点で存在していた GKE クラスタや NodePool、Kubernetes リソース（検査実行時までに削除されたものを含む）の初期スナップショットを Cloud Asset Inventory から取得するために使用します。
  * `logging.views.access` - 特定の Cloud Logging ログビューをクエリする際に使用します。
  * `serviceusage.services.use` - `--quota-project-id` で別プロジェクトを指定する場合など、クォータプロジェクト側での API 利用チェックに必要です。

### おすすめの IAM ロール

個別に権限を設定する代わりに、利用する機能に応じて以下の標準 IAM ロールを付与できます。

| IAM ロール | ロール ID | 目的 |
| --- | --- | --- |
| **ログ閲覧者 (Logs Viewer)** | `roles/logging.viewer` | Cloud Logging の標準的なログのクエリを許可します。 |
| **プライベート ログ閲覧者 (Private Logs Viewer)** | `roles/logging.privateLogViewer` | センシティブなデータを含む監査ログのクエリを許可します。（完全な監査ログアクセスのため推奨） |
| **ログビュー閲覧者 (Logs View Accessor)** | `roles/logging.viewAccessor` | 特定の Cloud Logging ログビューへのアクセス（`logging.views.access`）を許可します。 |
| **モニタリング閲覧者 (Monitoring Viewer)** | `roles/monitoring.viewer` | 自動補完や実行前ログ量推定のためのモニタリング時系列データの読み取りを許可します。 |
| **Kubernetes Engine 閲覧者 (Kubernetes Engine Viewer)** | `roles/container.viewer` | クラスタメタデータの一覧取得（Managed Airflow のクラスタ探索等）を許可します。 |
| **Compute 閲覧者 (Compute Viewer)** | `roles/compute.viewer` | `Location` 補完のための Compute Engine リージョン一覧取得を許可します。 |
| **Cloud Asset Viewer** | `roles/cloudasset.viewer` | Cloud Asset Inventory から既存リソースの補助的な初期スナップショットを取得することを許可します。 |
| **Service Usage コンシューマー** | `roles/serviceusage.serviceUsageConsumer` | プロジェクトをクォータ／課金プロジェクトとして利用すること（`serviceusage.services.use`）を許可します。 |

### Cloud Asset Inventory による既存リソース状態の補完について

KHI は Cloud Asset Inventory (CAI) を利用して、インスペクション対象期間より前に作成されていた Kubernetes リソースや GKE クラスタ・NodePool の初期状態を復元できます。新規インスペクション作成ウィザードの **Select what you want to query** では **Cloud Asset Inventory Resource Snapshots** が既定でオンになっており、インスペクションごとにオフへ切り替えられます。

> [!NOTE]
> **Cloud Asset Inventory はあくまで補助的なデータソースです。**
> KHI における主たる信頼情報源は、すべての API リクエストを正確なタイムスタンプとともにリアルタイム記録する Cloud Logging の監査ログです。一方、Cloud Asset Inventory は非同期のスナップショットを記録する仕組みであるため、短命なリソースや短時間の連続した状態変化が記録されない場合や、タイムスタンプにわずかな遅延が生じる場合があり、監査ログほどの厳密な信頼性はありません。
>
> KHI はインスペクション開始時点のベースライン状態を補う目的でのみ `ListAssets` で Cloud Asset Inventory を利用します。API 呼び出し前に 35 日間の保持期間を事前判定するのではなく、`ListAssets` がエラーを返した場合（保持期間外の開始時刻や `roles/cloudasset.viewer` 権限不足など）に警告ログを出力し、監査ログのみを用いてインスペクションを継続します。

---

## 認証方法

KHI は Google Cloud への API リクエストの認証に Application Default Credentials (ADC) を使用します。

### 1. Cloud Shell で実行する場合（設定不要）

Google Cloud Shell 上で KHI を実行する場合、Cloud Shell のメタデータ サービスが自動的に使用されます。認証情報ファイルの追加マウントは不要です。

```bash
docker run -p 127.0.0.1:8080:8080 gcr.io/kubernetes-history-inspector/release:latest
```

### 2. ローカル環境で実行する場合（gcloud ADC）

ローカルマシン（Linux, macOS, Windows）上で KHI を実行する場合、`gcloud` コマンドで ADC を生成し、そのファイルをコンテナ内にマウントします。

1. アプリケーションデフォルト認証情報を生成します:

   ```bash
   gcloud auth application-default login
   ```

2. 認証情報ファイルをマウントして KHI コンテナを実行します:

   **Linux / macOS / WSL 環境:**

   ```bash
   docker run \
     -p 127.0.0.1:8080:8080 \
     -v ~/.config/gcloud/application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro \
     gcr.io/kubernetes-history-inspector/release:latest
   ```

   **Windows PowerShell 環境:**

   ```bash
   docker run `
     -p 127.0.0.1:8080:8080 `
     -v $env:APPDATA\gcloud\application_default_credentials.json:/root/.config/gcloud/application_default_credentials.json:ro `
     gcr.io/kubernetes-history-inspector/release:latest
   ```

### 3. サービスアカウントキーを使用する場合

Compute Engine 仮想マシン等の環境や専用サービスアカウントで使用する場合は、アタッチされたサービスアカウントに上記権限を付与するか、キーファイルをマウントして `GOOGLE_APPLICATION_CREDENTIALS` を設定します:

```bash
docker run \
  -p 127.0.0.1:8080:8080 \
  -e GOOGLE_APPLICATION_CREDENTIALS=/tmp/sa-key.json \
  -v /path/to/sa-key.json:/tmp/sa-key.json:ro \
  gcr.io/kubernetes-history-inspector/release:latest
```

### 4. サービスアカウントのなりすまし（Impersonation）

サービスアカウントになりすまして実行する場合:

```bash
gcloud auth application-default login --impersonate-service-account=<SERVICE_ACCOUNT_EMAIL>
```

### 5. OAuth 2.0・プロジェクト関連フラグ・Google Drive リモートストレージ

* **OAuth 2.0**: `--oauth-client-id`（`KHI_OAUTH_CLIENT_ID`）、`--oauth-client-secret`（`KHI_OAUTH_CLIENT_SECRET`）、`--oauth-redirect-uri` を指定すると OAuth 2.0 でアクセストークンを取得できます（任意: `--oauth-redirect-target-serving-path`（既定 `/oauth/callback`）、`--oauth-state-suffix`）。
* **プロジェクト関連フラグ**:
  * `--quota-project-id`: Google Cloud API リクエストのクォータプロジェクトとして別プロジェクトを指定します（指定先プロジェクトで `serviceusage.services.use` が必要です）。
  * `--fixed-project-id`（`KHI_FIXED_PROJECT_ID`）: 新規インスペクション作成フォームのプロジェクト ID を事前入力して編集不可にします。
* **Google Drive リモートストレージ**（任意・サーバモードのみ）:
  * `--google-drive-folder-id`（`KHI_GOOGLE_DRIVE_FOLDER_ID`）: 組み込みの Google Drive プロバイダを有効化し、`.khi` ファイルの一覧取得・インポート・保存を指定フォルダ配下に限定します（`root`、`appDataFolder`、`appData` などの予約エイリアスは指定できません）。
  * `--google-drive-read-only`（`KHI_GOOGLE_DRIVE_READ_ONLY`）: `.khi` の保存を無効化し、読み取り専用の Google Drive OAuth スコープを要求します。
  * `--google-drive-display-name`（`KHI_GOOGLE_DRIVE_DISPLAY_NAME`）: UI や MCP に表示されるプロバイダ名を変更します（既定: `Google Drive`）。
  * OAuth 2.0 有効時は必要な Drive OAuth スコープが自動で追加されます。それ以外の場合は実行時のアクセストークン上書き、または Drive スコープ付き ADC（および指定時は `--quota-project-id`）が使用されます。

---

## 監査ログ出力設定

### Kubernetes Engine API 監査ログ

* **デフォルト**: KHI はデフォルトの Google Cloud 監査ログ構成で問題なく動作します。
* **推奨設定**: Kubernetes Engine API の「データ書き込み (DATA_WRITE)」データアクセス監査ログの有効化。

> [!TIP]
> 「データ書き込み」監査ログを有効にすると、Pod や Node リソースの `.status` フィールドへのパッチリクエストが記録され、コンテナの状態遷移をより詳細に可視化できます。無効の場合でも KHI は Pod 削除ログから最終状態を推測できますが、削除前の状態変化の記録精度が向上します。

### 設定手順

1. Google Cloud コンソールの [監査ログページ](https://console.cloud.google.com/iam-admin/audit) に移動します。
2. データアクセス監査ログ構成テーブルの「サービス」列から **Kubernetes Engine API** を選択します。
3. 「ログタイプ」タブで **データ書き込み (Data write)** を選択します。
4. **保存** をクリックします。

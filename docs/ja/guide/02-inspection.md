# インスペクション

[< 前へ: 画面構成](./01-ui-overview.md) | [次へ: タイムラインビュー >](./03-timeline-view.md)

---

KHI を起動すると、最初にスタート画面が表示されます。この画面から新しいインスペクションを作成したり、保存済みの `.khi` ファイルを読み込んだりできます。

## スタート画面の構成

![スタート画面の構成](/docs/ja/images/startup-elements.png)

| 番号 | 要素名 | 説明 |
| :--- | :--- | :--- |
| **1** | **New Inspection** | Cloud Logging からのログ取得や、JSON Lines 形式の監査ログファイルなどを取り込んで新しいインスペクションを作成します。直下の **Or start from a job command** から、既存の Job モードコマンドを貼り付けて開始することもできます。 |
| **2** | **Open from local file** | 過去に KHI からエクスポート・保存した `.khi` ファイルを読み込んで開きます。リモートストレージ（Google Drive 等）が設定されている場合は **Open from &lt;プロバイダ名&gt;** ボタンも表示されます。 |
| **3** | **Available inspection data** | 処理中および処理完了済みのインスペクション一覧です。**Open** で可視化画面を開き、**Download** で `.khi` ファイルとして保存、**Save to &lt;プロバイダ名&gt;**（リモートストレージ有効時）で保存、実行中は **Cancel** で中断できます。右端のアイコンボタンから実行タスクグラフやメタデータを開けます。 |

## インスペクションの管理

### インスペクションのリネーム

インスペクションリスト内のタイトル部分をクリックすると、インスペクション名をその場で編集してリネームできます。

![インスペクションのリネーム](/docs/ja/images/startup-rename-inspection.png)

調査対象のクラスタ名やインシデント番号など、後から識別しやすい名前を付けて管理する際に役立ちます。

## 新規インスペクションの作成

KHI では、ログを収集して事前処理済みデータ（`.khi` ファイル）を作成する処理単位を「インスペクション」と呼びます。すでにエクスポート済みの `.khi` ファイルが存在する場合を除き、新規インスペクションを作成することが KHI でログを可視化する最初のステップとなります。

スタート画面の **New Inspection** ボタンをクリックすると、以下の 3 つのステップでインスペクションを設定・作成します。

### 1. Select the inspection target（調査対象の選択）

調査対象（Google Kubernetes Engine、Managed Airflow、OSS Kubernetes Log Files など）を選択します。

![クラスタタイプの選択](/docs/ja/images/startup-new-inspection-cluster.png)

### 2. Select what you want to query（取得するデータの選択）

選択した対象に応じて、利用可能なログソースや補助データソース（Cloud Asset Inventory スナップショットなど）がカード形式で表示されます。含めたいカードを選択し、**Next** をクリックします。

![取得ログの選択](/docs/ja/images/startup-new-inspection-log-types.png)

### 3. Input parameters（パラメータの入力）

選択した機能に応じて必要な入力項目（対象期間、Project ID、クラスタ名、Location、リソースの種類など）を入力します。

![パラメータ入力とフィルタプレビュー](/docs/ja/images/startup-new-inspection-parameters.png)

パラメータを入力すると、右側ペインの **Query** カードに生成される Cloud Logging フィルタ式と推定ログ件数がリアルタイムでプレビューされます。

> [!NOTE]
> **OSS Kubernetes Log Files** を選択した場合は、Cloud Logging のクエリパラメータを入力する代わりに、ローカルの JSON Lines 監査ログファイルのアップロード画面が表示されます。

### Job モード用コマンドとタスクグラフ

右側ペインの **Query** の下、**Task graph** の上にある **Run as job command** カードに、入力したパラメータと同等の処理を CLI から実行するための Job モードコマンドが表示されます。その下の **Task graph** カードからは **Open Task Graph Diagnostics** で解決済みのタスク実行グラフを確認できます。

CI/CD パイプラインや自動化スクリプト等で `.khi` ファイルを自動生成したい場合は、[Job モードガイド](../setup-guide/job-mode.md) を参照してください。

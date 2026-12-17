# ユーザーガイド

> [!NOTE]
> このドキュメントでは、KHI起動後の使用方法について説明します。KHIを起動していない場合は、[README](/README.ja.md) をご確認ください。章立ての詳しいガイドは [はじめに](./00-introduction.md) を参照してください。

## ログをクエリする

KHIを実行してページを開くと、ウェルカムページが表示されます。
**New Inspection** ボタンをクリックしてログをクエリするか、**Open from local file** ボタンから既存の `.khi` ファイルを開くことができます（**Or start from a job command** から既存の Job モードコマンドで開始することも可能です）。
クエリを開始すると、右側の **Available inspection data** にインスペクションが表示されます。

![User guide: start screen](/docs/ja/images/guide-start-screen.png)

ログをクエリするには、3つのステップでいくつかの情報を入力する必要があります。

1. **Select the inspection target**（調査対象を選択）
2. **Select what you want to query**（取得するデータを選択）
3. **Input parameters**（パラメータを入力）

![User guide: query logs](/docs/ja/images/guide-query.png)

クエリダイアログの `Run` ボタンをクリックすると、スタート画面にプログレスバーが表示されます。
クエリが完了したら、`Open` ボタンをクリックして結果を開くことができます。

## ビュー

クエリ完了後の結果を開くと、KHI のメインビューとしてカラフルな可視化画面が表示されます。
画面左側にはクラスタ内のリソースの全体の状況を把握するためのタイムラインビューが、
右側は各リソースの詳細情報が表示されます。タイムライン上でリソースを選択すると、そのリソースの詳細情報を確認できます。

![User guide timeline screens](/docs/ja/images/guide-timeline-screen.png)

### タイムラインビュー

図中のタイムラインは、階層順 (Kind > Namespace > リソース名 > サブリソース) に表示されます。
タイムラインを拡大または縮小するには、Shiftキーを押しながらマウスをスクロールします。KHIは、マウスポインタの位置にある時点を中心にビューを拡大縮小します。

![User guide timeline diagram](/docs/ja/images/guide-timeline-diagram.png)

タイムライン上のカラフルな帯は `リビジョン` と呼ばれます。リビジョンは、開始時刻（左端）から終了時刻（右端）まで、リソースが特定の状態にあったことを示します。
リビジョンにマウスポインタを合わせると、各色の意味を確認できます。

KHIは補足的なタイムラインをサブリソースであるかのように表示します。これを疑似サブリソースと呼びます。疑似サブリソースはKubernetesの実際​​のサブリソースではありませんが、可視性を高めるために、関連するリソースに紐づけて表示されます。これらの擬似サブリソースのタイムラインの色は、親リソースとの関係性によって異なる場合があります。
この関係は、左側のサブリソース名の横にあるカラフルなチップで示されます。

![User guide timeline revisions](/docs/ja/images/guide-timelines-revisions.png)

タイムライン上のダイヤ形の点は、 `イベント` と呼ばれます。これらはKubernetesのイベントではないことに注意してください。イベントは、該当時間に該当リソースに関連するログが存在していることを示します。
イベントの色は、重大度とログの種類を示します。イベントにマウスポインタを合わせると、詳細が表示されます。

![User guide timeline events](/docs/ja/images/guide-timelines-events.png)

タイムラインの名前またはその中の要素をクリックすると、該当タイムラインが選択されます。タイムラインビューの右側にあるログビューと履歴ビューには、選択したタイムラインに対応するデータが表示されます。

![User guide timeline selection](/docs/ja/images/guide-timeline-selection.png)

### Logs ペイン（ログビュー）

**Logs** ペインには、選択したタイムラインに関連するログのみ表示されます。

![User guide log-view](/docs/ja/images/guide-log-view.png)

### ヒストリービュー

ヒストリービューには、選択したタイムラインの変更履歴が表示されます。

![User guide history-view](/docs/ja/images/guide-history-view.png)

### フィルタリング

タイムライン上部のツールバーでは、チップ形式でフィルタを操作できます。

- **Time range**: 表示する開始・終了時刻の範囲を指定します。
- **Add filter**: タイムライン種別ごとに Include / Exclude（選択または正規表現）のフィルタを追加します。
- **Min Severity**: 指定した重要度以上のログのみを表示します。
- **Search in log body...**: ログ本文をキーワードやパターンで絞り込みます。
- **UTC+**: 表示するタイムゾーンのオフセット（時間）を調整します。
- **Switch to advanced filter mode**（左端の検索ギアアイコン）: タイムラインの抽出・除外やログフィルタに Common Expression Language (CEL) 式を直接入力できます。

詳細は [フィルタリング](./04-filtering.md) を参照してください。

![User guide filtering](/docs/ja/images/guide-filtering.png)

### Graph ビュー

**Graph** ペイン（**View** -> **Open graph view**、または `Ctrl+3` / `Cmd+3` の **Topology view layout** で表示）を使用すると、クラスタ内の Kubernetes リソース間の関係性を特定時点で視覚的に確認できます。

![User guide topology-view](/docs/ja/images/guide-topology-view.png)

### その他のビューとレイアウト

- **レイアウトプリセット**: **View** メニューから **Default layout**（`Ctrl+1` / `Cmd+1`）、**State view layout**（`Ctrl+2` / `Cmd+2`）、**Topology view layout**（`Ctrl+3` / `Cmd+3`）を切り替えられます。
- **Diff ビュー**: History ペインの差分ツールバーから独立したタブ（`/session/:sessionId/diff`）で差分を開けます。
- **Mask ビュー**: **File** -> **Mask & Export .khi...**（または **View** -> **Open mask view**）から `.khi` ファイル内の文字列をマスクしてエクスポートできます。
- **Task Graph Diagnostics**: `/debug/task-graph`（新規インスペクション作成ダイアログの **Task graph** カードからリンク）で解決済みのタスク DAG を確認できます。

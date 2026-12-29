# シーケンス図

主要な処理の流れです。用語は [glossary.md](glossary.md) を参照してください。

## 1. PC で集めて取り込む

```mermaid
sequenceDiagram
    participant U as 利用者
    participant C as autolog collect
    participant E as Chrome 拡張
    participant R as raw.db
    participant I as autolog import
    participant G as gkill

    Note over C: ログオン時に常駐開始
    U->>C: ウィンドウ操作・ロック解除など
    C->>R: 生ログを追記
    E->>C: POST /ingest (閲覧・再生)
    C->>R: 生ログを追記

    Note over I: 同期スクリプトまたは手動で実行
    I->>R: カーソル〜上限時刻を読む（低水位マークがあればそこまで遡る）
    I->>I: normalize で書き込み候補を作る
    I->>I: 書き込み履歴にある分を除く
    I->>G: POST /api/login
    G-->>I: session_id
    loop 書き込み候補ごと
        I->>G: add_timeis / add_urlog / add_kmemo
        G-->>I: 応答 (errors を必ず見る)
        I->>G: add_tag (収集元)
        I->>I: 書き込み履歴へ記録
    end
    I->>R: 持ち越し（開区間・通知の既読）を保存
    I->>R: 処理カーソルを進める（読んだ後の挿入を検査し、低水位マークを更新・削除）
```

## 2. Android で集めて取り込む

収集アプリから直接書き込む方法と、Termux の `autolog` で取り込む方法があります。

### アプリから書き込む

APK に同梱した `autolog` をアプリが実行します。生ログはアプリ専用領域で渡します。

```mermaid
sequenceDiagram
    participant A as 収集アプリ
    participant P as アプリ専用領域
    participant T as 同梱の autolog sync
    participant G as gkill

    Note over A: 設定した間隔ごと、または「今すぐ書き込む」
    A->>P: events/*.jsonl へ生ログを書き出す
    A->>T: 環境変数で接続先を渡して実行する
    T->>G: POST /api/login（1回だけ）
    T->>P: *.jsonl を読んで raw.db へ追記
    T->>G: 操作記録を書き込む（PC の import と同じ）
    loop 送っていないファイルごと
        T->>P: ledger.db へ「送信中」と記録
        T->>G: POST /api/upload_files
        G-->>T: 応答
        T->>P: 「送信済み」と記録
        T->>T: 端末のファイルを消す
    end
    T->>G: POST /api/upload_gpslog_files（変わった日だけ）
    T-->>A: 結果の JSON 1行
```

応答を受け取れなかったファイルは「送信中」のまま残ります。
次回、gkill に届いているかを確かめてから、送り直すか消すかを決めます。

### Termux で取り込む

収集アプリと `autolog` は別のアプリなので、共有ストレージ経由で受け渡します。

```mermaid
sequenceDiagram
    participant A as 収集アプリ
    participant S as /sdcard/gkill_autolog
    participant T as autolog (Termux)
    participant R as raw.db
    participant G as gkill (Termux)

    Note over A: フォアグラウンドサービスで常駐
    A->>A: アプリ利用・通知・Wi-Fi などを観測
    Note over A: 常駐サービスは1時間おき、WorkManager は15分おき
    A->>S: events/<端末>-<時刻>-<連番>.jsonl.tmp へ書く
    A->>S: .jsonl へ名前を変える

    Note over T: 取り込みスクリプトを実行
    T->>A: am broadcast .ExportReceiver（完了まで待つ）
    A->>S: 溜まっている分を書き出す
    A-->>T: 件数を返す
    T->>S: *.jsonl を読む
    T->>R: 生ログへ追記（重複は除かれる）
    T->>S: 読めたファイルを消す
    T->>T: normalize で書き込み候補を作る
    T->>G: ログインして書き込む
```

**取り込みの前に書き出しを要求します。** これが無いと、アプリ内に溜まっている
直近の記録が共有ディレクトリに出ないまま取り込みが走ります。

書きかけを読まれないよう `.tmp` に書いてから名前を変えます。
`autolog` は `.jsonl` だけを読みます。

## 3. スクリーンショット

autolog は撮って置くだけで、gkill へは入れません。

```mermaid
sequenceDiagram
    participant C as autolog / 収集アプリ
    participant D as 保存先 (screenshots/)
    participant Y as 同期スクリプト
    participant V as dvnf
    participant G as gkill

    Note over C: 撮影間隔で割った境目（デフォルトは毎時00分）
    C->>C: ロック中・画面オフでないか確認
    C->>C: 全モニターを1枚に撮って WebP へ変換
    C->>D: .tmp へ書いてから rename する
    C->>D: 更新時刻を撮影時刻に合わせる

    Note over Y: 同期のたび
    Y->>V: dvnf move <保存先>/*.webp AutoScreenshot
    V->>V: AutoScreenshot_<端末>_<日付>/ へ移動
    Y->>G: gkill_server idf <そのディレクトリ>
    G->>G: 更新時刻を記録時刻として登録
```

`.tmp` を経由するのは、`idf` が書きかけのファイルを取り込まないようにするためです。
更新時刻を撮影時刻に合わせないと、取り込んだ日時で記録されてしまいます。

撮り逃した時間の画像は後から作りません。ただし Android だけは、
撮り逃した最後の1区切りを次に画面が点いた時点で撮ります（アプリの設定で
無効にできます。デフォルトは有効）。
このとき記録するのは**実際に撮れた時刻**で、区切りの時刻ではありません。
`*.webp` だけを渡すのは、書きかけの `.tmp` を転送しないためです。

## 4. 位置情報 (Android)

生ログを経由しません。GPX が最終形で、`autolog import` は関与しません。

```mermaid
sequenceDiagram
    participant L as LocationCollector
    participant P as GpsPointStore
    participant W as GpxWriter
    participant S as gpslog/
    participant Y as 同期スクリプト
    participant G as gkill

    Note over L: GPS・ネットワーク・FUSED から受け取る
    L->>L: 粗すぎる点と古い点を捨てる
    L->>P: 記録間隔の期間ごとに、いちばん精度の良い点だけ残す

    Note over W: 1分おき
    W->>P: 点が入っている日をすべて読む
    W->>S: その日の全点から作り直し、.tmp から rename
    W->>P: 7日より古い点を消す

    Note over Y: 同期のたび
    Y->>S: dvnf copy gpslog/*.gpx GPSLogs
    S->>G: GPSLogs_<端末>_<日付>/ へ入り、gpslog rep として読まれる
```

**転送するときは拡張子まで指定します。** `.tmp` から rename しているのは
書きかけを読ませないためですが、`gpslog/*` だとその `.tmp` 自身に当たります。
gkill は `Contains(".gpx")` で探すので `.gpx.tmp` も読みに行き、
パースに失敗するとその rep の GPS ログが丸ごと返らなくなります。

毎回作り直すのは、GPX に閉じタグが要るからです。
そのため**この DB を作り直す移行をしてはいけません。**
点を消すと、次の書き出しで当日分の軌跡が短くなって消えます。

## 5. 失敗したときの巻き戻し

```mermaid
sequenceDiagram
    participant I as autolog import
    participant L as ledger.db
    participant R as raw.db
    participant G as gkill

    I->>G: 書き込み候補A を書き込む
    G-->>I: OK
    I->>L: 書き込み候補A を記録

    I->>G: 書き込み候補B を書き込む
    G-->>I: errors あり
    Note over I: 書き込み履歴へ記録しない

    I->>G: 書き込み候補C を書き込む
    G-->>I: OK
    I->>L: 書き込み候補C を記録

    Note over I: カーソルは書き込み候補B の手前まで引き戻す
    I->>R: カーソルを書き込み候補B の時刻へ (AdvanceCursorChecked)

    Note over I: 次回の実行
    I->>R: 書き込み候補B の手前から読む
    I->>I: 書き込み候補A・C は書き込み履歴にあるので除外
    Note over I: 読み直しで別 ID の断片ができても、元イベントの包含 (CoveredCount) で除外。<br>一部だけ書き込み済みの区間系は Overlapped として破棄
    I->>G: 書き込み候補B だけ書き込む
```

1件の失敗で全体を止めません。失敗した分だけが次回に回ります。

## 6. ログインに失敗したとき

```mermaid
sequenceDiagram
    participant I as autolog import
    participant G as gkill

    I->>G: POST /api/login
    G-->>I: ERR000374 (試行回数の上限)
    Note over I: 失敗を覚える

    loop 残りの書き込み候補
        I->>I: 覚えた失敗をそのまま返す
        Note over I: ログインを試みない
    end

    Note over I: 書けなかった分は書き込み履歴に載らないので次回やり直される
```

gkill のログインは IP ごとに 15 分で 10 回までです。
書き込み候補ごとに再試行すると、上限をさらに使い切って復帰を遅らせます。

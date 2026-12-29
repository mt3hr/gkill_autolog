---
name: autolog-pipeline
description: "生ログ→書き込み候補→書き込み履歴の中心部分（rawlog / normalize / ledger / inbox / cmd_import.go）で必ず守る条件。低水位マーク CursorBackfill、AdvanceCursorChecked の検査→マーク削除→前進を1トランザクションで行うこと、MaxRowID を Range の前に取ること、makeID に端末名を混ぜる毎回同じ値になる ID、二重書き込みを防ぐ2段階の仕組み（毎回同じ値になる id＋書き込み履歴のイベントとの重なり判定）、接続区間はカーソルを引き戻さない持ち越し、受け付けなかった行のある JSONL は消さないこと、記録の値（デフォルトのタイトル・通知の見出し）は取り込む時点の言語で書き ID・重複排除キー・書き込み履歴のキーには訳を混ぜないこと、要件で決まっている閾値と結合の許容間隔を扱う。src/autolog/internal/rawlog/・internal/normalize/・internal/ledger/・internal/inbox/・cmd/autolog/cmd_import.go を編集するとき必読。「取り込んだはずのイベントが二度と入らない」「同じ区間が別idで二重に出る」の調査でも必読。"
---

# 生ログ・整理・書き込み履歴で必ず守る条件

対象: `src/autolog/internal/rawlog/**` / `internal/normalize/**` / `internal/ledger/**` /
`internal/inbox/**` / `cmd/autolog/cmd_import.go`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**
多くは「例外もエラーも出さずに正しく動かなくなる」種類で、守らなくてもその場ではエラーにならない。

## 生ログは消さない

**生ログは消さない。** 追記専用。`(端末, event_id)` で一意なので再取り込みが安全。
**失敗は記録せず次回やり直す。** 書き込み履歴には成功した分だけ載せる。

## 低水位マーク（CursorBackfill）を外さない

`CursorBackfill` は「カーソルより過去の `start_time` を持つイベントが後から挿入された」ことを表す
低水位マーク。挿入されたそのイベントの最小 `start_time` が入る（`internal/rawlog/store.go`）。

> 区間イベントは終わってから届く。Android の使用中アプリや再生中の音楽、
> Chrome 拡張が溜めていた閲覧は、取り込みがカーソルを進めた後に
> カーソルより過去の start_time で届くことがある。マークが無いと
> import は二度とその範囲を読まず、届いたイベントが恒久に取り込まれない。
> import はこのマークまで開始位置を引き戻し、処理し終えたら消す。

## MaxRowID は Range を呼ぶ前に取る

`MaxRowID` は import が「読む範囲をここで確定した」という目安に使う。

> Range を呼ぶ前に取ること。後に取ると、読み取りと MaxRowID の取得の間に挿入されたイベントが
> 「読んだ範囲の中」扱いになり、AdvanceCursorChecked の検査から漏れる。

## AdvanceCursorChecked の3つはひとつのトランザクションで行う

`AdvanceCursorChecked` は、**読み残しの検査・消費した低水位マークの削除・処理カーソルの前進**を、
ひとつのトランザクションで行う。

> import は Range で読んでから書き終えるまでに数分かかる (URLog は1秒に1件)。
> その間に収集プロセスが挿入したイベントのうち、start_time が
> 旧カーソルと新カーソルの間のものは、挿入時の markBackfill (旧カーソル基準)
> の対象にならず、Range のスナップショットにも入っていない。
> そのままカーソルを進めると二度と読まれず恒久に取りこぼす。
>
> そこで afterRowID (Range の前に取った MaxRowID) より後に挿入され、
> start_time が新カーソルより前のイベントを探し、あればその最小 start_time で
> 低水位マークを下げてからカーソルを進める。次回の取り込みが読み直す。
>
> clearMark は今回の取り込みが読み直しに使った低水位マークの値 (無ければゼロ値)。
> マークがその値のままなら消す。**別々の文で消すと「遅れて届いたイベントを見つけてマークを残す」と
> 「消費済みマークを消す」が打ち消し合いうる**ので、削除→下げ→前進の順を
> このトランザクションの中で確定させる。

## 接続区間はカーソルを引き戻さない

`OpenStateInterval` は cutoff の時点でまだ確定していない区間。使いみちは2つある。

> 1つ目は接続区間 (Wi-Fi・Bluetooth・充電) で、まだ切断を観測していないもの。
> 常時つないだままの機器 (スマートウォッチや自宅の Wi-Fi) があると、
> その区間は何日も閉じない。開始時刻までカーソルを引き戻していると
> **永久に処理位置が進まなくなる**ので、開いた区間だけをここへ保存して
> 次回へ持ち越し、カーソルは cutoff まで進める。
>
> 2つ目はアプリ利用やメディア再生の末尾で、結合相手が次のバッチに現れうるもの。
> こちらは終了時刻を観測済みなので End に入れる。次のバッチで結合相手が
> 現れなければ、そのまま確定して書き出す。

`normalize.go` の `connectionStates` も同じ理由で持ち越す —— 開いている区間は `Result` で
持ち越して次回に閉じる。**記録をやめる設定にするときに開いている区間を閉じる**のは収集側の責務で、
そちらは [autolog-android](../autolog-android/SKILL.md) を基準にする。

## 通知の重複排除は取り込み1回では完結しない

`NotificationSeen` は通知の重複排除に使う「直近に記録した内容」1件。

> 同じ内容の再通知を1件にまとめる判定は、取り込み1回のなかだけで完結しない。
> **取り込みを何分おきに実行しても結果が変わらないよう**、直近の記録時刻をここへ残す。

`ContentHash` は記録する本文（言語で見出しが変わる）からではなく、`notificationDedupeText`（見出しを
`dedupeLabels` の日本語に固定した形）から取る。言語を切り替えた直後の再通知を別物と数えないためで、
固定の見出しは言語対応の前に保存したハッシュと同じ値になるよう、当時の日本語のままにしてある。
**`dedupeLabels` を訳のカタログへ移したり書き換えたりしない**（保存済みのハッシュと食い違い、同じ通知が二重に入る）。

## 記録の値は取り込む時点の言語で書く。キーには訳を混ぜない

`normalize.Options.Language`（`cmd_import.go` が `cfg.RecordLanguage()` を渡す。`AUTOLOG_LANGUAGE`、無ければ OS の言語）で、
gkill へ書く人が読む値を決める: 端末の利用のデフォルトのタイトル（`RECORD_USAGE_TITLE`。`AUTOLOG_USAGE_TITLE` を書いていれば
そちら）・充電のタイトル（`RECORD_CHARGE_TITLE`）・通知の Kmemo の見出し（`RECORD_NOTIFICATION_APP` / `_TITLE` / `_BODY`）。
訳は `internal/i18n/locales/*.json`（gkill と同じ7言語・同じ形）で、`i18n.CheckCatalog` がキーの集合とプレースホルダの一致を見る。

- **`makeID`・`event_id`・書き込み履歴の `(kind, source, device, event_id)`・`NotificationSeen.ContentHash` に訳した文字列を入れない。**
  入れると言語を変えた後の取り込みが別の記録として二重に入る。`internal/normalize/i18n_test.go` が
  7言語で ID・元イベント・ハッシュが同じことを固めている
- 書いた記録は書き直さない。新しい言語になるのは言語を変えた後に書く記録だけで、カーソルを戻して取り込み直しても、
  書き込み済みの書き込み候補は書き込み履歴が送信を省くので前の言語のまま残る（書き込み履歴を消して送り直しても、gkill が同じ ID の追加を断るので内容は変わらない）
- 持ち越した充電の区間（`OpenStateInterval.Title`）は前回の言語のタイトルを持っているので、戻すときに今の言語へ付け直す。
  区間の一致判定に使う `Key` は言語によらない `chargeKey`
- タグ名（`autolog_*`）・Wi-Fi / Bluetooth のタイトル（`Wi-Fi <SSID>` 等）・`data_type` は訳さない
- 言語のデフォルトを OS の言語にするので、日本語の文言を見るテストは `TestMain` で `i18n.SetOSLanguageForTesting("ja")` を呼ぶ
  （CI の Linux は英語になる）

## 二重書き込みを防ぐ仕組みは「毎回同じ値になる id」と「書き込み履歴」の2段階

`Package ledger` の doc コメントを基準にする。要点:

> Kyou の id は書き込み候補から毎回同じ値になるように導く (`gkillclient.kyouIDFor`) ため、同じ書き込み候補の
> 再送は gkill が「同じ id が既にある」と断り、増えない。それでも書き込み履歴は要る。
> 送信そのものを省くことで URLog のサーバ側フェッチやログイン枠を浪費しないため、
> そしてカーソルの引き戻しで**別の id** の書き込み候補が再構成される断片を除外するためで、
> 二重書き込みを防ぐ仕組みは「毎回同じ値になる id」と「書き込み履歴」の2段階になっている。
>
> 書き込み候補の id だけでは足りない。カーソルの引き戻し（継続中セッションや書き込み失敗）で
> 確定済み区間のイベント列を途中から読み直すと、部分集合のイベントから
> **別の id** を持つ書き込み候補が再構成されるため、id の比較だけでは見つけられない。
> そこで書き込んだ書き込み候補の元イベントも `(kind, source, device, event_id)` で記録し、
> 「元イベントがすべて記録済み」の書き込み候補は既に書いた区間の断片とみなして除外する。
>
> 一部だけが記録済みの書き込み候補（遅れて届いた生ログが確定済み区間を延ばした形）を
> どう扱うかは収集元によって違うため、書き込み履歴は件数 (`CoveredCount`) を返すだけにし、
> **判断は書き込み側 (`gkillclient.Writer`) に置く**。

`ledger.db` の `uploaded` は別の表で、送ったファイル（スクリーンショット・音声・写真・GPX）の履歴を持つ。
生ログも書き込み候補も経由しないので `written` とは混ぜない（[autolog-gkill-api](../autolog-gkill-api/SKILL.md)）。

## makeID に端末名を混ぜる

`makeID` は元になった生ログのイベントIDから毎回同じになる識別子を作る。

> 同じイベントIDが2回入っていても1回として扱う。カーソルの引き戻しで同じイベントを
> 読み直すことがあり、重複を数えていると読み直しの有無で識別子が変わってしまう。
>
> **端末名も入れる。** 生ログの一意性は `(端末, event_id)` なので、別々の端末が
> たまたま同じ event_id (タイムスタンプ由来の毎回同じになる値) を作ると、
> イベントIDだけでは別の観測の書き込み候補が同じ識別子になり、書き込み履歴との比較で
> **後から来た端末の分が「書き込み済み」としてエラーも出ずに除外されてしまう**。

## 受け付けなかった行がある JSONL は消さない

`internal/inbox/inbox.go` の取り込み。

> 受け付けなかった行が残っている。**ここで消すとその生ログが恒久に失われる**ので、
> ファイルは残す。原因（端末名の設定やスキーマ）を直せば次回の取り込みで残りも入り、
> そのとき消える。取り込み済みの行は `(device, event_id)` の重複として除外される。

## 閾値と結合の許容間隔は要件で決めた値。変えると過去分と非互換になる

`internal/normalize/normalize.go` の定数群は要件で決まっている。
`IdleTimeout` 5分（§6.3）/ `WindowMergeWindow` 1分（§6.3）/ `MinWindowDuration` 1分 /
`MinViewDuration` 30秒（§7.1）/ `MinPlayedSeconds` 30（§8.1）/ `MinAppUsage` 1分（§11.2）/
`WifiMergeWindow` 30秒（§9.1）/ `BluetoothMergeWindow` 1分（§9.2）/ `ChargeMergeWindow` 30秒（§9.3）/
`NotificationDedupeWindow` 5分（§13）/ `NotificationUpdateWindow` 30分。

`MinWindowDuration` と `MinAppUsage` を同じ値にしてあるのは意図的
（「一瞬触っただけの操作は残さない」という同じ判断なので、端末の種類で基準が変わる理由がない）。
**判定は割り込みの結合を済ませたあとの長さで行う** —— 短い区間どうしが結合されて下限を超えることがある。

`WindowMergeWindow`（1分）は**収集側にも同じ値がある** —— Android の
`MediaCollector.PAUSE_SPLIT_MS` と Chrome 拡張 `content_media.js` の `PAUSE_SPLIT_MS` で、
「再生が止まったまま区間を続ける上限」として使う。**収集側だけを短くしてはいけない**
—— 切った区間をここがそのまま結合し直し、一時停止が区間へ戻って分割が無意味になる
（[autolog-android](../autolog-android/SKILL.md) / [autolog-chrome-ext](../autolog-chrome-ext/SKILL.md)）。

`NotificationUpdateWindow` を無制限にしてはいけない —— Android は通知IDを使い回すので、
処理する範囲（通常1日、初回は7日）の中の別々の通知が最終状態だけにまとまり、
**結果が取り込みの間隔に依存してしまう**。

## 「2分」は Go 側と PowerShell 側で二重に持っている

`untilNowCutoffLag`（`cmd/autolog/cmd_import.go`）は `--until-now` のときに「いま」から引く猶予。

> 接続系 (Wi-Fi・Bluetooth・充電) やウィンドウの結合は「次のイベント」を見て
> 初めて判定される。直近ちょうどまで処理すると、切断・切替の直後が
> 結合相手を待たずに確定しうる。最長の結合の許容間隔 (1分) を確実に超える値にし、
> `run_import.ps1` が自前で持つ 2 分と揃える。直近 2 分は次回にまわるだけで失われない。

**片方だけ変えると結合を待つ時間がずれる。** PowerShell 側は `$CutoffLagMinutes`
（[autolog-powershell](../autolog-powershell/SKILL.md)）。

`autolog sync`（`cmd_sync.go`）は `runImport` を `untilNow` で呼ぶ。取り込みの処理を `sync` 側に別に書かない。

## 上限が処理済みの位置に届いていなければ何もしない

`cutoffNotAhead`（`cmd/autolog/cmd_import.go`）。`--until-now` の取り込み（トレイの「今すぐ取り込む」・毎日のタスク・
同期スクリプト）でカーソルが「いま − 2分」まで進んだ後に、デフォルトの上限（直近の午前4時）で取り込むと、上限がカーソルより前に来る。

> そのまま実行すると何も読まないのに、カーソルを上限まで巻き戻し、
> 空の実行から作った持ち越しで前回の持ち越しを上書きしてしまう。

**上限が読み始める位置にもカーソルにも届いていなければ、カーソルにも持ち越しにも触らずに終える。**
低水位マークで読み始める位置がカーソルより前に下がっていても、上限がカーソルに届いていなければ止める
（マークの分は、上限がカーソルを越える次の取り込みが読み直す）。`--since` を明示したときは読み直す範囲を
利用者が決めているので、カーソルでは止めない。

## 一部だけ書き込み済みの区間は書かない

`gkillclient/writer.go` の `Overlapped` 判定。遅れて届いた生ログが確定済みの区間を延ばした形なので、
そのまま書くと既に書いた短い区間と重なる長い区間がもう1本できる。**延びた分の記録は失われるが、
重複した TimeIs を作るよりましと判断する。** 接続系は対象にしない（観測の切れ目マーカーの
セッションイベントを複数の区間が共有するので、一部重複が正常な形）。URLog は元イベントが1つなので
一部重複になりえず、Kmemo (通知) は同じ通知の更新の並びが重なるのは正しいので、どちらも対象にしない。

## テスト

`internal/normalize` が最重要。閾値・結合・持ち越しの境界値を検証している。

## 関連スキル

- [autolog-gkill-api](../autolog-gkill-api/SKILL.md) — 書き込み側の約束と判断（`Writer`）
- [autolog-android](../autolog-android/SKILL.md) — 生ログの送り手（JSONL・開いている区間を閉じる）
- [autolog-chrome-ext](../autolog-chrome-ext/SKILL.md) — もう一方の送り手（受信サーバー `ingest`）
- [autolog-powershell](../autolog-powershell/SKILL.md) — `run_import.ps1` の `$CutoffLagMinutes`

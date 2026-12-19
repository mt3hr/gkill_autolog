---
name: autolog-windows-collect
description: "Windows の常駐収集（src/autolog/internal/collect/・winapi/・shot/・proclock/・autostart/）の約束。SSID は位置情報の許可が無いと ERROR_ACCESS_DENIED で空になること、Bluetooth は fConnected でなく SetupAPI で判定すること、停止時の書き出しはロック待ち3秒（Windows は5秒で強制終了する）、キューが詰まったら捨てること、スクリーンショットの mtime を撮影時刻へ合わせること、多重起動を防ぐファイルロック、ウィンドウなしの常駐（autologw.exe tray）は WM_ENDSESSION の中で書き出しを待ち ENDSESSION_CLOSEAPP をシャットダウンと記録しないこと、止めるときは名前付きイベントで依頼し schtasks /End は最後の手段にすること、収集する対象はデフォルトで集め「端末の利用」は外せないことを扱う。src/autolog/internal/collect/・internal/winapi/・internal/shot/・internal/proclock/・internal/autostart/・cmd/autolog/cmd_collect.go・cmd_tray.go を編集するとき必読。「SSID が空になる」「ログオフで最後の記録が消える」の調査でも必読。"
---

# Windows 収集で必ず守る条件

対象: `src/autolog/internal/collect/**` / `internal/winapi/**` / `internal/shot/**` /
`internal/proclock/**` / `internal/autostart/**` / `cmd/autolog/cmd_collect.go` / `cmd_tray.go` / `cmd_screenshot.go`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**

## Windows 収集で起きやすい問題

- **Wi-Fi の SSID には位置情報の許可が要る。** 無いと `ERROR_ACCESS_DENIED` で空になる
- **Bluetooth の接続判定は `fConnected` では不正確。** SetupAPI を使う

どちらも例外は立たない。SSID は空文字、Bluetooth は BLE の機器（マウス・キーボード）が
一覧に1つも出てこない。

## 停止時の書き出しはロック待ち3秒

```go
// finalFlushBusyWait は停止時の最後の書き出しに掛けるロック待ちの上限。
//
// コンソールのクローズやログオフでは、Windows がデフォルトの5秒でプロセスを強制終了する。
// そのとき import のトランザクションが raw.db をロックしていると、
// 通常のロック待ち (10秒) を待っているだけで期限切れになり、最後のイベント
// (collector_stop や直前の入力) が1件も書けずに消える。
// 5秒の枠内に収まる待ちにして、書ける状況なら確実に書く。
const finalFlushBusyWait = 3 * time.Second
```

`finalFlush` は**書けなかった分の持ち越しをしない（失われる）**。これは許容している挙動で、
未終了セッションは次回起動の `recoverUnfinishedSession` が補う。

## ログオフ・シャットダウンは WM_ENDSESSION の中で書き出しを待つ

user32 を読み込んだプロセスには、コンソールのログオフ・シャットダウンの通知が届かない。
`signal.NotifyContext` が働くのは Ctrl-C とコンソールを閉じたときだけなので、
終了の通知はセッション監視用の隠しウィンドウ（`winapi.SessionWatcher`）が受ける。コンソール版の `collect` も
ウィンドウなしの `autologw.exe tray` も同じ経路を通る（`collect/endsession.go`）。

- **通知の処理の中で待つ。** Windows は WM_ENDSESSION を処理し終えたプロセスをいつでも強制終了できる。
  待たずに返すと `collector_stop` と直前の入力が消える。待ちの上限は `endSessionWaitLimit`（4秒。
  ロック待ち3秒に余裕を足し、5秒の枠に収める）
- **通知を受けたらコレクタは監視の終了を待たずに返る。** 通知を受けたスレッドはメッセージループそのもので、
  待つ間はループが止まる。止まったループの終了を待つコレクタがいると、書き出しが始まらないまま強制終了される
- **`ENDSESSION_CLOSEAPP` をシャットダウンとして記録しない。** Restart Manager（インストーラーの
  「使用中のアプリを閉じる」）からの終了で、ログオフでもシャットダウンでもない。インストーラーは
  `CloseApplications=no` にして、止めるのは `autostart stop` に任せる
- **トレイのアイコンは監視と同じウィンドウ・同じスレッドで扱う。** 終了の通知を受けるウィンドウを1つにする
- **トレイ・エラー・案内の文言は `internal/i18n` のカタログ（`TRAY_*` など）から、設定の言語（`AUTOLOG_LANGUAGE`。
  無ければ OS の表示言語、7言語のどれでもなければ英語）で出す。** OS の表示言語で日英を分ける分岐を書き足さない。
  `config.Load` が言語を決めるので、設定を読む前の文言（読めない設定のエラー）も設定に書いた言語で出る。
  `proclock.ErrBusy` と `errAlreadyCollecting` は文言を出すときに訳す型なので、`errors.Is` で見分ける（文字列で比べない）。
  タスクの説明（`AUTOSTART_*_TASK_DESCRIPTION`）は登録した時点の言語で XML に入る。ログ（slog）とコマンドのヘルプは訳さない
- **自分のプロセスのウィンドウを前面のアプリとして記録しない**（`foregroundWindowOf`）。トレイのメニューを開くと監視用の隠しウィンドウが前面になり、
  ウィンドウの内部の名前がアプリの利用の TimeIs として gkill に並ぶ

## 止めるときは名前付きイベントで頼む。`schtasks /End` は最後の手段

`schtasks /End` は強制終了なので `collector_stop` が残らず、次の起動が recovered lock を書く。
`autolog autostart stop`（`internal/autostart`）は、記録の保存先ごとの名前付きイベント
（`cmd/autolog/stop.go` の `stopEventName`）で止めるよう頼み、`collect.lock` が空くのを待つ。
空かなければそこで初めて `/End` する。

デフォルトのプレフィックスのタスク名（`gkill_autolog_import`）は、手動で登録した古い取り込みのタスクと重なる。
**`autostart` は、操作が `autologw.exe` のタスクだけを止め・消す**（`ownedTask`）。手動で入れた取り込みを何も知らせずに止めない。

## ウィンドウなしの exe には標準出力が無い

`autologw.exe`（`-H windowsgui`）は標準のハンドルが無い。そのときはログと panic を
`$AUTOLOG_HOME\logs\<サブコマンド>_YYYYMMDD.log` へ書く（`cmd/autolog/output.go`）。
エラーをメッセージボックスで出すのは、手動で起動した `tray` だけ（タスクからの起動で出すと、ログオン直後に誰も見ていないメッセージボックスがたまる）。
子プロセス（`schtasks`・`gkill_server`）には `CREATE_NO_WINDOW` を付ける。付けないと黒いコンソール画面が一瞬出る。

## 収集する対象はデフォルトで集める。「端末の利用」は外せない

`config.env` の `AUTOLOG_COLLECT_{APP,WIFI,BLUETOOTH,CHARGING,SCREENSHOT,BROWSING,PLAYBACK}`。
**書いていなければ集める**（`off`・`false`・`0`・`no` だけが止める）。デフォルトを「止める」にすると、
更新しただけで今まで集めていたものがエラーも出ずに止まる（Android の記録種別と同じ理由）。

- **「端末の利用」（ロック・解除・ログオン・ログオフ・電源）に切り替えを置かない。**
  `collector_start`／`collector_stop` がほかの区間を閉じる基準なので、止めると区間が閉じられなくなる
- 止めた対象のコレクタは起動しない（Wi-Fi・Bluetooth・充電を3つとも止めたら `netPowerCollector` ごと）。
  Linux も同じキーを読む（キーがエラーも出ずに無視される環境を作らない）
- 対象を変えたら収集を止めて起動し直す（`setup apply` がする）。止めるときの `collector_stop` が開いていた区間を閉じる
- Chrome の閲覧・再生を止めたときの受信サーバーの動作は [autolog-chrome-ext](../autolog-chrome-ext/SKILL.md)

## キューが詰まったら捨てる

`Emitter.Emit` はイベントを書き込みキューへ入れる。
**キューが詰まっている場合は捨てて警告を出す。操作を遅くしないことを優先する。**
不正なイベントはキューへ入れない —— `PutBatch` はバッチ内に1件でも不正があると全体を失敗させるので、
入口で除かないと他のイベントまで一緒に失敗する。

## スクリーンショットは保存後に mtime を撮影時刻へ合わせる

```go
// gkill の IDF は登録時のファイル mtime を RelatedTime にするため、
// 保存後に必ず mtime を撮影時刻へ合わせる。
```

autolog がやるのは撮って置くところまで。保存先を gkill の IDF リポジトリとして取り込ませることで
Kyou になる（要件 §10）。

## collect と import の多重起動を防ぐ

`Package proclock` の doc コメントを基準にする。

> collect と import はどちらも多重起動すると実害がある。
>   - collect: 2個目が `recoverUnfinishedSession` で実際には無い recovered lock を書き、
>     `collector_start` / `collector_stop` で**稼働中の利用セッションを分断する**
>   - import: Kyou の ID は書き込み候補から毎回同じ値になるように導くので単純な二重登録にはならないが、
>     収集と並行すると2つの実行が読む範囲・持ち越しがずれて別 ID の書き込み候補が組み上がりうる。
>     ほかにも書き込み履歴スナップショットの不整合や、URLog のサーバ取得・
>     ログイン枠 (IP ごとに 15 分で 10 回) の浪費がある
>
> OS のファイルロック (Windows: LockFileEx / それ以外: flock) を使う。
> プロセスが死ねば OS がロックを解放するので、消し忘れたロックファイルが
> 残っていても次の起動を妨げない。**ロックファイル自体は消さない。**

## セッション0で動かさない

`cmd/autolog/console_windows.go` —— セッション0で動くようになると入力デスクトップを開けなくなり、
**スクリーンショットが撮れなくなる**。インストール版はタスクの XML（`InteractiveToken`・`LeastPrivilege`。
`internal/autostart`）で守る。「ログオンしているかどうかにかかわらず実行」へ変えると セッション0 で動く。

## 関連スキル

- [autolog-pipeline](../autolog-pipeline/SKILL.md) — 書き込み先の生ログストアと持ち越し
- [autolog-gkill-api](../autolog-gkill-api/SKILL.md) — IDF が mtime を記録時刻にする話の出どころ
- [autolog-powershell](../autolog-powershell/SKILL.md) — 常駐の起動・タスクスケジューラ登録

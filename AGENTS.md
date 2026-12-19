# AGENTS.md

このリポジトリで作業する AI エージェント共通の入口（Codex CLI / Cursor / Claude Code / Gemini CLI / Copilot 等）。
Claude Code は `CLAUDE.md` の import 経由でこのファイルを読み込む。**ルールの編集は必ずこのファイルで行うこと。**

## Project Overview

gkill_autolog は、PC・Android 端末・Chrome から客観的な操作ログを自動収集し、
[gkill](https://github.com/mt3hr/gkill) へ Kyou として記録するツール群。

**各端末が自分で集めて自分の gkill へ取り込む。** 端末をまたぐ転送はしない。
その先の集約は gkill 側の既存の同期に任せる。

Go の CLI（収集・取り込み）、Android の収集アプリ、Chrome 拡張、
PowerShell スクリプトで構成される。MIT ライセンス。

## 触る場所ごとの必読資料（ルーティング表）

下の表で**触るファイルに一致する行があれば、編集前に「先に読む」のスキルファイルを Read すること**。
必ず守る条件の多くは、破ってもエラーが出ない。読まずに書くと表の3列目のことが起きる。
スキルを自動で読み込めないエージェントも、同じパスの Markdown を Read すればよい。

<!-- ROUTING-TABLE:BEGIN 手書きの表。スキルの増減時はここも更新する（checkSkills が過不足を検査） -->

| 触るファイル | 先に読む | 読まないと |
|---|---|---|
| `src/autolog/internal/rawlog/**`・`internal/normalize/**`・`internal/ledger/**`・`internal/inbox/**`・`cmd/autolog/cmd_import.go` | [autolog-pipeline](.claude/skills/autolog-pipeline/SKILL.md) | 遅れて届いた時刻のマーク `CursorBackfill` を外すと、後から届いた区間イベント（Android のアプリ利用・再生、拡張が溜めた閲覧）を import が二度と読まず**永久に取り込まれない**／`AdvanceCursorChecked` の「読み残し検査→マーク削除→カーソル前進」を別々の SQL 文に分けると、必要なマークまで消えて同じことが起きる／`MaxRowID` を `Range` の後に取ると間に挿入された分が検査から漏れる／`makeID` から端末名を除くと、別端末の同じ `event_id` の書き込み候補が書き込み済みとみなされ**エラーも出ずに除外される**／受け付けなかった行がある JSONL を消すと、その生ログが永久に失われる |
| `src/autolog/internal/gkillclient/**`・`internal/connect/**`・`internal/localgkill/**` | [autolog-gkill-api](.claude/skills/autolog-gkill-api/SKILL.md) | ステータスだけで判断すると本文の `errors` を読めず、再ログインも回数制限の検出も働かない／失敗を成功扱いで書き込み履歴に記録すると**二度とやり直されない**／`add_urlog` を1秒1件へ抑えないと、サーバ側が毎回対象URLを取りに行き、外部への通信が大量に出る／書き込み候補ごとに再ログインすると IP ごと15分10回の制限を使い切り、その端末の取り込みがすべて失敗する／`update_user_reps` を手動で呼ぶと全件置換で既存 rep が消える |
| `src/autolog/internal/collect/**`・`internal/winapi/**`・`internal/shot/**`・`internal/proclock/**`・`internal/autostart/**`・`cmd/autolog/cmd_collect.go`・`cmd_tray.go` | [autolog-windows-collect](.claude/skills/autolog-windows-collect/SKILL.md) | SSID は位置情報の許可が無いと `ERROR_ACCESS_DENIED` を返し**例外も出ずに空**になる／Bluetooth を `fConnected` で判定すると BLE の機器（マウス・キーボード）がまったく出ない／停止時の書き出しのロック待ちを3秒より延ばすと、Windows が5秒でプロセスを強制終了するので `collector_stop` と直前の入力が残らない／ロックを外すと2つ目の collect が実際には無い recovered lock を書いて稼働中の利用セッションを分断する／スクリーンショットの mtime を撮影時刻へ合わせ忘れると、IDF が取り込み時刻を記録時刻にする |
| `src/autolog/internal/linuxapi/**`・`internal/collect/platform_linux.go`・`internal/shot/capture_linux.go`・`src/scripts/linux/**` | [autolog-linux-collect](.claude/skills/autolog-linux-collect/SKILL.md) | `//go:build linux` は Android にも入るので、`&& !android` を書き忘れると **Termux の autolog が収集を始める**／セッションの監視を D-Bus が無いときに起動しないと `collector_start`／`collector_stop` が消え、接続区間が永久に閉じない／logind の遅延インヒビタを取らないとサスペンド直前の書き出しが失われる／ウィンドウを取れないのに入力だけ記録すると、TimeIs のタイトルがウィンドウタイトルになる／Wayland で XWayland の `_NET_ACTIVE_WINDOW` を見ると「ずっと同じアプリ」という**誤った記録**になる／`/proc/bus/input/devices` で選別しないと電源ボタンまで操作として記録される |
| `src/chrome_ext/**`・`src/autolog/internal/ingest/**` | [autolog-chrome-ext](.claude/skills/autolog-chrome-ext/SKILL.md) | ロックの中から `withState` を呼ぶと**デッドロックして以後の収集がすべて止まる**（ロックは入口の関数だけで取る。例外は `removeFromQueue`）／区間を消してからイベントを積む順にすると、その間に Service Worker が止まったとき区間ごと失われる／4xx で件数を半分に絞る処理を外すと、不正な1件のせいでキューが永久に詰まる／再生の区間を広告でも切ると、1本の視聴が分断されて同じ動画の URLog が広告の数だけできる／受信サーバーを 127.0.0.1 以外へ bind すると守りがトークンだけになる |
| `src/android/**`・`src/autolog/internal/config/timezone_android.go` | [autolog-android](.claude/skills/autolog-android/SKILL.md) | 書き出しファイル名が衝突すると `renameTo` が**警告なしに上書き**し、端末側から削除済みの生ログが失われる／`onUpgrade` でテーブルを作り直すと、GPX は毎回全点から作り直すため**当日分の軌跡が短くなって消える**／記録種別のデフォルト値を false にすると、更新した時点でそれまで記録できていたものが警告なしに止まる／「端末の利用」に切り替えを置くと、区間を閉じる基準が無くなりアプリ利用も再生も閉じられない／マイク種別を位置情報と同じ形で `startForeground` に足すと、再起動のたびに失敗して `stopSelf` が呼ばれ収集がすべて止まる／再生の区間の終わりに `now` を使うと、一時停止していた時間がそのまま TimeIs の長さになる／撮影にプレビュー用の出力を混ぜると、ロック解除の直後に画面を操作できなくなる／`time.Local` は UTC 固定なので記録時刻が全部 +00:00 になり、文字列で並べ替えるため後から直しにくい |
| `src/scripts/**` | [autolog-powershell](.claude/skills/autolog-powershell/SKILL.md) | BOM なしで保存すると 5.1 が Shift_JIS と誤読し、日本語コメントの2バイト目が改行を取り込んで**次の行がエラーも出ずに消える**／`-File` 起動では param ブロックの `$PSScriptRoot` が空になり、タスクスケジューラからだけ失敗する／`2>&1` した native の stderr が終了エラーになり、成功しているのに失敗扱いになる／`$CutoffLagMinutes`（2分）は `cmd_import.go` の `untilNowCutoffLag` と**2か所にあり**、片方だけ変えると結合を待つ時間がずれる |
| `package.json`・`src/tools/**`・`src/installer/**`・`internal/setup/**`・`cmd/autolog/cmd_setup.go`・`src/android/**/build.gradle.kts`・`.gitattributes` | [autolog-build-release](.claude/skills/autolog-build-release/SKILL.md) | `versionCode` を上げ忘れると Android が引き下げを拒否し、**アンインストール（＝未書き出しの記録が消える）**なしには入れ替えられない／debug 署名で配ると署名鍵が PC ごとの debug keystore になり、別の PC の APK を上書きできない／クロスコンパイルは中身を検査しないと、Android 向けが Windows の MZ バイナリになっていても気づけない／`*.ps1 text eol=crlf` を外すと 5.1 で実行できなくなる |
| `AGENTS.md`・`CLAUDE.md`・`.claude/skills/**`・`documents/**`・`README.md`・`src/README.md` | [autolog-docs](.claude/skills/autolog-docs/SKILL.md) | `npm test` に含まれる `verify_docs` が失敗する／ルーティング表に行が無いスキルは、Codex CLI・Cursor・Gemini CLI から**永遠に読まれない**／`.gitignore` を戻すと skills が新しいクローンに存在せず、検査がエラーも出ずにゼロ件になる |

<!-- ROUTING-TABLE:END -->

### 症状から探す

| 症状 | 読む |
|---|---|
| 取り込んだはずのイベントが gkill に無い／同じ範囲が二度と入らない | autolog-pipeline |
| 同じ記録が2件になる | autolog-pipeline, autolog-android, autolog-chrome-ext |
| 取り込みが途中から全部書けなくなる／ログインできない | autolog-gkill-api |
| URLog を入れたら gkill が重い／外向き通信が増えた | autolog-gkill-api |
| SSID が空になる／Bluetooth 機器が1つも出ない | autolog-windows-collect |
| ログオフ・コンソールを閉じると最後の記録が消える | autolog-windows-collect |
| collect を2つ起動したら利用セッションが切れ切れになった | autolog-windows-collect |
| Linux で何も記録されない／`collect` がすぐ終わる | autolog-linux-collect |
| Wayland でアプリ利用だけ記録されない | autolog-linux-collect |
| Android の更新後に Termux で収集が始まった | autolog-linux-collect（`linux && !android`） |
| Chrome の閲覧・再生が送られてこない／キューが減らない | autolog-chrome-ext |
| 拡張が固まる／以後どのイベントも送られない | autolog-chrome-ext（`withState` のデッドロック） |
| Android が更新後に何も記録しなくなった | autolog-android（記録種別のデフォルト値） |
| 一時停止しているのに再生の TimeIs が伸び続ける | autolog-android, autolog-chrome-ext |
| 当日の GPX が短くなる／書き出したはずの生ログが無い | autolog-android |
| 時刻が +00:00 で記録される／PC の記録と並び順が合わない | autolog-android（`time.Local`） |
| ロック解除時の写真が撮れない／解除の直後に操作できない | autolog-android |
| タスクスケジューラからだけ失敗する／日本語コメントの次の行が消えた | autolog-powershell |
| APK を入れ替えられない／署名が合わない | autolog-build-release |
| `npm run verify_docs` が失敗した | autolog-docs |

## Build & Development Commands

| コマンド | 用途 |
| --- | --- |
| `npm test` | `verify_docs` → Go テスト → Chrome 拡張テスト → 補助ツールのテスト |
| `npm run verify_docs` | 資料の機械検査（入口サイズ・スキル索引・リンク・件数・個人情報 ほか）。`--list` で実測値 |
| `npm run build` | Windows 向けにビルド（`release/windows_amd64/autolog.exe` を出す） |
| `npm run build_linux_amd64` | Linux (amd64) 向けにビルド |
| `npm run build_android_arm64` | Android (arm64) 向けにビルド |
| `npm run build_android_apk` | 収集アプリの APK を作る |
| `npm run release` | 全プラットフォーム向けにビルドして成果物を検査 |
| `cd src\autolog && go test ./...` | Go のテスト |
| `npm run vet_linux` / `npm run vet_android` | 別プラットフォーム向けの型検査（ビルドタグの抜けを見つける） |
| `npm run test_chrome_ext` | Chrome 拡張のテスト（Node 標準ランナー + chrome スタブ） |
| `cd src\android && .\gradlew.bat --% assembleDebug -PversionName=X -PversionCode=N` | APK |
| `.\src\scripts\check_connection.ps1` | gkill へつながるか確認（書き込まない） |
| `.\src\scripts\run_import.ps1 -DryRun -UntilNow` | 取り込みの内容確認 |

**前提:** Go 1.26 以上、JDK 17 + Android SDK（APK を作る場合）。
CGO は使わない（SQLite は純 Go）。

ビルドの注意点・APK の署名・成果物の検査は [autolog-build-release](.claude/skills/autolog-build-release/SKILL.md)。

## Architecture

### ディレクトリ

```
src/
  autolog/     Go の CLI。go.mod はここ（module: github.com/mt3hr/gkill_autolog/src/autolog）
  android/     Android 収集アプリ (com.mt3hr.gkill_autolog)
  chrome_ext/  Chrome 拡張 (Manifest V3)
  scripts/     PowerShell スクリプト
  tools/       ビルド用の補助ツール（Node。npm スクリプトから呼ばれる）
documents/
  reverse/     設計資料
```

gkill 本体と同じく、実装は `src/` の下、資料は `documents/reverse/` に置く。

### データの流れ

```
収集 → raw.db（追記専用）→ normalize（候補）→ gkill HTTP API
                                                    ↓
                                               ledger.db（書き込み済み）
```

スクリーンショットと GPX（位置情報）は別経路。raw.db と import を通らず、
撮って（書いて）置くだけ。gkill へ入れるのは同期スクリプトと
`gkill_server idf` / gpslog rep の役目。

### サブコマンド

`collect`（常駐収集）/ `tray`（ウィンドウなしの常駐）/ `import`（取り込み）/ `screenshot`（1枚撮る）/ `status`（状況表示）/
`setup`・`autostart`（インストーラーが呼ぶ）

### パッケージ

`rawlog`（生ログ）/ `collect`（PC 収集）/ `winapi` / `linuxapi` / `shot` /
`ingest`（Chrome 拡張の受信サーバー）/ `inbox`（Android の受信フォルダ）/
`normalize`（**中核**）/ `gkillclient` / `ledger` / `config` /
`proclock`（多重起動防止）/ `setup`・`autostart`（インストール）/ `connect`・`localgkill`（gkill へのログイン）

## 設計上の約束

詳細は `documents/reverse/design-philosophy.md`。

- **観測できた事実だけを記録する。** 目的・感情・集中状態を推測しない。要約しない
- **判断は決まったルールで行う。** LLM に選別を任せない。記録した事実のうち何を
  gkill へ出さないかの除外は `url_denylist.txt` と `notification_denylist.txt` のみ
  （要件で決まっている除外、たとえばブラウザ内部ページや YouTube 系の閲覧は
  normalize のコードで除外する）。何を観測するか自体の選択は別で、
  Android は設定画面のチェックボックスで種類ごとに選べる
- **生ログは消さない。** 追記専用。`(端末, event_id)` で一意なので再取り込みが安全
- **失敗は記録せず次回やり直す。** 書き込み履歴には成功した分だけ記録する
- **端末名・利用者名をコードに書かない。** 設定で決める
  （デフォルト値はホスト名・機種名などから求めるものだけ）
- **利用者に見える文言と記録の値は `AUTOLOG_LANGUAGE`（無ければ OS の言語）の7言語。**
  訳した文字列を ID・重複排除・書き込み履歴のキーに混ぜない（autolog-pipeline）

## テスト

`internal/normalize` が最重要。閾値・結合・持ち越しの境界値を検証している。

**本番の gkill に対して試さない。** 別のホームと別のポートで gkill を起動して検証する
（`documents/reverse/testing-guide.md`）。

## Language

コード内のコメント、コミットメッセージ、ドキュメントは日本語。

Go の書き方は gkill 本体に合わせる。`slices.SortFunc`（`sort.Slice` は使わない）、
`for range n`、`any`（`interface{}` は使わない）、複数エラーは `errors.Join`。

## Documentation

- 領域別の禁止事項・必ず守る条件の定義元: `.claude/skills/autolog-*/SKILL.md`（上のルーティング表から探す）
- 現在どうなっているか（設計資料）: `documents/reverse/`（索引: [documents/reverse/README.md](documents/reverse/README.md)）
- 実装の入口: [src/README.md](src/README.md)
- 資料の件数・リンク・ファイル名の実在・スキル索引は `npm run verify_docs` が機械検査する。
  資料の保守手順は [autolog-docs](.claude/skills/autolog-docs/SKILL.md)

## AI エージェントへの約束

- **個人情報・実環境の情報をリポジトリへ入れない（最重要）。** 実在の利用者ID・人名・メールアドレス・
  端末のローカル絶対パス・実データの中身を、コード・資料・テストデータ・
  コミットメッセージのどこにも書かない。例示パスは `$AUTOLOG_HOME` や `$HOME`、
  `〈ユーザー名〉` のプレースホルダで書く。`npm run verify_docs` が資料への混入をパターン検査するが、
  検査は見逃すことがあるので、書く前に止めること。
- **実データ由来の値は代わりの形で書く。** 件数・容量・所要時間・割合は概数（数万件・数百 MB・十数秒）、日付は変更日だけ（観測した日は書かない）、
  testdata の時刻・ID・座標は切りのよい合成値、実在のリポジトリ名・端末名などは一般名。コード・テスト・ベンチ由来の具体値は同じ行に出所を書く。
  コミット時は `.githooks/pre-commit`・`commit-msg` が追加行とメッセージの形を検査する（この PC の利用者設定側 `$HOME/.claude/hooks/check_personal_info.mjs` があるときだけ）。
- **このファイルと `CLAUDE.md` に領域別のルール本文を書き足さない。** 定義元は `.claude/skills/*/SKILL.md`。
  ここが長いと全タスクで常にコンテキストを消費する。サイズ上限（verify_docs が検査）に当たったら、
  上限を上げずに中身をスキルへ移すこと。
- 資料の件数・リンク・ファイル名は `npm run verify_docs` が機械検査する。
  数字を書いたら `src/tools/verify_docs.mjs` の検査にも加えること。
- 作業報告も日本語で書く。
- 画面の文言・資料・コメントは一般的な言葉で書く。縮めた言い方やたとえを使わない（写し→コピー、版→バージョン、段→段階・ステップ、偽→false・モック、窓→ウィンドウ・期間、既定→デフォルト）。

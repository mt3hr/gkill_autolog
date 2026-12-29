# フォルダ構成

```
gkill_autolog/
├── README.md                概要と最短の導入手順
├── LICENSE                  MIT
├── CLAUDE.md                Claude Code 向けの案内
├── package.json             ビルドの入口（npm スクリプト）
├── documents/
│   ├── reverse/             設計資料（このディレクトリ）
│   └── releasenote/         GitHub のリリースページに載せた本文
└── src/
    ├── README.md            実装の入口
    ├── autolog/             Go の CLI（収集・取り込み）
    ├── android/             Android 収集アプリ
    ├── chrome_ext/          Chrome 拡張
    ├── installer/           Windows インストーラー（Inno Setup）
    ├── scripts/             PowerShell スクリプト（設定・取り込み）
    └── tools/               ビルドとリリースの小物（Node）
```

gkill 本体と同じく、ビルドは `package.json` の npm スクリプトから行います。
**Node が要るのはビルドのときだけ**で、動かすのに Node は要りません。

gkill 本体と同じく、実装は `src/` の下に、資料は `documents/reverse/` に置きます。

## src/autolog — Go の CLI

モジュールは `github.com/mt3hr/gkill_autolog/src/autolog`。
`go.mod` はこのディレクトリにあります（gkill 本体が `src/server` に置くのと同じ形）。

CGO は使いません。SQLite は純 Go の実装 (`modernc.org/sqlite`) です。
そのため Android への クロスコンパイルが `CGO_ENABLED=0` だけで通ります。

```
autolog/
├── cmd/autolog/          サブコマンド
│   ├── main.go             エントリポイント。タイムゾーンをここで確定させる
│   ├── cmd_collect.go      collect: 常駐して集める
│   ├── cmd_tray.go         tray: collect と同じ収集をタスクトレイのアイコン付きで（Windows）
│   ├── cmd_setup.go        setup detect / apply: インストーラーが呼ぶ
│   ├── cmd_autostart.go    autostart: タスクの登録・削除・起動・停止（Windows）
│   ├── output.go           ウィンドウなしの exe のログを日ごとのファイルへ出力する
│   ├── assets/autolog.ico  exe とトレイのアイコン
│   ├── cmd_import.go       import: 整理して gkill へ取り込む
│   ├── cmd_sync.go         sync: 取り込みとファイルの送信を1回のログインで行う（Android のアプリが使う）
│   ├── cmd_screenshot.go   screenshot: 1枚撮る
│   ├── cmd_status.go       status: 溜まり具合を見る
│   └── helpers.go          サブコマンド間で共有する小物
├── internal/
│   ├── rawlog/           生ログ。追記専用 SQLite とイベントの型
│   ├── collect/          PC での収集（ウィンドウ・セッション・Wi-Fi 等）
│   ├── winapi/           Win32 API のラッパ
│   ├── linuxapi/         Linux の収集（D-Bus・evdev・X11）
│   ├── shot/             スクリーンショットの撮影と WebP 変換
│   ├── ingest/           Chrome 拡張の受信サーバー (HTTP)。拡張から閲覧・再生を受け取る
│   ├── inbox/            Android の受信フォルダ。収集アプリが置いた JSONL の取り込み
│   ├── normalize/        生ログ → 書き込み候補。ルール処理の中心
│   ├── gkillclient/      gkill の HTTP API クライアント。書き込みの制御もここ
│   ├── ledger/           書き込み履歴
│   ├── upload/           スクリーンショット・音声・写真・GPX を gkill へ送る
│   ├── proclock/         多重起動を防ぐ OS ファイルロック
│   ├── setup/            インストーラーの処理の本体（調べる・設定を書く・つなぐ・タスクを整える）
│   ├── autostart/        タスクスケジューラのタスク（Windows）
│   ├── i18n/             7言語の訳（locales/）と言語の決め方（設定 → OS の言語 → 英語）
│   ├── connect/          設定から gkill への接続を組み立てる（3つの入り方）
│   ├── localgkill/       同じ PC の gkill を API と既存のサブコマンドで整える（端末別の利用者・Auto の rep・スクリーンショット）
│   └── config/           設定とディレクトリの解決
└── schema/
    └── event.schema.json 生ログのスキーマ
```

### プラットフォーム別のファイル

収集のロジックはビルドタグの無いファイルに置き、OS を呼ぶ部分だけを分けています。
`collect` は `platform_windows.go` / `platform_linux.go` / `platform_other.go`、
`shot` は `capture_windows.go` / `capture_linux.go` / `capture_other.go` です。
どちらも対応していないプラットフォームでは「収集しない」「撮らない」実装になります。

**ビルドタグは `linux && !android` と `!windows && (!linux || android)` で書きます。**
Go では `GOOS=android` が `linux` のビルドタグも満たすため、`linux` だけで分けると
Android 向けビルドが Linux の収集を取り込み、Termux の `autolog` が収集を始めてしまいます
（収集は収集アプリの役目）。`npm run vet_android` がこの抜けを検出します。

`linuxapi` は解析・計算だけの純粋な関数にビルドタグを付けません。
`GOOS=linux` のテストはクロスコンパイルでは実行できないため、タグを付けると
Windows の開発機で一度も走らないコードになります。

タイムゾーンの扱いも同じ形です (`timezone_android.go` / `timezone_other.go`)。

### 依存の向き

```
cmd/autolog
    ├→ collect ─→ winapi
    ├→ shot
    ├→ ingest ──┐
    ├→ inbox ───┼→ rawlog
    ├→ normalize┘
    ├→ gkillclient ─→ ledger
    ├→ upload ───→ gkillclient, ledger
    ├→ proclock
    ├→ setup ──→ autostart, connect, localgkill
    ├→ connect ─→ gkillclient
    └→ config ──→ rawlog
```

`normalize` は生ログの型以外に依存しません。純粋なルール処理なので、
入力を並べれば結果が決まり、単体テストが書きやすくなっています。

## src/android — 収集アプリ

パッケージは `com.mt3hr.gkill_autolog`。集めて書き出し、
設定でオンにすると同梱の `autolog` で gkill へ書き込みます。

```
android/app/src/main/java/com/mt3hr/gkill_autolog/
├── AutologApp.kt          Application。異常終了したときの記録を crash.log に残す
├── AutologService.kt      常駐して各収集を回す
├── AutologActivity.kt     全画面に共通の処理（余白、マイクとカメラの使い始め直し）
├── MainActivity.kt        ホーム。録音・収集の開始と停止と、いまの状況
├── RecordSettingsActivity.kt  記録の設定の画面
├── GkillSettingsActivity.kt  gkill への書き込みの設定の画面
├── PermissionsActivity.kt  許可の確認の画面
├── AppPermission.kt       許可の一覧と、いまの設定で要るかの判定
├── BootReceiver.kt        再起動後の再開
├── ExportReceiver.kt      外部から書き出しをさせる入口（取り込みの直前に呼ばれる）
├── ManualRecording.kt     手動録音（画面のボタンと Tasker から）。60分ごとに区切る
├── RecordingReceiver.kt   外部から手動録音を操作させる入口（Tasker が呼ぶ。設定でオンのときだけ）
├── RecordingStopReceiver.kt  録音中の通知の「録音を停止」を受ける（外へは出さない）
├── PhotoReceiver.kt       外部から写真を撮らせる入口（Tasker が呼ぶ。設定でオンのときだけ）
├── Config.kt              設定。端末名は config.env を優先する
├── SharedStorage.kt       /sdcard/gkill_autolog の場所。写真の保存先は config.env で変えられる
├── collect/               各収集（アプリ利用・通知・メディア・システム・撮影・位置情報・録音）
│                          録音は AudioRecorder.kt がマイクを扱うただ1つのクラスで、
│                          定期録音（AudioCollector.kt）も手動録音もこれを通す。
│                          CameraCapture.kt はカメラを扱うただ1つのクラスで、
│                          ロック解除時の撮影（背面→前面）を受け持つ
├── export/                JSONL と GPX の書き出し
├── sync/                  同梱の autolog を実行して gkill へ書き込む（GkillSync.kt）。接続先の保存と URL の確認も
├── model/Event.kt         生ログの1件
└── store/                 書き出すまでの一時保管（イベント・位置情報）
```

画面まわりのリソースは `app/src/main/res/` にあります
（`layout/activity_main.xml`・`activity_gkill_settings.xml`、`values/strings.xml`・`colors.xml`、
ユーザー補助サービスの宣言 `xml/accessibility_service_config.xml`、アイコン）。

## src/chrome_ext — Chrome 拡張

Manifest V3。閲覧したページと、動画・音楽の実再生時間を送ります。

```
chrome_ext/
├── manifest.json         権限と読み込むファイル
├── background.js         Service Worker。閲覧区間の管理と送信
├── content_media.js      各ページで再生を数える
├── shared.js             Service Worker と設定画面が共有する定数
├── options.html          送信先と共有トークンの設定画面
├── options.js
├── i18n.js               画面の文言を chrome.i18n で埋める
├── _locales/             7言語の文言（en がデフォルト）
├── README.md             拡張の設計と注意点
├── background.test.mjs   Service Worker のテスト
├── content_media.test.mjs            計測のテスト
├── content_media_insecure.test.mjs   保護されていないページでの計測のテスト
└── i18n.test.mjs         7言語の文言のキーとプレースホルダがそろっているか
```

テストは Node の標準ランナーで動かします (`npm run test_chrome_ext`)。
chrome API は `chrome.storage` の非同期性を再現したスタブに差し替えます。

Service Worker は随時停止するので、イベントはいったん `chrome.storage` へ積み、
`chrome.alarms` でまとめて送ります。送れた分だけ消します。
積める上限は5000件で、あふれたら古いものから捨てます。

## src/installer — Windows インストーラー

```
installer/windows/
└── autolog.iss         Inno Setup 6 のスクリプト（画面と、autolog.exe の呼び出しだけ）
```

処理は持たず、`autolog setup` と `autolog autostart` を呼ぶだけです（gkill 本体のインストーラーと同じ分け方）。
BOM 付きの UTF-8・CRLF で保存します（`.gitattributes`）。BOM が無いと ISCC が日本語の文言を文字化けさせます。
ビルドは `npm run build_windows_installer`（`build/installer/` に組み立てる。追跡しない）。

## src/scripts — 運用スクリプト

| スクリプト | 用途 |
| --- | --- |
| `_gkill_api.ps1` | 共通処理。gkill の API 呼び出し、設定ファイルの読み書き、パスの解決 |
| `setup_auto_users.ps1` | 端末別ユーザーを作る |
| `set_auto_password.ps1` | 端末別ユーザー共通のパスワードを設定する |
| `set_password.ps1` | 単一ユーザー構成のパスワードを設定する |
| `check_connection.ps1` | gkill へ繋がるか確かめる（書き込まない） |
| `run_collect.ps1` | autolog.env を読み込んで常駐収集を起動する。タスクスケジューラから呼ぶ |
| `run_import.ps1` | 取り込みを実行する。同期スクリプトから呼ぶ |
| `register_tasks.ps1` | タスクスケジューラへ登録する |
| `collect_android_diag.sh` | Android で撮影・取り込みが動かないときの情報を集める |
| `autolog.env.example` | 設定ファイルの雛形 |
| `linux/_autolog.sh` | Linux 側の共通処理。設定の読み込みと実行体の探索 |
| `linux/run_collect.sh` | autolog.env を読み込んで常駐収集を起動する |
| `linux/run_import.sh` | 取り込みを実行する。`--until-now` で「いま」の2分手前まで |
| `linux/install_units.sh` | systemd のユーザーユニットを置いて有効にする |
| `linux/*.service` / `linux/*.timer` | 常駐（ログイン時）と取り込み（毎日 4:00）のユニット |

`.ps1` は UTF-8 (BOM 付き) で保存します。設定ファイルも同じです。
BOM が無いと Windows PowerShell 5.1 が Shift_JIS として読み、
日本語コメントの直後の行がエラーも出ずに読み落とされます。

`.sh` は改行を LF に固定します（`.gitattributes`）。CRLF だと実行できません。
Linux の収集をサービスではなく**ユーザーのユニット**にするのは、
前面ウィンドウとセッションの状態が画面付きのログインセッションからしか
取れないためで、Windows でログオン時のタスクにしているのと同じ理由です。

ビルドはここではなく npm スクリプトが担います。

## src/tools — ビルドとリリースの小物

`package.json` の npm スクリプトから呼ばれます。

| スクリプト | 用途 |
| --- | --- |
| `build_go.mjs` | 指定したプラットフォーム向けに autolog をビルドする |
| `build_apk.mjs` | 収集アプリの APK を作る。バージョンは package.json から決まる |
| `build_windows_installer.mjs` | Windows インストーラーを作る（exe と拡張を揃えて ISCC を呼ぶ） |
| `make_windows_icon.mjs` | exe とトレイのアイコン（`autolog.ico`）を作る |
| `__tests__/` | 上の小物とインストーラーのテスト（`npm run test_tools`） |
| `verify_release_artifacts.mjs` | 成果物が狙ったプラットフォーム向けか、配布物に余計なものが無いかを、中身を見て確かめる |
| `run_test_suite.mjs`・`attestation.mjs` | テストを1種類実行し、通ったことを作業ツリーの内容と結び付けて記録する |
| `verify_release_gate.mjs` | 公開してよい状態か（変更なし・全テスト・CI・Nightly）を調べる |
| `package_release.mjs` | 公開する zip と APK を作る |
| `license_getter.mjs` | 依存のライセンスの一覧 `LICENSES_DEPENDENCE` を作る |

### 成果物の中身を必ず確かめる

クロスコンパイルは設定を1つ間違えるだけで、中身が別プラットフォームの
バイナリのまま出来上がります。実際、Windows 上で NDK の clang を指定したときに
Android 向けのつもりが Windows のバイナリ (MZ) になったことがあります。
ファイル名では気づけないので、`verify_release_artifacts.mjs` が
先頭バイトから形式と CPU を読んで検査します。

## 実行時に作られるもの

リポジトリには入りません。

```
$AUTOLOG_HOME/                デフォルトは %LOCALAPPDATA%\gkill_autolog（Linux は $HOME/.gkill_autolog）
├── raw.db                    生ログ（追記専用）
├── ledger.db                 書き込み履歴
├── url_denylist.txt          URLog にしない URL のパターン
├── notification_denylist.txt Kmemo にしない通知のパターン
├── ingest_token.txt          Chrome 拡張との共有トークン
├── collect.lock              収集の多重起動防止（残っていても無害。消さなくてよい）
├── import.lock               取り込みの多重起動防止（同上）
├── screenshots/              撮影した画像の保存先
└── logs/                     実行ログ
```

ビルドの成果物は `release/` に出ます。

```
release/
├── windows_amd64/autolog.exe
├── linux_amd64/autolog, linux_arm64/autolog, linux_arm/autolog
├── android_arm64/autolog     Termux で使う
├── android_apk/gkill_autolog.apk
└── 公開するファイル（npm run release だけが作る。一覧は package_release.mjs の releaseArtifacts）
```

中身は `verify_release_artifacts.mjs` が検査します。

Android では共有ストレージも使います。

```
/sdcard/gkill_autolog/
├── config.env                設定（収集アプリと autolog の両方が読む）
├── crash.log                 収集アプリが異常終了したときの記録。ホームの「詳しい状況を表示」にも末尾が出る
├── audio/                    録った音声 (.m4a)。dvnf が AutoAudio へ転送する
├── events/                   収集アプリが置く JSONL。autolog が読んで消す
├── gpslog/                   日別の GPX。dvnf が GPSLogs へ転送する
├── screenshots/              撮影した画像の保存先
├── tpulr/                    ロック解除時に背面で撮った写真 (.jpg)。dvnf が TPULR へ転送する
└── tpulf/                    ロック解除時に前面で撮った写真 (.jpg)。dvnf が TPULF へ転送する
```

生ログと位置情報の本体は共有ストレージに置きません。
アプリ専用領域の `autolog_raw.db` と `autolog_gps.db` にあります。
共有ストレージは FUSE で、複数プロセスから SQLite を開くとロックが働かないためです。

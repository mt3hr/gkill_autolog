# テストと検証

## 単体テスト

```powershell
cd src\autolog
go test ./...
```

全部のテストをまとめて実行するなら、リポジトリの直下で次を実行します。

```powershell
npm test
```

Android アプリの単体テストは、接続先の URL の条件・結果の読み取り・設定・7言語の文言のそろいを確かめるものです。
収集そのものの確認は後述の「実機での確認」で行います。

| パッケージ | 何を検証しているか |
| --- | --- |
| `normalize` | **最重要。** 閾値・結合・除外の境界値と、バッチをまたぐ持ち越し・重複排除、収集する対象を止めた日（種別が丸ごと無い・止めるときの `collector_stop` で区間が閉じる） |
| `rawlog` | 同じイベントを二度追記しても増えないこと、時刻の保存形式と文字列としての並び順、端末名の書式、持ち越しの保存と読み込み |
| `gkillclient` | 応答の `errors` の扱い、セッション切れの再試行、失敗の記憶 |
| `inbox` | Android の受信フォルダ。JSONL の取り込み、書きかけの無視、正しく読めない行の扱い、行長の上限 |
| `ingest` | Chrome 拡張の受信サーバー。認証と、同じイベントを二度受けても増えないこと、CORS、本文の上限、経路の振り分け |
| `ledger` | 書き込み済みの記録と、元イベントの包含判定 |
| `config` | 設定の優先順位、BOM 付きファイルの読み込み、撮影間隔の丸め |
| `shot` | 撮影の区切りの計算と、ファイル名が衝突しないこと |
| `collect` | 停止時の書き出しがロック待ちで期限切れしないこと、接続状態の取り直し、ウィンドウの状態遷移、未終了セッションの補完 |
| `proclock` | 多重起動を防ぐファイルロックの取得と解放 |
| `setup` | 導入の手順の順序（確かめてから止める）と、何度実行しても同じ結果になること、手動で入れた環境からの引き継ぎ（端末名・取り込み先）、`config.env` の書き換え |
| `autostart` | タスクの XML、穏やかな停止と最後の手段の強制終了、手動で登録したタスクに触らないこと |
| `localgkill` | 端末別の利用者の用意の順序・何度実行しても同じ結果になること・既存の rep を消さないこと・`Auto` の名前、API の `errors` の読み方、スクリーンショットの mtime |
| `cmd/autolog` | 上限が処理済みの位置に届かない取り込みが何もしないこと、ウィンドウなしのログの日ごとの切り替え |
| `winapi` | 構造体の大きさとオフセットが Win32 の定義と合っていること（Windows のみ） |
| `linuxapi` | `.desktop` の解析、sysfs の判定、evdev のイベント分類、`GetImage` の横長の領域への分割、ロック状態の重複排除。**ビルドタグを付けていないので Windows の開発機でも実行されます** |

Chrome 拡張のテストと、ビルド用の補助ツール・インストーラーのテストは Node の標準ランナーで別に実行します。

```powershell
npm run test_chrome_ext
npm run test_tools
```

同じ検査を、push と PR のたびに GitHub の CI（`.github/workflows/ci.yml`）が Ubuntu と Windows で実行します。
依存の既知の脆弱性は、毎日の Nightly（`nightly.yml`）が調べます。

インストーラーを実際に入れて試すときは、隠し引数で本番と分けます（`/AUTOLOGHOME=`・`/TASKPREFIX=`・`/INPUTFILE=`。
使い方は `src/installer/windows/autolog.iss` の先頭）。Git Bash から渡すと `/VERYSILENT` などがパスに書き換えられるので、PowerShell から起動します。

### normalize のテストが要になる理由

何を残すかはすべてこのパッケージで決まります。
外部に依存しないので、入力を並べれば結果が決まり、境界値を正確に検証できます。

過去に見つかった不具合の例です。いずれもテストで再現できました。

- 割り込みが2回続くとウィンドウの結合に失敗する
- 動画サイトの URL が、ブラウザ経路とメディア経路の両方から記録される
- 常時つないだままの機器があると、処理カーソルが永久に止まる
- 自動再生で次へ進んだ動画が、題名が同じというだけで1本にまとまる
- 読み直した接続イベントで、終了が開始より前の区間ができる
- 結合と重複排除がバッチの切れ目で切れ、区間が割れる・同じ通知が2件になる

## 本番を汚さない検証

**本番の gkill に対して試さないでください。** 別のホームディレクトリと
別のポートで gkill を起動して検証します。

### 検証用サーバの立て方

```powershell
# 1. 検証用のバイナリをビルドする（本番のバイナリを上書きしないよう別名で）
cd <gkill のリポジトリ>\src\server
go build -o <作業用ディレクトリ>\gkill_server_verify.exe .\gkill\main\gkill_server

# 2. 別のホームと別のポートで起動する
<作業用ディレクトリ>\gkill_server_verify.exe `
    --gkill_home_dir <作業用ディレクトリ>\gkill_verify `
    --address 127.0.0.1:19998 --disable_tls
```

`--address` は設定ファイルの値を書き換えない実行時の指定なので、本番に影響しません。

### 初回のアカウント設定

管理者アカウントは初回起動で作られますが、**デフォルトのリポジトリは作られません。**

`curl` は使いません。Windows PowerShell 5.1 では `curl` が `Invoke-WebRequest` の
別名で、`-X` や `-d` が通らないためです。リポジトリの共通処理を読み込んで呼びます
（`Invoke-GkillApi` は本文を UTF-8 のバイト列で送るので 5.1 でも化けません）。

```powershell
. .\src\scripts\_gkill_api.ps1

# reset_token を取り出す（初回起動時にアカウントDBへ入っている）
sqlite3 <作業用ディレクトリ>\gkill_verify\configs\account.db `
    "select USER_ID, PASSWORD_RESET_TOKEN from ACCOUNT;"

# パスワードを設定する
Invoke-GkillApi 'http://127.0.0.1:19998' '/api/set_new_password' @{
    user_id = 'admin'; reset_token = '<トークン>'
    new_password_sha256 = '<64桁>'; locale_name = 'ja'
}
```

端末別ユーザーは `/api/add_user` に `do_initialize: true` で作ります。
このときデフォルトのリポジトリも作られます。

```powershell
$admin = Invoke-GkillApi 'http://127.0.0.1:19998' '/api/login' @{
    user_id = 'admin'; password_sha256 = '<64桁>'; locale_name = 'ja'
}
Invoke-GkillApi 'http://127.0.0.1:19998' '/api/add_user' @{
    session_id = $admin.session_id; do_initialize = $true; locale_name = 'ja'
    account_info = @{ user_id = 'myuser_auto_Laptop'; is_admin = $false; is_enable = $true }
}
```

作ったユーザーのパスワードも、`account.db` の `PASSWORD_RESET_TOKEN` を使って
同じ `/api/set_new_password` で設定します。

**応答の `errors` を必ず見てください。** gkill は HTTP 200 でも失敗を返し、4xx/5xx のときも理由は本文にしかありません
（`Get-GkillError $response` で1行にまとまります）。

### 取り込みの検証

```powershell
# 生ログを検証用にコピーしてから試す
$env:AUTOLOG_HOME = '<作業用ディレクトリ>\autolog_verify'
$env:GKILL_BASE_URL = 'http://127.0.0.1:19998'

.\autolog.exe import --dry-run --until-now   # 発行予定を見る
.\autolog.exe import --until-now             # 実際に書く
.\autolog.exe import --until-now             # 2回目は0件になるはず
```

確認すること。

1. 件数と時刻が生ログと一致するか
2. `create_app` が `gkill_autolog`、`create_device` が端末名になっているか
3. 端末ごとに正しいユーザーへ書き分けられているか
4. 2回実行しても増えないか（書き込み履歴が働いているか）
5. URLog を書いたとき、gkill から外向きの通信が1件につき1回だけか

書き込まれた内容は SQLite を直接見るのが確実です。

```powershell
sqlite3 <gkill_verify>\datas\<ユーザー>\TimeIs.db `
    "select CREATE_APP, CREATE_DEVICE, TITLE, START_TIME from TIMEIS;"
```

### Android のアプリからの書き込みの検証

エミュレーターから検証用サーバへは `adb reverse tcp:19998 tcp:19998` でつなぎ、
アプリには `http://localhost:19998` を入れます。

**x86_64 のエミュレーターでは、配布する APK の書き込みは試せません。** 同梱した arm64 の `autolog` が起動しないためです。
次のどちらかで試します。

- 64bit ARM の実機で、検証用サーバを接続先にする
- x86_64 の `autolog` を NDK の clang で作り、`jniLibs/x86_64/libautolog.so` に置いた**検証専用の APK** を作る。
  SQLite のライブラリの x86_64 版は、Android がアプリに許していない古いシステムコール（`lstat` など）を呼ぶので、
  `modernc.org/libc` のコピーを直し、`go build -modfile` で差し替える必要がある。
  終わったら `node src/tools/build_apk.mjs embed` で元に戻す

確認すること: 全種類が入るか・2回目は0件か・送信の途中で強制終了しても二重にならないか・
オフに戻すと生ログが共有フォルダへ戻るか・logcat にパスワードのハッシュが出ていないか。

### 後片付け

検証用サーバは必ず止めてください。本番のポートが空いていることも確かめます。

```powershell
Get-Process gkill_server_verify -ErrorAction SilentlyContinue | Stop-Process -Force
Get-NetTCPConnection -State Listen -LocalPort 9999 -ErrorAction SilentlyContinue |
    Select-Object OwningProcess
```

`-ErrorAction SilentlyContinue` を付けるのは、本番の gkill を止めているときに
「待ち受けが無い」だけで赤いエラーが出て、失敗と紛らわしいためです。
何も出なければ本番のポートは空いています。

## PowerShell スクリプトの検証

**Windows PowerShell 5.1 で確認してください。** 7 では起きない問題があります。

```powershell
powershell.exe -NoProfile -File .\src\scripts\check_connection.ps1
```

`-File` で起動することにも意味があります。5.1 ではこの起動方法のときだけ
param ブロックの `$PSScriptRoot` が空になります。タスクスケジューラも `-File` を使います。

詳しくは [dev-setup.md](dev-setup.md) を参照してください。

## 実機での確認

### 収集が動いているか

```powershell
.\autolog.exe status                    # 種別ごとの件数と処理カーソル
.\autolog.exe status --since 1h --dump  # 直近1時間のイベントの中身
```

Chrome 拡張が届いているかは `browser_view` と `media_play` の件数で分かります。

### Android

```sh
# 生ログが取り込まれているか
ls /sdcard/gkill_autolog/events/

# 録音が置かれているか (.m4a.tmp が残っていないことも見る)
ls -l /sdcard/gkill_autolog/audio/

# ロック解除時の写真が置かれているか (.jpg.tmp が残っていないことも見る)
ls -l /sdcard/gkill_autolog/tpulr/ /sdcard/gkill_autolog/tpulf/

# 取り込まれているか
ls -la ~/gkill/datas/<プレフィックス><端末名>/

# 転送されているか
ls "$(gkill_server dvnf get)" | grep Auto
```

記録する種類を切り替えたときは、書き出した JSONL の `event_type` で確かめます。

```sh
# 書き出させてから中身を見る
am broadcast --user 0 -f 0x20 -n com.mt3hr.gkill_autolog/.ExportReceiver
grep -o '"event_type":"[^"]*"' /sdcard/gkill_autolog/events/*.jsonl | sort | uniq -c
```

**`session` は常に出ます。** 切り替えを置いていないためで、これが出なくなったら
どこかに不具合があります。アプリ利用をオフにして Chrome 履歴をオンにしたときに
`browser_view` が消えないことも見てください（前面区間の照らし合わせに使う情報が
残っているかの確認になります）。

録音は再起動のあとが要点です。**ほかの記録が自動で戻ること**を先に確かめます。
戻らなければ、マイクのフォアグラウンドサービスの失敗でサービスごと終了しています。
音声は止まっていて構いません（Android の制約）。アプリを開いて
ホームの表示が `音声: 録音中` に変われば正しい動きです。

手動録音は、外部からの操作をブロードキャストで確かめます。
設定の「外部アプリ（Tasker など）からの録音操作を受け付ける」がオフのうちは断られ、
オンにすると始まり、もう一度で止まります。画面を消した状態でも録れることを見てください。

```sh
# 結果コード 1 が受け付けた、0 が断った（理由は data に出る）
am broadcast -a com.mt3hr.gkill_autolog.TOGGLE_RECORDING -n com.mt3hr.gkill_autolog/.RecordingReceiver

# <端末名>_<日時>_manual.m4a ができ、mtime が録り始めた時刻になっているか
stat -c '%y %n' /sdcard/gkill_autolog/audio/*_manual.m4a
```

再起動のあと、アプリを開く前に呼ぶと `マイクを使える状態ではありません` で断られます。
これは正しい動きです。アプリを一度開けば（Tasker の起動タスクで開かせてもよい）受け付けます。
起動タスクでアプリを開かせたときは、書き出した JSONL に `collector_start` が
1回だけ出ていることも見てください（画面からの開始と BootReceiver からの開始が重なっても、
二重に始めない）。

区切りの継ぎ目は60分待たないと出ません。確かめるときは `ManualRecording.kt` の
`CHUNK_MINUTES` を一時的に 1 にしたビルドで見て、戻してからコミットします。

ロック解除時の撮影は、カメラの許可を与えて設定をオンにし、保存してから
画面を消して解除します。見るところは5つです。

```sh
# 2枚（背面・前面）増え、mtime が撮った時刻になっているか
stat -c '%y %n' /sdcard/gkill_autolog/tpulr/*.jpg /sdcard/gkill_autolog/tpulf/*.jpg

# 結果コード 1 が受け付けた、0 が断った（設定がオフのうちは断られる）
am broadcast -a com.mt3hr.gkill_autolog.TAKE_PHOTO -n com.mt3hr.gkill_autolog/.PhotoReceiver

# 失敗の理由はここに出る
adb logcat -s AutologCamera
```

1. **解除の直後にすぐ操作できること。** 画面を占有していたら ImageReader 以外の
   出力が混ざっています（Tasker 版の問題がそのまま戻ってきます）
2. 「記録の設定」のプルダウンに、その端末が実際に撮れる大きさが並ぶこと。
   初めて開いたときは 1280x1920 に最も近いものが選ばれます
3. 最短間隔を 5 分にして保存し、続けて2回解除すると2回目では増えないこと
4. 再起動の直後に解除しても撮れないこと（音声と同じ制約。正しい動き）。
   アプリを開くと `写真: 休止中（アプリを開くと再開します）` が待機中に変わり、
   次の解除から撮れること
5. カメラアプリを開いたまま解除しても異常終了せず、ホームに失敗の理由が出ること

保存先を `config.env` で変えたときは、ホームの「詳しい状況を表示」の `写真(背面):` の行が
その場所に変わり、次の解除でそこへ書かれることを見てください
（同期スクリプトの glob も揃えること）。

書き出したファイルは取り込み後に消えます。
`events/` が空なら、渡すものが無いか、まだ書き出していないかのどちらかです。

撮影や取り込みが動かないときは、切り分け用の情報をまとめて集められます。

```sh
sh src/scripts/collect_android_diag.sh   # /sdcard/gkill_autolog_diag.txt に出る
```

**中身を見てから渡してください。** アプリ名や通知の断片がログに含まれることがあります。

## やってはいけないこと

- **本番の gkill に対して取り込みを試す。** 消すのが面倒です
- **`update_user_reps` を手動で呼ぶ。** 全件置換なので既存のリポジトリ設定が飛びます
- **確認スクリプトを繰り返す。** ログインは IP ごとに 15 分で 10 回までです

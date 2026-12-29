# 導入と運用

各端末が自分で集め、自分の gkill へ取り込みます。端末をまたぐ転送はしません。

このページでは端末名を `Laptop`（PC）と `Phone`（Android）、
gkill の利用者名を `myuser` として書きます。実際の値に読み替えてください。

## PC (Windows) をインストーラーで入れる

Windows はインストーラー（`gkill_autolog_setup_<バージョン>.exe`）で入れられます。利用者ごとに入るので管理者権限は要りません。
ビルドもタスクの登録も設定ファイルの手書きも要りません。[GitHub の Releases](https://github.com/mt3hr/gkill_autolog/releases/latest) からダウンロードします
（自分で作るなら `npm run build_windows_installer`）。

署名していないので、SmartScreen の警告が出たら「詳細情報」→「実行」で進めます。

### 入れる

インストーラーを実行し、種類を選びます。

| 種類 | すること |
|---|---|
| クイック（おすすめ） | この PC の gkill に端末別の専用利用者を作って記録を取り込み、ふだんの利用者から見えるようにします。全部の記録を集めます。出る画面は gkill の管理者のパスワードだけです |
| カスタム | 接続先の gkill・取り込み先・集める記録・収集の設定を決めます |

カスタムで決めること:

- **接続先の gkill:** この PC の gkill か、別の PC の gkill（URL を入れます。自己署名の証明書を許可するかも選べます）
- **取り込み先:**

  | 取り込み先 | 記録の見え方 | 要るもの |
  |---|---|---|
  | 端末別の専用利用者（デフォルト） | 端末ごとの利用者（`<ふだんの利用者>_auto_<端末名>`）に分かれ、ふだんの利用者からは `Auto` で始まる読み取り専用の rep（`AutoTimeIs_<端末名>` など）として見えます | この PC の gkill なら管理者のパスワード（下）。別の PC の gkill なら、下の「[共通の準備](#共通の準備)」で作ったプレフィックスと共通のパスワード |
  | 今ある利用者 | ふだんの記録と同じ所に並びます。どの端末の記録かは記録の端末名で見分けます | その利用者のパスワード。スクリーンショットは gkill へ取り込みません |

- **集める記録:** アプリの利用・Wi-Fi・Bluetooth・充電・スクリーンショット・Chrome の閲覧・Chrome の再生（デフォルトは全部）。
  端末を使っていた時間は外せません（ほかの記録を区間へまとめる基準になります）。
  Wi-Fi の接続先の名前は、Windows の「位置情報」の許可が無いと空になります
- **収集の設定:** 端末名・利用時間のタイトル・スクリーンショットの間隔・毎日の取り込みの時刻・Chrome の受信ポート

#### この PC の gkill に端末別の専用利用者を作るとき

インストーラーは gkill 本体に手を入れず、gkill の DB も直接は読みません。起動中の gkill の API に
**管理者で1回だけ入り**、次のことをします（管理者のパスワードは保存しません）。

1. 端末別の専用利用者を作り、乱数のパスワードを決めます（autolog だけが sha256 で持ちます）
2. autolog が書く4種別（TimeIs・URLog・Kmemo・タグ）の書き込み先を `Auto<種別>_<端末名>.db` にします。
   gkill は rep の名前をファイル名から付けるので、これで rep の名前が `Auto` で始まります
3. ふだんの利用者に、同じファイルを指す読み取り専用の rep と、スクリーンショットのフォルダの rep
   （`AutoScreenshot_<端末名>`）を足します。今ある rep は消しません。同じファイルを指す rep が既にあれば足しません

ふだんの利用者は、gkill にパスワードなしで入る利用者（gkill のクイックインストールの利用者）です。
そういう利用者がいなければ、カスタムの「記録を見せる利用者」に利用者 ID を入れてください。

**管理者のパスワードが分からないとき**（gkill をクイックインストールで入れたときは誰も知りません）は
「分からない」を選びます。gkill の既存の `gkill_server reset_password` で管理者のパスワードを無効にし、
誰も知らない乱数に再設定してから入ります（クイックインストールの直後と同じ状態に戻ります）。
後で gkill の管理画面にログインするときは、gkill のフォルダで `gkill_server reset_password admin` を実行して再設定してください。

一度整えた後に「設定を変える」で集める記録などを変えるだけなら、管理者のパスワードは要りません（gkill には触りません）。

### 入れた後

- **常駐はタスクトレイです。** 黒いコンソール画面は出ません。ログオンのたびに自動で起動します。
  アイコンのメニューから、状況を見る・今すぐ取り込む・設定を変える・ログのフォルダを開く・収集を止める、ができます
- **取り込みは毎日、決めた時刻に自動で行います。** その時刻に PC が止まっていたら、次に起動したときに行います。
  この PC の gkill の端末別の専用利用者なら、スクリーンショットも続けて取り込みます
  （`AutoScreenshot_<端末名>` のフォルダへ撮影時刻のまま転送し、gkill の既存の `gkill_server idf` で登録します）
- **Chrome 拡張は、完了画面のボタンで拡張のフォルダと Chrome の拡張機能の画面を開きます。**
  デベロッパーモードを入れ、「パッケージ化されていない拡張機能を読み込む」でそのフォルダを選びます。
  受信サーバーの URL とトークンは拡張が自動で読むので、貼り付けは要りません

| 保存場所 | 中身 |
|---|---|
| `%LOCALAPPDATA%\Programs\gkill_autolog\` | `autolog.exe`・ウィンドウなしの `autologw.exe`・`chrome_ext\`・設定を変えるための `autolog_setup.exe` |
| `%LOCALAPPDATA%\gkill_autolog\`（`$AUTOLOG_HOME`） | 記録（`raw.db`・`ledger.db`）・設定（`config.env`）・`logs\`・`screenshots\` |

タスクは `gkill_autolog_tray`（ログオン時に常駐）と `gkill_autolog_import`（毎日の取り込み）の2つです。

### 設定を変える

トレイの「設定を変える」か、インストーラーをもう一度実行して「設定を変える」を選びます。
入れたときと同じ画面が、今の設定で埋まって出ます。終わると収集を起動し直します。

- **端末名は変えられません。** 変えると、それまでの記録と別の端末として分かれます
- **取り込み先を変えても、取り込み済みの記録は移りません。** 変えた後に取り込む分から新しい取り込み先へ入ります。二重にもなりません

同じバージョンをもう一度実行すると「修復」、新しいバージョンなら「更新」です。設定はそのまま引き継ぎます。

### 手動で入れた環境から移る

下の「[PC (Windows) を手動で入れる](#pc-windows-を手動で入れる開発者向け)」で入れた環境にインストーラーを使うと、
登録済みのタスク（`gkill_autolog_collect`・`gkill_autolog_import`）と、それが読む `autolog.env` を見つけて、
端末名と取り込み先をそのまま初期値にします。端末名が変わると記録が別の端末として分かれるためです。
入れ終わると古いタスクは消え、新しいタスクに置き換わります。

同期スクリプトが `run_import.ps1` を呼んでいるなら、呼ぶのをやめるか、
`AUTOLOG_EXE` をインストールした `autolog.exe` へ向けてください。

### アンインストール

Windows の「インストールされているアプリ」か、インストーラーの「アンインストール」から外します。
タスクを止めて消し、記録（`%LOCALAPPDATA%\gkill_autolog\`）を消すかを聞きます（デフォルトは残します）。
gkill 側の利用者と閲覧の設定には触りません。Chrome 拡張は Chrome の拡張機能の画面から外してください。

## 共通の準備

インストーラーで入れる Windows では、この準備は要りません（別の PC の gkill へ端末別の専用利用者で取り込むときだけ要ります）。

### 1. gkill に端末別ユーザーを作る

gkill の追加 API は書き込み先リポジトリを指定できないため、
端末ごとに書き分けるにはユーザーを分けます。

**gkill は端末ごとに別インスタンスです。** その端末の gkill に作ってください。
他の端末の gkill に作っても、その端末からは使えません。

ユーザー名は `<プレフィックス><端末名>` です。端末名は
`gkill_server dvnf get` が返すディレクトリ名と揃えます。

**PC (Windows) の gkill には、付属のスクリプトを使います。**

```powershell
.\src\scripts\setup_auto_users.ps1 -AdminUser admin -UserPrefix myuser_auto_ -Devices Laptop
```

`-AdminUser` には gkill の管理者アカウント名を渡します（必須。省略すると
文脈の無いプロンプトが出ます）。パスワードは実行中に聞かれ、画面には出ません。
ほかに PATH に通った `sqlite3.exe` が要ります
（既存のアカウントと発行済みのリセットトークンを `account.db` から直接読むため）。
`do_initialize` でデフォルトのリポジトリも作られるので、保存場所はデフォルトのままで構いません。

**Android (Termux の gkill) では、このスクリプトは使えません。**
PowerShell と PC 側の `account.db` を前提にしているためです。`-BaseUrl` で
Termux の gkill を指しても、リセットトークンは PC 側の DB から読むので成立しません。
Termux 側では次のように API を直接呼びます（`curl` は本物なのでそのまま使えます）。

```sh
# 1. 管理者でログインして session_id を得る
curl -sk -X POST "$BASE/api/login" -H 'Content-Type: application/json' \
  -d '{"user_id":"admin","password_sha256":"<64桁>","locale_name":"ja"}'

# 2. 端末別ユーザーを作る（デフォルトのリポジトリも一緒に作られる）
curl -sk -X POST "$BASE/api/add_user" -H 'Content-Type: application/json' \
  -d '{"session_id":"<session_id>","do_initialize":true,"locale_name":"ja",
       "account_info":{"user_id":"myuser_auto_Phone","is_admin":false,"is_enable":true}}'

# 3. 発行されたリセットトークンでパスワードを設定する
sqlite3 ~/gkill/configs/account.db \
  "select USER_ID, PASSWORD_RESET_TOKEN from ACCOUNT;"
curl -sk -X POST "$BASE/api/set_new_password" -H 'Content-Type: application/json' \
  -d '{"user_id":"myuser_auto_Phone","reset_token":"<トークン>",
       "new_password_sha256":"<64桁>","locale_name":"ja"}'
```

`$BASE` はその端末の gkill（例 `https://127.0.0.1:9999`）です。
**応答が HTTP 200 でも `errors` が入っていることがあります。** 必ず中身を見てください。
逆に 4xx/5xx でも、理由（`error_code`）は本文の `errors` にしか入っていません。
`curl` で確かめるときは `-i` を付けてステータスと本文の両方を見てください。
また **ログインは IP ごとに 15 分で 10 回まで**（gkill v1.1.15 からは、成功したログインは数えません）なので、
失敗しても続けて呼び直さないでください。

### 2. 閲覧用の設定を追加する

普段使っている gkill のユーザーから見えるように、リポジトリを追加します。
**読み取り専用**（`use_to_write` はオフ）にしてください。
オンにすると同じ種別の書き込み先が二重になり、gkill が起動時にエラーになります。

| 種別 | ファイル |
| --- | --- |
| timeis | `$HOME/Kyou/AutoTimeIs_*.db` |
| urlog | `$HOME/Kyou/AutoURLog_*.db` |
| kmemo | `$HOME/Kyou/AutoKmemo_*.db` |
| tag | `$HOME/Kyou/AutoTag_*.db` |
| directory | `$HOME/Kyou/AutoScreenshot_*` |
| directory | `$HOME/Kyou/AutoAudio_*`（Android の録音を使う場合） |
| directory | `$HOME/Kyou/TPULR_*`・`$HOME/Kyou/TPULF_*`（Android のロック解除時の撮影を使う場合） |

## PC (Windows) を手動で入れる（開発者向け）

作業ツリーからビルドして、PowerShell のスクリプトでタスクを登録する入れ方です。
ふだんは上の「[PC (Windows) をインストーラーで入れる](#pc-windows-をインストーラーで入れる)」を使ってください。

### 設定ファイル

`src/scripts/autolog.env.example` を `autolog.env` としてコピーし、値を埋めます。
**UTF-8 (BOM 付き)** で保存してください。

```
AUTOLOG_DEVICE=Laptop
AUTOLOG_USAGE_TITLE=Windows利用
GKILL_BASE_URL=https://127.0.0.1:9999
GKILL_INSECURE=true
GKILL_AUTO_USER_PREFIX=myuser_auto_
GKILL_AUTO_PASSWORD_SHA256=
```

スクリーンショットの撮影間隔を変えたいときは次の1行を足します。
省略すると1時間（毎時00分）です。`1h` `30m` `15m` のように書き、
単位を書かなければ秒として読みます。10秒〜24時間の範囲へ丸められます。

```
AUTOLOG_SCREENSHOT_INTERVAL=15m
```

autolog.env は `run_collect.ps1` / `run_import.ps1` が読み込みます。
古い登録（autolog.exe を直接起動するタスク）のままだと常駐収集には反映されないので、
変えても反映されない場合は `register_tasks.ps1` を実行し直してください。

一度だけ試すなら `autolog collect --screenshot-interval 15m` でも指定できます。
フラグのほうが設定ファイルより優先されます。撮影そのものを止めるのは
`--no-screenshot` です。

パスワードは対話で設定します。平文は書きません。

```powershell
.\src\scripts\set_auto_password.ps1
```

全ユーザーにログインできることを確かめてから保存します。
間違ったまま保存して、取り込みが気づかれないまま失敗し続けるのを防ぐためです。

### ビルドと確認

```powershell
npm run build
.\src\scripts\check_connection.ps1        # 書き込まない
.\src\scripts\run_import.ps1 -DryRun -UntilNow
```

### 常駐と定期実行

```powershell
.\src\scripts\register_tasks.ps1 -WhatIfOnly   # 内容の確認
.\src\scripts\register_tasks.ps1
.\src\scripts\register_tasks.ps1 -Unregister   # 消すとき
```

`gkill_autolog_collect`（ログオン時に常駐）と
`gkill_autolog_import`（毎日4:00）の2つが作られます。管理者権限は要りません。

収集はサービスではなくログオン時のタスクにします。
前面ウィンドウとセッションの状態は、対話セッションに属するプロセスからしか取れません。

同期スクリプトから取り込みを呼んでいるなら、`gkill_autolog_import` は不要です。

### 同期スクリプトへの組み込み

gkill の同期スクリプトに、取り込みと運搬を足します。

```powershell
# 自動操作ログを取り込む。失敗しても以降の同期は続ける。
& "$HOME/Git/gkill_autolog/src/scripts/run_import.ps1" -UntilNow
if ($LASTEXITCODE -ne 0) { echo "取り込みに失敗しました。次回やり直されます。" }

# 端末別ユーザーの rep を転送する。端末名はアカウント名から取り出す。
Get-ChildItem (Join-Path $HOME "gkill/datas") -Directory -Filter "myuser_auto_*" | ForEach-Object {
    $auto_device = $_.Name -replace '^myuser_auto_', ''
    foreach ($auto_db in 'TimeIs', 'URLog', 'Kmemo', 'Tag') {
        $auto_src = Join-Path $_.FullName "$auto_db.db"
        if (Test-Path $auto_src) {
            gkill_server dvnf copy -f --device $auto_device $auto_src "Auto$auto_db.db"
        }
    }
}

# スクリーンショット
gkill_server dvnf move '$LOCALAPPDATA/gkill_autolog/screenshots/*.webp' AutoScreenshot
gkill_server idf (gkill_server dvnf get AutoScreenshot)
```

## PC (Linux) の導入

Windows と同じものを収集します。取れるものはデスクトップ環境によって違い、
取れないものは起動時に警告が出ます。

### 設定ファイル

`src/scripts/autolog.env.example` を `autolog.env` としてコピーして値を埋めます。
Windows と同じ項目に加えて、必要なら次を足します。どれもデフォルトは空で、
空なら環境から手段を導きます。

```
AUTOLOG_USAGE_TITLE=Linux利用

# GNOME・KDE の Wayland では前面ウィンドウを取る標準の手段が無い。
# 前面ウィンドウを1行の JSON で出すコマンドを与えると記録できる。
# {"app_name":"...","app_display_name":"...","window_title":"...","pid":123}
AUTOLOG_LINUX_WINDOW_COMMAND=

# 入力の観測手段。auto / evdev / x11 / none
AUTOLOG_LINUX_INPUT_METHOD=auto

# 撮影の手段。auto / x11 / command / portal
AUTOLOG_LINUX_SCREENSHOT_METHOD=auto
# 画面を撮って {} のパスへ書くコマンド。{} が無ければ標準出力から読む。
AUTOLOG_LINUX_SCREENSHOT_COMMAND=
```

### 入力を読む権限

操作（クリック・ホイール・キー入力）の観測には `/dev/input/event*` を読む権限が要ります。

```bash
sudo usermod -aG input "$USER"
```

入り直すと有効になります。入れない場合、X11 なら画面の状態を見る方法に切り替えますが、
**ホイールだけの操作を取りこぼします**（スクロールだけでページを読んだ時間が
「操作が無かった」ことになります）。Wayland では退避手段が無いので、
アプリ利用は記録されません。

### Wayland で撮る

Wayland にはクライアントから画面を読む標準の手段がありません。
`grim`（wlroots 系）・`spectacle`（KDE）・`gnome-screenshot`（GNOME）が
PATH にあれば自動で使います。無ければ `AUTOLOG_LINUX_SCREENSHOT_COMMAND` を設定します。

### ダウンロードかビルドと確認

[GitHub の Releases](https://github.com/mt3hr/gkill_autolog/releases/latest) から `linux_amd64_gkill_autolog_<バージョン>.zip`
（ARM は `linux_arm64_` / `linux_arm_`）をダウンロードし、動かし続ける場所で展開します。
このページの `./src/scripts/linux/...` は、展開した `gkill_autolog` フォルダの中で実行します。
設定ファイルは、同じフォルダの `src/scripts/autolog.env.example` を `src/scripts/autolog.env` にコピーして書きます。
ソースから動かすなら、`npm run build_linux_amd64` でビルドします。

```bash
./src/scripts/linux/run_import.sh --dry-run --until-now
```

### 常駐と定期実行

```bash
./src/scripts/linux/install_units.sh --dry-run   # 内容の確認
./src/scripts/linux/install_units.sh
./src/scripts/linux/install_units.sh --uninstall # 消すとき
```

`gkill-autolog-collect.service`（ログイン時に常駐）と
`gkill-autolog-import.timer`（毎日 4:00）が作られます。管理者権限は要りません。

収集はシステムのサービスではなく**ユーザーのユニット**にします。
前面ウィンドウとセッションの状態は、画面付きのログインセッションに
属するプロセスからしか取れません。

```bash
systemctl --user status gkill-autolog-collect.service
journalctl --user -u gkill-autolog-collect.service -f
```

起動直後のログに、どの手段が選ばれたかと、取れないものの警告が出ます。
同期スクリプトから取り込みを呼んでいるなら、タイマーは要りません。

## Chrome 拡張

Windows をインストーラーで入れたなら、`%LOCALAPPDATA%\Programs\gkill_autolog\chrome_ext` を読み込みます
（完了画面のボタンで開けます）。受信サーバーの URL とトークンは拡張が自動で読みます。

手動で入れるなら、[GitHub の Releases](https://github.com/mt3hr/gkill_autolog/releases/latest) の `gkill_autolog_chrome_ext_<バージョン>.zip` を
消さない場所に展開し、`chrome://extensions` のデベロッパーモードで読み込みます（ソースから使うなら `src/chrome_ext`）。

オプション画面で Chrome 拡張の受信サーバー（`autolog collect` が起動する HTTP サーバ）の URL と
共有トークンを設定します。トークンは `autolog collect` の初回起動時に作られ、
`$AUTOLOG_HOME/ingest_token.txt` に保存されています。

## Android の導入

gkill への入れ方は2つあります。**どちらか一方だけを使ってください。**
書き込み履歴が別々なので、両方で取り込むと同じ記録が2件になることがあります。

| 入れ方 | 向いている場合 |
| --- | --- |
| [アプリから書き込む](#アプリから-gkill-へ書き込む)（おすすめ） | 64bit ARM の端末。Termux も同期スクリプトも要りません |
| [Termux で取り込む](#termux-で取り込む) | 64bit ARM 以外の端末。同期スクリプトの中で取り込みたい場合 |

どちらの場合も、先に「[アプリを入れて権限を与える](#3-アプリを入れて権限を与える)」を行います。

### アプリから gkill へ書き込む

接続先は、同じ端末の gkill でも別の PC の gkill でも構いません。

1. 「記録の設定」を開き、端末名を確かめます
2. 「gkill への書き込みの設定」を開き、サーバー URL・ユーザー ID・パスワードを入れて「保存 & 接続テスト」を押します
3. 「このアプリから gkill へ定期的に書き込む」をオンにします。ファイルも送るなら、種類ごとに保存先の rep を選びます（「送らない」のままなら端末に残ります）
4. 「書き込みの設定を保存」を押します
5. 「今すぐ書き込む」で確かめます。結果はその下と、ホームの「gkill への書き込み」に出ます

**サーバー URL** の `http://` は同じ端末（`localhost`・`127.0.0.1`）だけで使えます。別の PC へは `https://` にしてください。
自己署名の証明書なら「自己署名証明書を許可」にチェックを入れます。接続テストで SHA-256 のフィンガープリントが出るので、
サーバーのものと同じことを確かめてから「信頼して保存」を押します。証明書が変わると、もう一度確かめるまで書き込みません。

別の PC の gkill に書き込むには、gkill のサーバー設定で**外部からの接続を許可**しておきます
（許可していないと「ローカルアクセスのみ許可されています」と出ます）。

**保存先の rep** は gkill 側に先に用意しておきます。

- 種類は、画像・音声が `directory`、位置情報が `gpslog` です。`directory` の新しいフォルダは、gkill に足す前に
  `gkill_server idf <フォルダ>` を1度実行します（していないと gkill が rep を読み込めず、送っても断られます）
- 公開済みの gkill には、「書き込み先」に指定した rep しか受け付けないバージョンがあります。種類ごとに分けて送れないときは
  gkill を更新するか、書き込み先の rep を選んでください
- **位置情報には、この端末だけが使う rep を選んでください。** 1日分ずつ置き換えるので、ほかの端末や
  ほかの記録アプリと同じ rep にすると、お互いの軌跡が消えます

知っておくこと:

- 画像・音声・写真は、gkill に入ったことを確かめてから端末から消します。位置情報の GPX は14日間は残します
- つながらない間は端末に溜めておき、つながったときにまとめて書き込みます
- 記録しない URL と通知は、`/sdcard/gkill_autolog/` に `url_denylist.txt`・`notification_denylist.txt` を置いて決めます
- **アプリをアンインストールすると、端末内の生ログと書き込み履歴も消えます。** gkill に書き込んだ記録は残ります

**Termux から切り替えるとき**は、Termux での取り込みとファイルの同期スクリプトを止めてからオンにします。
共有フォルダに残っている生ログは、アプリが引き取って書き込みます。書き込み履歴は引き継がないので、
切り替えた時点で続いていた区間（使用中のアプリ・接続中の Wi-Fi など）はそこで分かれます。

### Termux で取り込む

gkill を Termux で動かしている前提です。次の「1.」から順に行います。

```
収集アプリ ──→ /sdcard/gkill_autolog/events/*.jsonl ──→ autolog import ──→ その端末の gkill
           ├─→ /sdcard/gkill_autolog/screenshots/*.webp ──→ dvnf ──→ AutoScreenshot_<端末>_<日付>
           ├─→ /sdcard/gkill_autolog/audio/*.m4a ─────────→ dvnf ──→ AutoAudio_<端末>_<日付>
           ├─→ /sdcard/gkill_autolog/tpulr/*.jpg ─────────→ dvnf ──→ TPULR_<端末>_<日付>
           ├─→ /sdcard/gkill_autolog/tpulf/*.jpg ─────────→ dvnf ──→ TPULF_<端末>_<日付>
           └─→ /sdcard/gkill_autolog/gpslog/YYYYMMDD.gpx ──→ dvnf ──→ GPSLogs_<端末>_<日付>
```

### 1. 設定ファイルを置く

`/sdcard/gkill_autolog/config.env` を作ります。収集アプリと `autolog` の両方が読みます。

```
GKILL_BASE_URL=https://127.0.0.1:9999
GKILL_INSECURE=true
GKILL_AUTO_USER_PREFIX=myuser_auto_
GKILL_AUTO_PASSWORD_SHA256=<64桁の16進>
AUTOLOG_DEVICE=Phone
```

端末ごとに変えるのは `AUTOLOG_DEVICE` の1行だけです。

```sh
# ハッシュの作り方
printf '%s' 'パスワード' | sha256sum | cut -d' ' -f1
```

### 2. autolog を入れる

[GitHub の Releases](https://github.com/mt3hr/gkill_autolog/releases/latest) の `android_arm64_gkill_autolog_<バージョン>.zip` に入っている `autolog` を、
Termux の PATH に置きます。PC でビルドして送るなら次のとおりです。

```powershell
npm run build_android_arm64
adb push release/android_arm64/autolog /sdcard/autolog
```

```sh
# Termux 側
cp /sdcard/autolog "$PREFIX/bin/autolog" && chmod +x "$PREFIX/bin/autolog" && rm /sdcard/autolog
autolog status   # 動くことの確認
```

配り方は問いません。端末に arm64 の ELF が届いて実行できればそれで足ります。

### 3. アプリを入れて権限を与える

[GitHub の Releases](https://github.com/mt3hr/gkill_autolog/releases/latest) の `gkill_autolog_<バージョン>.apk` を端末で開いて入れます。
PC でビルドして入れるなら次のとおりです。

```powershell
npm run build_android_apk
npm run install_apk        # adb install。手動で入れるなら release/android_apk/gkill_autolog.apk
```

ビルドは release ビルドで、署名鍵の用意が要ります
（[dev-setup.md](dev-setup.md) 参照）。

**debug ビルドの APK が既に入っている端末では、署名が違うため上書きできません。**
一度アンインストールする必要があり、アプリ内に溜まったままの記録は消えます。
入れ替える前に書き出しと取り込みを済ませてください。

```sh
# 1. 端末で「今すぐ書き出し」を押す（またはブロードキャストで書き出させる）
am broadcast --user 0 -f 0x20 -n com.mt3hr.gkill_autolog/.ExportReceiver

# 2. 取り込む（events/ が空になることを確かめる）
autolog import --until-now
ls /sdcard/gkill_autolog/events/

# 3. 消して入れ直す。設定 (config.env) と共有ストレージの中身は残る
```

`/sdcard/gkill_autolog/` はアプリ専用領域ではないので、
アンインストールしても設定・スクリーンショット・GPX は消えません。

「許可の確認」を開いて順に許可します。いまの設定で要るのにまだ許可していないものは、ホームの上のほうにも出ます。

| 権限 | 何に要るか | 無いとどうなるか |
| --- | --- | --- |
| **全ファイルアクセス** | 生ログの書き出し | 端末に溜まったまま取り込まれない |
| 使用状況へのアクセス | アプリ利用の記録 | アプリ利用が記録されない |
| 通知へのアクセス | 通知・再生情報 | 通知と再生が取れない |
| ユーザー補助 | 前面アプリの検出 | Chrome 履歴をアプリ利用と照らし合わせられない |
| 位置情報 | Wi-Fi の SSID、GPX | SSID が空になり、位置情報も取れない |
| 位置情報を「常に許可」 | 画面が消えている間の GPX | 画面を消すと位置情報が途切れる |
| マイク | 定期録音・手動録音 | 音声が記録されない |
| カメラ | ロック解除時の撮影 | 写真が撮れない |
| バッテリー最適化の対象外 | 常駐 | 収集が止まる |

記録する種類は「記録の設定」のチェックボックスで選び、「保存」を押します。デフォルトは
アプリ利用・通知・再生・Wi-Fi・Bluetooth・充電が入り、
Chrome 履歴・スクリーンショット・位置情報・音声・ロック解除時の撮影が
外れています。

**端末の利用（ロック解除・画面消灯）だけは切り替えがありません。**
取り込みがこれを使って利用の区間を組み立てるので、止めると
アプリ利用も再生も区間として閉じられなくなります。

定期的に見に行くものは、間隔も変えられます。

| 見に行くもの | デフォルト | 範囲 |
| --- | --- | --- |
| アプリ利用 | 5秒 | 5〜3600秒 |
| 動画・音楽の再生 | 5秒 | 5〜3600秒 |
| Chrome 履歴 | 60秒 | 5〜3600秒 |
| スクリーンショット | 60分 | 1〜1440分 |
| 位置情報 | 60秒 | 10〜3600秒 |
| 音声 | 60分 | 1〜1440分 |
| 生ログの書き出し | 60分 | 1〜1440分 |

通知・Wi-Fi・Bluetooth・充電・端末の利用に間隔はありません。
状態が変わったときに Android から届くものを受けているだけだからです。
ロック解除時の撮影も同じで、間隔ではなく**最短間隔**
（デフォルト0分＝毎回撮る。0〜1440分）を持ちます。

アプリ利用・Chrome 履歴・書き出しは、間隔を空けても取りこぼしません。
変わるのは生ログに載るまでの遅れだけです。

**再生の間隔だけは記録の細かさそのものです。** 再生時間は見に行った時点どうしの
差で積み上げるので、空けるほど再生の始まりと終わりが粗くなります。
電池のために空けるなら、そのぶん再生時間がずれることを承知で。

ユーザー補助は前面に来たアプリの名前だけを見ます。画面の内容は読み取りません。

全ファイルアクセスだけは他に手段がありません。
撮影・録音・GPX の保存先と、Termux の `autolog` への生ログの渡し先が共有ストレージにあるためです。

「収集を開始」で常駐が始まります。書き出しは常駐サービスが1時間おき、
WorkManager が15分おき（Android の最短周期）に行います。
Termux で取り込むときに、すぐ渡したければ「今すぐ書き出し」を押します。

### スクリーンショット (Android)

「スクリーンショットを定期的に撮る」をオンにすると、
`/sdcard/gkill_autolog/screenshots/` へ置きます。**root が要ります**
（`su -c screencap` を使う。root が無い端末では何も起きません）。

撮影間隔はデフォルトで60分（毎時00分）で、1〜1440分の範囲で変えられます。
撮影時刻は間隔で丸めるので、15分にすると毎時00分・15分・30分・45分になります。
画面が消えている間とロック中は撮りません。

**「撮り逃したら次に画面を点けたときに撮る」は入れたままにしてください**（デフォルトは有効）。
スマホは大半の時間で画面が消えているので、これを外すと
「区切りの時刻の5秒以内に画面が点いていた」ときしか撮れず、ほとんど残りません。
実際、これが無かったころは1日に数枚しか撮れていませんでした。

撮り直したぶんの記録時刻は、区切りの時刻ではなく**実際に撮れた時刻**です。
ファイル名も `Phone_2026-07-29_20-37-12.webp` のように半端な時刻になります。
撮れていない時間の画像をでっち上げないためで、
「撮り逃した時間の画像を後から補完しない」という取り決めは守られています。

借りとして持つのは最後の1区切りだけです。何時間も画面を消していたあとに
点けても、まとめて何枚も撮ることはありません。

PC 側と違い `config.env` は見ません。撮るのは収集アプリで、
Termux の `autolog` は撮らないためです。

### 音声 (Android)

「音声を定期的に録る」をオンにすると、`/sdcard/gkill_autolog/audio/` へ
`<端末名>_2026-08-23_12-00-00.m4a` の形で置きます。**マイクの許可が要ります**
（root は要りません）。

デフォルトは60分ごとに1分で、間隔は1〜1440分、長さは1〜60分の範囲で変えられます。
単位はスクリーンショットの撮影間隔と同じです。録音時刻は間隔で丸めるので、
60 なら毎時00分、30 なら毎時00分と30分に録り始めます。

**長さは間隔より短くなります。** 同じ長さを入れると間隔−1分まで丸めて画面へ返します。
同じにすると、次の区切りが来た時点でまだ前の録音が終わっておらず、
その区切りが飛びます（60分ごとに60分と入れると半分しか録れません）。

**始めた直後と間隔を変えた直後は、いま入っている区切りを飛ばします。**
その区切りは最初から録れていないためで、次の区切りの最初から録り始めます。
12:47 に始めたものを「12:00 の録音」として置かないための決まりです。

AAC のモノラル 16kHz 32kbps で、1分あたり約 240KB です。
デフォルト（1時間ごとに1分）なら1日あたり約 6MB になります。

デフォルトでは**画面が消えている間とロック中も録ります。** スクリーンショットと違い、
画面が消えていても記録すべき音があるためです。設定を外すと、
端末を使っている間だけになります。

**撮り逃した区切りを後から録り直すことはしません。** スクリーンショットの
「撮り逃したら次に画面を点けたときに撮る」に当たるものは入れていません。
後から録った音は別の時刻の音であって、その区切りの音ではないためです。

無音でもファイルは残します。ふさがれたマイクと静かな部屋は同じ無音になり、
区別できないためです。録音の全体が無音だったときは
`adb logcat -s AutologAudio` に警告が出ます。

#### 端末を再起動すると、アプリを開くまで音声だけ止まります

**これは Android の制約で、直せません。** マイクを使う常駐は、アプリが
前に出ている間しか始められず、端末の再起動からの開始は禁止されています。
位置情報の「常に許可」に当たる権限がマイクには無いためです。

ほかの記録（アプリ利用・通知・Wi-Fi・Bluetooth・充電・スクリーンショット・
位置情報）は再起動後も自動で戻ります。**音声だけが止まります。**

アプリを開けば戻ります。ホームに
`音声: 休止中（アプリを開くと再開します）` と出るので、そこで気づけます。
戻っていれば `音声: 録音中（最後に録れたのは 08-23 12:00）` になります。

#### 手動録音（画面のボタン・Tasker）

ホームの一番上の「録音開始」で録り始め、「録音停止」で止めます。
保存先は定期録音と同じ `/sdcard/gkill_autolog/audio/` で、ファイル名の末尾に
`_manual` が付きます（`<端末名>_2026-08-23_12-34-00_manual.m4a`）。
時刻は実際に録り始めた時刻です。定期録音と同じく dvnf が AutoAudio へ転送します。

- **60分ごとに区切って別のファイルにします。** 止め忘れても録り続けますが、
  録音中にアプリが異常終了しても失うのは最後の区切りだけです。継ぎ目には1秒に満たない欠けが出ます
- 録音中は通知が出ます。通知の「録音を停止」でも止められます
- 定期録音の途中で始めると、定期録音はそこまでで保存して止まります。
  手動録音の間に来た定期録音の区切りは録りません
- 収集を止めているとボタンは動きません。「収集を開始」を押してから録音してください

**Tasker から操作する**には、「記録の設定」の
「外部アプリ（Tasker など）からの録音操作を受け付ける」をオンにして保存します
（デフォルトはオフ。オンにすると、他のアプリからも同じ入口を呼び出せるようになります）。
Tasker 側はタスクに「インテントを送信」（Send Intent）を置きます。

| 項目 | 値 |
| --- | --- |
| アクション | `com.mt3hr.gkill_autolog.TOGGLE_RECORDING`（始める・止めるを分けるなら `START_RECORDING` / `STOP_RECORDING`） |
| パッケージ | `com.mt3hr.gkill_autolog` |
| クラス | `com.mt3hr.gkill_autolog.RecordingReceiver` |
| ターゲット | ブロードキャストレシーバー（Broadcast Receiver） |

音量ダウンの長押しで切り替えるなら、プロファイルのイベントに音量ボタンの長押しを選び、
このタスクを結び付けます。画面が消えているときに長押しを受け取れるかは、
Tasker 側の検出の仕方によります。始まったか止まったかはトーストで分かります。

**再起動のあとは、アプリを一度開くまで Tasker からは録れません**
（`マイクを使える状態ではありません` と出ます）。マイクを使う常駐は
アプリが前に出ている間しか始められないためです。これは Tasker 側で埋められます。
端末起動のプロファイルのタスク（gkill を起動して kftl を開くもの）の先頭に
「アプリを起動: gkill autolog」と「待機 2秒」を足してください。
アプリが一瞬画面に表示された時点で、常駐サービスがマイクを使い始めます。まだ常駐が始まっていなくても、
画面から始めるので使えます。

### ロック解除時の撮影 (Android)

「ロック解除のたびに写真を撮る」をオンにすると、画面のロックを解除するたびに
背面→前面の順で1枚ずつ撮り、`/sdcard/gkill_autolog/tpulr/` と
`/sdcard/gkill_autolog/tpulf/` へ置きます。**root は要りません。**
カメラの許可と、アプリを一度開いてカメラを使用中にさせることだけが要ります。

Tasker の TPUL（`Display_Unlocked` → `TakePhotoUnlocked`）を置き換えるものです。
Tasker 側の Take Photo は撮影中に画面を占有するので、解除直後の操作を受け付けません。
こちらはプレビュー用のウィンドウを作らないので、画面を占有しません。
アプリへ移したら、Tasker 側のプロファイル `Display_Unlocked` は無効にしてください
（`disableUnlocked` で無効にしても `00:00_EnableUnlocked` が深夜に戻すので、
そちらも外します）。

| 設定 | デフォルト | 何が変わるか |
| --- | --- | --- |
| 背面カメラで撮る / 前面カメラで撮る | どちらもオン | 片方だけにもできる |
| 画質 | 1280x1920 に最も近い大きさ | **選べる値は端末ごとに、背面と前面でも違う。** プルダウンにはその端末が実際に撮れる大きさだけが並ぶ |
| 最短間隔 | 0分（毎回撮る） | 前の撮影からこれだけ空くまで撮らない。1日に何十回も解除する端末で、容量を抑えるときに使う |

- 撮るのに1〜2秒かかります。その間、Android 12 以降はカメラのインジケータ
  （緑の点）が出ます
- フラッシュは焚きません。暗いところでは暗い写真になります
- 間隔を空けたぶんを後から撮り直すことはしません（撮れなかった時刻の写真を作らない）
- 他のアプリがカメラを使っている間は撮れません。失敗した理由はホームに出ます

#### 保存先を変えるとき

デフォルトは `/sdcard/gkill_autolog/tpulr` と `/sdcard/gkill_autolog/tpulf` ですが、
`config.env` で動かせます。

```
AUTOLOG_TPUL_REAR_DIR=/sdcard/UnlockedR
AUTOLOG_TPUL_FRONT_DIR=tpul_front
```

`/` で始まる値は絶対パス、そうでなければ `/sdcard/gkill_autolog/` からの相対です。

**この2つは「収集アプリから見たパス」です。** 同じ `config.env` にある
`AUTOLOG_SCREENSHOT_DIR` などは Termux の `autolog` から見たパス
（`$HOME/storage/shared/...`）なので、同じ値をここに書くとアプリからは書けません。

変えたら、**同期スクリプト側の `dvnf move` の glob も同じ場所へ揃えてください。**
揃っていないと、撮れているのに転送されません。ホームの「詳しい状況を表示」に
`写真(背面): ...` として解決後のパスが出るので、そこで確かめられます。

#### 端末を再起動すると、アプリを開くまで写真だけ撮れません

**音声と同じ Android の制約で、直せません。** カメラを使う常駐は、アプリが
前に出ている間しか始められず、端末の再起動からの開始は禁止されています。

アプリを開けば戻ります。ホームに
`写真: 休止中（アプリを開くと再開します）` と出るので、そこで気づけます。
Tasker の端末起動のプロファイルでアプリを一瞬開いているなら、音声と一緒に埋まります。

#### Tasker から撮らせる

「記録の設定」の「外部アプリ（Tasker など）からの撮影操作を受け付ける」をオンにして
保存します（デフォルトはオフ。オンにすると、他のアプリからも同じ入口を呼び出せます）。
撮るカメラは設定に従います。

| 項目 | 値 |
| --- | --- |
| アクション | `com.mt3hr.gkill_autolog.TAKE_PHOTO` |
| パッケージ | `com.mt3hr.gkill_autolog` |
| クラス | `com.mt3hr.gkill_autolog.PhotoReceiver` |
| ターゲット | ブロードキャストレシーバー（Broadcast Receiver） |

撮ったか断ったかはトーストで分かります。再起動のあとアプリを開く前は、
`カメラを使える状態ではありません` と出て断られます（録音と同じ）。

### 位置情報 (GPX)

「位置情報を記録する」をオンにすると、日別の `YYYYMMDD.gpx` を
`/sdcard/gkill_autolog/gpslog/` に書きます。記録間隔はデフォルトで60秒で、
10〜3600秒の範囲で変えられます。短くするほど経路は細かくなりますが電池を使います。

記録間隔ごとに、その間隔の中で**いちばん精度の良い測位だけ**を残します。
屋内では GPS が入らずセル測位しか取れないことがあり、そのまま記録すると
経路が数百m〜km 単位で飛びます。精度に関わる設定が2つあります。

| 設定 | デフォルト | 何が変わるか |
| --- | --- | --- |
| 許容誤差 | 100m | これより粗い測位は記録しない。取れなかった時間は点が空くだけで、埋めない |
| 高精度モード | オン | 記録間隔より短い周期で測位して候補を増やす。精度は上がるが電池を使う |

高精度モードをオフにしても「いちばん精度の良い点を残す」動きは残ります。
電池が気になるときはオフにしてください。

経路が飛ぶときは許容誤差を小さく（例: 50m）、
点が空きすぎるときは大きく（例: 200m）します。
`adb logcat -s AutologLocation` に、捨てた測位とその誤差が出ます。

**「常に許可」が要ります。** 通常の許可ダイアログでは選べないので、
画面の「位置情報を「常に許可」にする」からアプリの設定を開いて選んでください。
これが無いと、画面が消えている間の位置情報が取れません。

GPX は書くたびにその日の全点から作り直し、いったん `.tmp` へ書いてから
名前を変えます。読む側からは常に出来上がったファイルしか見えないので、
書きかけを dvnf がコピーする心配はありません。

**ファイル名は日付だけなので、他の記録アプリと併用すると衝突します。**
実際、他の記録アプリと併用していた日に、後から転送された autolog の
ファイルがその1日分を上書きしました。どちらか一方に絞ってください。

以前の記録を引き継ぎたい場合は、点を autolog のデータベース
（アプリ専用領域の `autolog_gps.db`）へ入れると、autolog 自身が
まとめて1つの GPX を出すようになります。運搬先へ直接置いても、
autolog が次に書き出したときに上書きされます。

### 4. 取り込む (Termux)

まず手動で確かめます。

```sh
autolog import --dry-run --until-now
```

`--dry-run` は gkill を呼ばないので、この確認だけならサーバは動いていなくても
構いません（書き込む予定の内容が出ます）。実際に取り込むときは、
その端末の `gkill_server` が動いている必要があります。

普段は次の2行を1つのスクリプトにして、定期実行から呼びます。
**このスクリプトはリポジトリに入っていません。** 起動の仕組み（Tasker、cron、
Termux:Boot など）は環境によって違うので、保存場所と呼び方は各自で決めてください。

```sh
#!/data/data/com.termux/files/usr/bin/sh
# 取り込みの前に収集アプリへ書き出しをさせる。
# これが無いと、アプリ内に溜まっている直近の記録が共有ディレクトリに出ない。
am broadcast --user 0 -f 0x20 -n com.mt3hr.gkill_autolog/.ExportReceiver

# 上限は「いま」ではなく2分前。接続系の結合の許容間隔 (最長1分) を確実に超えるため。
# オフセットは %z (+0900) ではなく %:z (+09:00)。前者は RFC3339 として解釈できない。
autolog import --cutoff "$(date -d '2 minutes ago' +%Y-%m-%dT%H:%M:%S%:z)"
```

`date -d` が使えない環境では `--until-now` でも動きますが、
切断直後に走ると接続系の区間が割れることがあります。

取り込みの時点で**まだ終わっていない区間**（使用中のアプリ、再生中の音楽など）は、
このときの取り込みには入りません。終わってから次の書き出しで届くと
`start_time` が処理カーソルより過去になりますが、低水位マークが残るので
次の取り込みが自動で遡って取り込みます。取りこぼしを気にして
取り込みの間隔を詰める必要はありません。

### 5. 同期スクリプトへの組み込み (Termux)

端末名を決め打ちしないので、どの端末でも同じ内容で動きます。

```sh
# 端末別ユーザーの rep を転送する
auto_device=$(basename "$(gkill_server dvnf get)")
auto_user="myuser_auto_$auto_device"
for auto_db in TimeIs URLog Kmemo Tag; do
  auto_src="$HOME/gkill/datas/$auto_user/$auto_db.db"
  if [ -f "$auto_src" ]; then
    gkill_server dvnf copy -f "$auto_src" "Auto$auto_db.db"
  fi
done

# スクリーンショット
gkill_server dvnf move "$HOME/storage/shared/gkill_autolog/screenshots/*.webp" AutoScreenshot
gkill_server idf $(gkill_server dvnf get AutoScreenshot)

# 音声
gkill_server dvnf move "$HOME/storage/shared/gkill_autolog/audio/*.m4a" AutoAudio
gkill_server idf $(gkill_server dvnf get AutoAudio)

# ロック解除時の写真。保存先を config.env で変えたら、ここも同じ場所へ揃える。
gkill_server dvnf move "$HOME/storage/shared/gkill_autolog/tpulr/*.jpg" TPULR
gkill_server idf $(gkill_server dvnf get TPULR)
gkill_server dvnf move "$HOME/storage/shared/gkill_autolog/tpulf/*.jpg" TPULF
gkill_server idf $(gkill_server dvnf get TPULF)

# 位置情報。gkill 側の rep 登録は既存の $HOME/Kyou/GPSLogs_* のままでよい。
gkill_server dvnf copy "$HOME/storage/shared/gkill_autolog/gpslog/*.gpx" GPSLogs
```

**どれも拡張子まで指定してください。** 共有ストレージへ出すときは
いったん `<最終名>.tmp` へ書いてから名前を変えていますが、
`*` だとその `.tmp` 自身にも当たります。dvnf の `--ignore` は
ファイル名の完全一致（`.gkill` や `Thumbs.db` など）なので、`.tmp` は対象になってしまいます。

位置情報では実際に起きました。gkill は `Contains(".gpx")` で探すので
`.gpx.tmp` も読みに行き、パースに失敗するとその rep の GPS ログが
丸ごと返らなくなります。0 バイトの `.gpx.tmp` が転送されて、そうなっていました。

スクリーンショットは `move` なので、転送されるとアプリ側の名前の変更が失敗して
**その1枚が失われます。** 書きかけの `.webp.tmp` は IDF が Kyou として登録します。

`AutoAudio` を足すには、gkill 側に `$HOME/Kyou/AutoAudio_*` の
directory リポジトリを登録しておきます（読み取り専用。上の rep の表を参照）。
`.m4a` は gkill が音声として扱うので、Kyou に再生プレイヤーが付きます。

`TPULR` / `TPULF` も同じで、`$HOME/Kyou/TPULR_*`・`$HOME/Kyou/TPULF_*` を
directory リポジトリとして登録します。Tasker で撮っていたころと同じ rep 名なので、
既に登録してあるならそのまま使えます。転送元が `/sdcard/UnlockedR` から
`gkill_autolog/tpulr` に変わるだけです。

### root が無い端末

スクリーンショットと Chrome 履歴は取れません。
アプリ利用・通知・Wi-Fi・充電・端末利用・位置情報・音声は取れます。

## 端末を増やすとき

1. その端末の gkill に `<プレフィックス><端末名>` のユーザーを作る
2. その端末の `config.env` に `AUTOLOG_DEVICE=<端末名>` を書く
3. `autolog` と（Android なら）アプリを入れる

同期スクリプトは変更しなくて構いません。端末名は `dvnf get` から取ります。

## 何を記録するか変えたいとき

### URL を除外する

`$AUTOLOG_HOME/url_denylist.txt` に書きます。1行1パターンです。

- そのまま書くと部分一致（大文字小文字は区別しない）
- `re:` で始めると正規表現。こちらは大文字小文字を区別するので、
  無視したいときは `(?i)` を先頭に付けます

初回の実行時にデフォルトの内容で作られます。

### 通知を除外する

`$AUTOLOG_HOME/notification_denylist.txt` に書きます。書式は URL 側と同じです。

判定の対象はパッケージ名・アプリ名・**通知チャンネルID**の3つで、
どれかに当たればその通知は gkill へ書き込まれません。

チャンネルIDはアプリが通知の種類ごとに付けている名前です。
同じアプリの通知でも一部だけ除外したいときに使います。
Chrome のダウンロード完了だけを除外して他の Chrome の通知は残す、
といった書き分けはこれで行います。

実際の値は生ログで確かめられます。

```sql
SELECT json_extract(payload,'$.package_name'),
       json_extract(payload,'$.channel_id'),
       json_extract(payload,'$.category'),
       json_extract(payload,'$.title')
  FROM raw_event WHERE event_type='notification'
 GROUP BY 1,2,3;
```

生ログに出るのは実際に届いた通知の分だけです。
アプリが持っているチャンネルを網羅して見たいときは端末側で調べます。

```sh
adb shell dumpsys notification --noredact
```

`AppSettings: <パッケージ名>` の下に `NotificationChannel{mId='...'}` が並びます。

チャンネルIDは `downloads` のような短い語なので、部分一致では書かず
`re:(?i)^downloads$` のように前後を留めた正規表現で書いてください。
部分一致だとアプリ名やパッケージ名の一部にも当たります。

前後を留めるぶん、**似た名前の別チャンネルは当たりません**。
Chrome はダウンロードのチャンネルを2つ持っていて、進行中が `downloads`、
「ダウンロードが完了しました」は `completed_downloads` です。
残る意味がないのは後者なので、デフォルトでは
`re:(?i)^(completed_)?downloads$` と書いて両方に当てています。

自動化ツールの通知とダウンロードの通知はデフォルトで除外するようにしてあります。

### デフォルトの除外リストが更新されたとき

除外リストは**ファイルが無いときだけ**デフォルトの内容で作られます。
利用者が書いたものを勝手に書き換えないためで、
autolog を新しくしても既にある `url_denylist.txt` / `notification_denylist.txt` は
そのまま残ります。

新しいデフォルトを取り込むには、端末ごとに次のどちらかをします。

- 自分で書き足した行が無いなら、ファイルを消して `autolog import --dry-run --until-now`
  を1回実行します。除外リストの読み込みは書き込みより前なので、`--dry-run` でも
  作り直されます。行数は実行結果の「通知の除外パターン: N 個」で確かめられます
- 書き足した行があるなら、新しいセクションだけを手動でコピーします

### 端末利用のタイトル

`AUTOLOG_USAGE_TITLE` で決めます。省略すると「端末利用」（設定の言語での名前）です。

### 表示と記録の言語

`AUTOLOG_LANGUAGE`（`ja` / `en` / `zh` / `ko` / `es` / `fr` / `de`）で決めます。
トレイ・コマンドの出力・エラーの文と、autolog が作る記録の名前（端末利用・充電のタイトル、通知の見出し）に使われます。
省略すると PC の言語、それも7言語の外なら英語です。インストーラーは、選んだ言語をこのキーが無いときだけ書きます。

記録の名前は取り込む時点の言語で書きます。書き込み済みの記録は、言語を変えても書き直しません
（取り込み直しても、書き込み履歴が書き込み済みの分を送らないため）。

## うまくいかないとき

### 取り込みが0件

上限時刻はデフォルトで「直近の午前4時」です。`autolog import` をオプションなしで手動で実行すると、
その日に集めた分がまるごと対象外になります。

`run_import.ps1 -UntilNow` と、§4 の Android 側の取り込みスクリプトは、
どちらも上限を**2分前**にしているのでこの問題は起きません。
手動で確かめるときは `autolog import --until-now` を使ってください。

上限を「いま」ちょうどにせず2分手前にしているのは、接続系の区間が割れるのを防ぐためです。
Wi-Fi・Bluetooth・充電は短い切断を結合しますが、結合は次の接続を見て初めて判定されます。
切断直後に処理すると本来つながる区間が2つになり、書き込むと書き込み履歴に載るので後から直りません。
2分あれば最長の結合の許容間隔（1分）を確実に超えます。

### 「書き込み履歴で除外」ばかりで書き込みが0件

異常ではありません。書き込み履歴へは**書き込みに成功した分だけ**記録するので、
除外されたということは既に gkill へ入っています。

端末で取り込んだデータは、その端末の gkill の `myuser_auto_<端末名>` ユーザー配下にあります。
`myuser` でログインしていると見えません。PCへ出てくるのは同期スクリプトを実行した後です。

### 書き出しを要求できない

Android 側の取り込みスクリプトは、取り込みの前に収集アプリへ書き出しをさせます（§4）。
記録はアプリ内のDBに溜まっていて、書き出すまで共有ディレクトリには出てこないためです。

```
Broadcast completed: result=12, data="12 件を書き出した"
```

`data` が出ていれば書き出しの完了まで待てています。`data` の文は端末の言語で変わるので、
スクリプトで判定するときは `result`（書き出した件数）を見てください。出ない場合は次を確認してください。

| 症状 | 原因 |
|---|---|
| `Could not connect to socket` | `termux-am` のソケットが無い。`/system/bin/am` を代わりに使う |
| `Broadcast sent without waiting for result` | 結果を待たずに戻っている。送信自体は成立している |
| `SecurityException: ... user -2 ... INTERACT_ACROSS_USERS` | `--user 0` の指定漏れ |
| `result=-1` | 全ファイルアクセスの許可が外れている |
| `result=0` | 溜まっている記録が無い。収集サービスが止まっていないか確認する |

`termux-am` のソケットは `termux-am-socket` パッケージではなく **Termux アプリ本体**が作ります。
パスは `/data/data/com.termux/files/apps/com.termux/termux-am/am.sock` で、`$PREFIX/var/run/` ではありません。

**F-Droid の Termux 0.118.3 はこのサーバを持ちません。** ディレクトリごと存在せず、
`TERMUX_APP__AM_SOCKET_SERVER_ENABLED` も export されないので、`termux.properties` で有効にすることもできません。
Android 17 の端末で確認しています。この場合は `/system/bin/am` を使ってください。
`--user 0` さえ付ければ順序付きブロードキャストも結果待ちも問題なく動きます。

### 何も記録されない (Linux)

`autolog collect` の起動直後のログを見ます。次のどれかが出ています。

| 出ているもの | 意味 |
| --- | --- |
| 画面付きのログインセッションではないため操作ログを収集しない | `DISPLAY` も `WAYLAND_DISPLAY` も無い。ユーザーのユニットから起動しているか確かめる |
| 前面ウィンドウを取れないため、アプリ利用を記録しない | GNOME・KDE の Wayland。`AUTOLOG_LINUX_WINDOW_COMMAND` を設定する |
| `/dev/input` を読めない | `sudo usermod -aG input $USER` して入り直す |
| Wi-Fi・Bluetooth・充電のどれも観測できない | D-Bus に繋がっていない。`systemctl --user` から起動しているか確かめる |

セッションの記録（端末利用TimeIs）は D-Bus が1本も無くても出ます。
これが出ていない場合は収集そのものが起動していません。

### Wi-Fi の TimeIs が出ない (Windows)

SSID の取得には**位置情報の許可**が要ります。無いと `ERROR_ACCESS_DENIED` になり、
SSID が空のまま扱われるので接続区間そのものが作られません。
「設定」→「プライバシーとセキュリティ」→「位置情報」で、
位置情報サービスと「デスクトップ アプリに位置情報へのアクセスを許可する」を
オンにしてください。

`autolog collect` のログに一度だけ警告が出ます。許可した後は再起動が要ります。

### `Client sent an HTTP request to an HTTPS server.`

`GKILL_BASE_URL` が `http://` になっています。`https://` にしてください。
自己署名証明書なら `GKILL_INSECURE=true` も要ります。

### `ERR000374 ログイン試行回数の上限`

gkill のログインは **IP ごとに 15 分で 10 回**までです。ユーザー単位ではありません。
確認スクリプトを繰り返すとすぐ上限に達します。15 分待ってください。

書けなかった分は書き込み履歴に載らないので、次の実行でやり直されます。

### 設定が読まれていない

設定ファイルが **UTF-8 (BOM 付き)** か確認してください。
BOM が無いと PowerShell 5.1 が Shift_JIS として読み、
日本語コメントの直後の行がエラーも出ずに消えます。

### 時刻が UTC になる (Android)

`autolog` が古い可能性があります。Go は Android で `time.Local` を UTC に固定するため、
自分でタイムゾーンを設定する必要があります。最新のバイナリを入れてください。

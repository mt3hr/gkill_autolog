# 開発環境の構築

## 必要なもの

| 対象 | 必要なもの |
| --- | --- |
| ビルドとテストの実行 | Node.js 20.11 以上 (npm)。ビルドは npm スクリプト経由で行う |
| Go の CLI | Go 1.26.12 以上 |
| Android アプリ | JDK 17、Android SDK (compileSdk 37。minSdk 26 / targetSdk 36) |
| Chrome 拡張 | なし（そのまま読み込める。テストは Node の標準ランナー） |
| スクリプト | Windows PowerShell 5.1 または PowerShell 7（Linux は POSIX sh と systemd） |
| 端末別ユーザーの作成 | PATH に通った `sqlite3` |
| Windows インストーラー | Inno Setup 6（`ISCC.exe`。`winget install JRSoftware.InnoSetup`）。exe にアイコンを埋めるなら rsrc（`go install github.com/akavel/rsrc@latest`） |

**最初に一度 `npm install` を実行してください。** ビルドの npm スクリプトは
`cross-env` などの devDependencies を使うため、これが無いと最初の
`npm run build` が失敗します。

CGO は使いません。SQLite は純 Go の実装なので、C コンパイラは要りません。

## ビルド

### この機械向け

```powershell
npm run build
```

`release/windows_amd64/autolog.exe` ができます。取り込みスクリプトはこの場所を見ます。

手動で実行する場合は次のとおりです。

```powershell
cd src\autolog
go build -o ..\..\release\windows_amd64\autolog.exe .\cmd\autolog
```

### Linux 向け

```powershell
npm run build_linux_amd64
npm run build_linux_arm64
npm run build_linux_arm
```

`release/linux_amd64/autolog` などができます。

型検査だけなら実機は要りません。**ビルドタグの抜けはこれでしか捕まりません。**

```powershell
npm run vet_linux       # Linux (amd64)
npm run vet_linux_arm   # Linux (arm)。32bit の input_event の仮定を確かめる
npm run vet_android     # linux && !android の抜けを捕まえる
```

`GOOS=linux go test` はクロスコンパイルしたテストを実行できません。
そのため `linuxapi` の解析・計算だけの部分にはビルドタグを付けておらず、
この機械の `go test ./...` でそのまま走ります。
D-Bus・evdev・X11 を呼ぶ部分は実機で確かめます。

### Android (arm64) 向け

```powershell
npm run build_android_arm64
```

`release/android_arm64/autolog` ができます。
端末への入れ方は [operations-guide.md](operations-guide.md) を参照してください。

**`CGO_ENABLED=0` が必要です。** Windows 上で NDK の clang を指定すると、
Go がネイティブのコンパイラへ切り替わり、中身が Windows のバイナリ (MZ) のまま
出来上がることがあります。

出力が本当に ARM64 の ELF かは `verify_release_artifacts.mjs` が確認しますが、
**単発のビルドでは走りません。** 端末へ配る前に確認してください。

```powershell
node src/tools/verify_release_artifacts.mjs --built   # npm run release なら、欠けも含めて最後に自動で調べる
```

### Android アプリ

```powershell
npm run build_android_apk
```

`release/android_apk/gkill_autolog.apk` ができます。バージョンは
`package.json` の `version` から決まります。

**release ビルドなので、先に署名鍵の用意が要ります**（次項）。
手動で実行する場合は次のとおりです。PowerShell からハイフンを含む値を渡すときは
`--%` が要ります。付けないと PowerShell が引数として解釈します。

```powershell
cd src\android
.\gradlew.bat --% assembleRelease -PversionName=1.0.0 -PversionCode=10000
```

#### 署名鍵を用意する

debug ビルドは配りません。`debuggable` になり、`adb` を持つ人が
`run-as` でアプリ内の収集済みログを読めてしまいます。また debug の署名鍵は
機械ごとに違うので、別の機械で組み直すと署名不一致で上書きできず、
アンインストール（＝未書き出しの記録の喪失）を強いられます。

署名鍵は**リポジトリの外**に作ります。

```powershell
keytool -genkeypair -v `
    -keystore $env:USERPROFILE\.gkill_autolog\android_release.keystore `
    -alias gkill_autolog -keyalg RSA -keysize 2048 -validity 10950
```

場所とパスワードは `~/.gradle/gradle.properties`（リポジトリ外・未追跡）に書きます。
同名の環境変数（`GKILL_AUTOLOG_KEYSTORE_FILE` など）でも渡せます。

```properties
gkillAutologKeystoreFile=C:/Users/<自分>/.gkill_autolog/android_release.keystore
gkillAutologKeystorePassword=<ストアのパスワード>
gkillAutologKeyAlias=gkill_autolog
gkillAutologKeyPassword=<鍵のパスワード>
```

設定が無いまま release を組もうとすると、理由を示してその場で止まります
（署名なしの APK がエラーも出ずに出来上がると、気づくのが配る直前になるため）。

**この鍵は無くさないでください。** 失うと、以後のバージョンを既存の端末へ
上書きインストールできなくなります。

### Android アプリのテスト

```powershell
npm run test_android
```

単体テストと lint を実行します。`npm test` にも含まれます。autolog と署名鍵は要りません。
実機での確認手順は [testing-guide.md](testing-guide.md) にあります。

## テスト

```powershell
cd src\autolog
go test ./...
```

`internal/normalize` のテストが最も重要です。閾値・結合・持ち越しの境界値を検証しています。

Chrome 拡張のテストは Node の標準ランナーで回します。
`npm test` は、資料の検査・型検査と、Go・Chrome 拡張・ビルドの小物・Android のテストをまとめて実行します。

```powershell
npm run test_chrome_ext
```

Android 向けにビルドが通ることも確認してください。

```powershell
npm run vet_android
```

**環境変数を手動で設定して `go vet` を実行しないでください。**
`$env:GOOS='android'` はそのセッションに残るので、以後の `go test` や
`go build` が Android 向けになって通らなくなります。上の npm スクリプトは
`cross-env` で子プロセスにだけ渡すため、この事故が起きません。

## リリース

GitHub Releases への公開は、`npm run release` と、そのあとのタグ・下書き・公開で行います。
順序と守ることは [autolog-release スキル](../../.claude/skills/autolog-release/SKILL.md) にあります。

## コードの書き方

gkill 本体に合わせています。

- コメントは日本語
- `slices.SortFunc`（`sort.Slice` は使わない）
- `for range n`（`for i := 0; i < n; i++` は使わない）
- `any`（`interface{}` は使わない）
- 複数のエラーをまとめるときは `errors.Join`

### 端末名や利用者名をコードに書かない

設定で決めます。特定の環境の名前は、デフォルト値としても置きません
（ホスト名・機種名から導くような環境非依存のデフォルトは構いません）。
コードに書くと、他の人がそのまま使えなくなります。

### エラーメッセージの言語

利用者が直接目にする経路（`config`・`cmd`・`gkillclient`・`inbox`）は日本語です。
内部診断だけの低層（`winapi` や `rawlog` の SQL 周辺など）は英語のままにしています。

### PowerShell スクリプト

**UTF-8 (BOM 付き) で保存してください。** 設定ファイルも同じです。

BOM が無いと Windows PowerShell 5.1 が Shift_JIS として読みます。
日本語コメントのバイト列が2バイト文字として解釈されると、
その2バイト目が改行を飲み込み、**次の行がコメント行に連結されて消えます。**

5.1 と 7 の差で問題になりやすい点が他にもあります。

| 事象 | 対処 |
| --- | --- |
| `-SkipCertificateCheck` が無い (5.1) | `_gkill_api.ps1` の `Invoke-GkillApi` を使う |
| `-File` 起動で param ブロックの `$PSScriptRoot` が空 (5.1) | デフォルト値は param に書かず本体で解決する |
| `2>&1` した native コマンドの stderr が終了エラーになる (5.1) | 呼び出しの間だけ `$ErrorActionPreference='Continue'` にし、終了コードで判定する |
| 子プロセスの UTF-8 出力が化ける (5.1) | 呼び出しの間だけ `[Console]::OutputEncoding` を UTF-8 にする |

いずれも PowerShell 7 では起きないので、**5.1 で確認してください。**

```powershell
powershell.exe -NoProfile -File .\src\scripts\check_connection.ps1
```

## 本番のデータを失わないための注意

- gkill の設定を書き換える API (`update_user_reps` など) は全件置換です。手動で使わないでください
- 検証は別のホームディレクトリと別のポートで起動した gkill に対して行います
  （[testing-guide.md](testing-guide.md) 参照）
- gkill のログインは IP ごとに 15 分で 10 回までです。確認スクリプトの連打に注意してください

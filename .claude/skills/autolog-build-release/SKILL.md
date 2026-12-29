---
name: autolog-build-release
description: "gkill_autolog のビルド・配布・テスト実行の約束。npm スクリプトの構成とクロスコンパイル、APK は release 署名固定で versionCode を package.json の version から導くこと（上げ忘れると Android がバージョンの引き下げとみなして入れ替えを拒む）、成果物は中身を見て別プラットフォームでないか検査すること（autologw.exe は GUI サブシステムか）、Windows インストーラー（Inno Setup）は画面と呼び出しだけで処理を autolog setup / autostart に置くこと、.gitattributes の改行コードの固定（.ps1 と .iss は CRLF、gradlew と .sh は LF）、Go テストと Chrome 拡張テストの実行方法、本番の gkill に対して試さないことを扱う。package.json・src/tools/build_go.mjs・build_apk.mjs・build_windows_installer.mjs・verify_release_artifacts.mjs・src/installer/windows/autolog.iss・src/android/app/build.gradle.kts・.gitattributes を編集するとき、ビルドやリリースを頼まれたとき必読。「APK を入れ替えられない」「成果物が別プラットフォームのまま」の調査でも必読。"
---

# ビルド・配布・テストで必ず守る条件

対象: `package.json` / `src/tools/**` / `src/installer/**` / `src/android/**/build.gradle.kts` / `.gitattributes`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**

## コマンド

| コマンド | 用途 |
| --- | --- |
| `npm run build` | Windows 向けにビルド（`release/windows_amd64/` に `autolog.exe` とウィンドウなしの `autologw.exe` を出す） |
| `npm run build_windows_installer` | Windows インストーラーを作る（`build/installer/out/`。Inno Setup 6 の ISCC が要る） |
| `npm run build_android_arm64` | Android (arm64) 向けにビルド |
| `npm run build_android_apk` | Android (arm64) 向けの autolog を作り、それを入れた収集アプリの APK を作る |
| `npm run test_android` | 収集アプリの単体テストと lint（autolog は要らない） |
| `npm run build_x_compile` | 全プラットフォーム向けにビルドする（APK も） |
| `npm run release` | 公開する配布物を作る（[autolog-release](../autolog-release/SKILL.md)。リリース前の検査に通らないと始まらない） |
| `npm run verify_docs` | 資料の自動検査（入口サイズ・スキル索引・リンク・個人情報 ほか） |
| `npm test` | `verify_docs` → 全プラットフォームの型検査 → Go → Chrome 拡張 → ビルドの小物 → Android のテスト |
| `cd src\autolog && go test ./...` | Go のテスト |
| `npm run test_chrome_ext` | Chrome 拡張のテスト（Node 標準ランナー + chrome スタブ） |
| `npm run test_tools` | ビルドの小物とインストーラーのテスト（`src/tools/__tests__/`） |
| `cd src\android && .\gradlew.bat --% assembleDebug -PversionName=X -PversionCode=N` | APK |
| `.\src\scripts\check_connection.ps1` | gkill へ繋がるか確認（書き込まない） |
| `.\src\scripts\run_import.ps1 -DryRun -UntilNow` | 取り込みの内容確認 |

**前提:** Go 1.26.12 以上、JDK 17 + Android SDK（APK を作る場合）。
CGO は使わない（SQLite は純 Go）。

## APK は release 署名固定。versionCode を上げ忘れない

`src/tools/build_apk.mjs` の doc コメントを基準にする。

> バージョンは `package.json` の version から決める。
> versionCode は `major*10000 + minor*100 + patch`（1.0.0 なら 10000）。
> **Android は versionCode の引き下げを拒むので、上げ忘れると入れ替えられなくなる。**
>
> release ビルドで作る。debug ビルドは debuggable なうえ、署名鍵が
> 機械ごとの debug keystore になるため、別の機械で組み直すと署名不一致で
> 上書きできず、**アンインストール（＝未書き出しの記録の喪失）を強いられる。**
> 署名の設定は `~/.gradle/gradle.properties` か環境変数から読む
> （リポジトリには置かない。作り方は `documents/reverse/dev-setup.md`）。

## APK に入れる autolog は build_apk.mjs だけが置く

`src/android/app/src/main/jniLibs/` は生成物で、git に入れない。`build_apk.mjs` が毎回作り直す。

- **`arm64-v8a` 以外の ABI にも、中身の無いファイルを置く。** `lib/` に1つでもファイルがあると、Android は一致する ABI が
  無い端末へのインストールを断る。arm64 だけにすると、収集だけなら使えていた 32bit ARM の端末に入らなくなる
- 確認用に入れた別の ABI の autolog が配布する APK に残らないよう、置く前にフォルダごと消す
- `gradlew` を手動で実行するときは、先に `node src/tools/build_apk.mjs embed` を実行する。
  忘れてもビルドは通るが、書き込めない APK になる

## 成果物は中身を見て検査する

`src/tools/verify_release_artifacts.mjs` の doc コメントを基準にする。

> クロスコンパイルは設定を1つ間違えるだけで、中身が別プラットフォームの
> バイナリのまま出来上がる。実際、Windows 上で NDK の clang を指定したときに
> Android 向けのつもりが Windows のバイナリ (MZ) になったことがある。
> **ファイル名では気づけないので、中身を見て確かめる。**

1つのプラットフォームだけを作ったときは `node src/tools/verify_release_artifacts.mjs --built` で、出来ているものだけを調べる。
付けなければ、1つでも欠けたら失敗にする。

## Windows の exe は2つ作る。autologw.exe は GUI サブシステム

`build_go.mjs` は Windows 向けのとき、同じ `cmd/autolog` から `autolog.exe`（コンソール。インストーラーと手動の操作が呼ぶ）と
`autologw.exe`（`-H windowsgui`。タスクとトレイが起動する）を作る。**`autologw.exe` がコンソールのまま出来ると、
ログオンのたびに黒いコンソール画面が開きっぱなしになる。** `verify_release_artifacts.mjs` が PE の Subsystem を見て止める。

exe のアイコンは `cmd/autolog/assets/autolog.ico`（`src/tools/make_windows_icon.mjs` で作る）を rsrc で `.syso` にして埋め、
ビルドの後に消す（`.syso` は追跡しない）。rsrc が無ければ警告してアイコンなしで作る。バージョンは `package.json` の version を
`-X main.version` で埋める（`autolog version`）。

## インストーラーは画面と呼び出しだけ。処理は autolog の setup / autostart

`src/installer/windows/autolog.iss`（Inno Setup 6）は gkill 本体のインストーラーと同じ分け方にしてある。
何をどの順でするか（止める・設定を書く・つなぐ・確かめる・タスクを登録する・起動する）は
`autolog setup apply` と `autolog autostart`（`internal/setup`・`internal/autostart`）が持ち、Go のテストで固めてある。

- **`[Code]` に処理を足さない。** 呼ぶのは `autostart stop`・`setup detect`・`setup apply --input`・`autostart unregister` の4つだけ。
  `src/tools/__tests__/windows_installer.test.mjs` が、呼ぶサブコマンドの実在・画面が渡すキーを `setup apply` が読むこと・
  `[Code]` に schtasks や DB が無いこと・パスワードをコマンドラインに載せないこと・7言語の文言がそろうことを検査する
- **画面の値はファイルで渡す**（`{tmp}` に書き、`setup apply` が読んだら消す）。コマンドラインはプロセスの一覧から見える
- **`.iss` は BOM 付きの UTF-8。** BOM が無いと ISCC が ANSI と読んで日本語の文言が化ける
- **言語は gkill のインストーラーと同じ7言語**（`[Languages]` は en・ja・zh・ko・es・fr・de の順。先頭が英語なのは
  `LanguageDetectionMethod=uilanguage` で当たらなかったときに選ばれるため）。中国語（簡体）は Inno Setup に同梱が無いので
  `src/installer/windows/languages/ChineseSimplified.isl`（gkill と同じ非公式訳。取得元はファイルの先頭）を使う。
  `[CustomMessages]` は7言語で同じキー・同じ `%1` `%2` `%n` にする。文言を足すときは7言語とも足す
- **画面の言語は入力のファイルの `language`（`ActiveLanguage`）で `setup apply` へ渡す。** `setup apply` はエラーをその言語で返し、
  `config.env` に `AUTOLOG_LANGUAGE` が**無いときだけ**書く（空の値も利用者の選択として残す。入れ直し・修復で戻さない）。
  テストは `internal/setup/language_test.go`。`/INPUTFILE=` の無人の試験では渡したファイルのまま（`language` を足さない）
- **試すときは隠し引数で本番と分ける**（`/AUTOLOGHOME=`・`/TASKPREFIX=`・`/INPUTFILE=`。使い方は `.iss` の先頭）。
  アンインストーラーには入れたときの引数が渡らないので、記録の保存先とタスク名のプレフィックスは HKCU のレジストリに残して使う。
  Git Bash から `/VERYSILENT` などを渡すとパスに書き換えられるので、PowerShell から起動する
- **設定（`setup apply`）に失敗したら終了コード 10。** ファイルは入っているので、直してもう一度入れればよい
- `npm run release` は `build_x_compile` の後に `build_windows_installer.mjs --release` を呼び、出来た exe を作り直さずに使う

## `.gitattributes` の改行固定を崩さない

`*.ps1 text eol=crlf`（PowerShell 5.1 の実行環境）・`*.iss text eol=crlf`（Inno Setup）/ `*.sh`・`gradlew` は `text eol=lf`
（そうでないと実行できない）。`*.apk` `*.jar` などは binary。

**作業ツリーは CRLF になっている**（`core.autocrlf` の過去のチェックアウトによる）。
`\n` を含む複数行のパターンで検索・置換すると**エラーも出さず0件**になるので、
置換は単一行パターンか `\r?\n` で行い、結果の件数を必ず数える。

## テスト

`internal/normalize` が最重要。閾値・結合・持ち越しの境界値を検証している。

**本番の gkill に対して試さない。** 別のホームと別のポートで gkill を起動して検証する
（`documents/reverse/testing-guide.md` の「検証用サーバの立て方」「後片付け」「やってはいけないこと」）。

## Go の書き方

gkill 本体に合わせる。`slices.SortFunc`（`sort.Slice` は使わない）、`for range n`、
`any`（`interface{}` は使わない）、複数エラーは `errors.Join`。

## 関連スキル

- [autolog-android](../autolog-android/SKILL.md) — APK の中身（収集アプリ）
- [autolog-powershell](../autolog-powershell/SKILL.md) — `.ps1` の BOM と CRLF
- [autolog-release](../autolog-release/SKILL.md) — リリース前の検査・配布物・GitHub への公開
- [autolog-docs](../autolog-docs/SKILL.md) — `npm run verify_docs` が何を検査するか

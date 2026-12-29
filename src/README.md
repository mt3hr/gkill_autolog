# 実装の入口

ソースの歩き方です。構成の全体像は
[folder-structure.md](../documents/reverse/folder-structure.md)、
処理の詳細は [program-spec.md](../documents/reverse/program-spec.md) を参照してください。

## どこから読むか

**まず [`autolog/internal/normalize/`](autolog/internal/normalize/) を読んでください。**

何を記録するかはすべてここで決まります。外部に依存しない純粋な処理なので、
入力と出力の対応が追いやすく、テストもここが一番厚くなっています。

次に [`autolog/cmd/autolog/cmd_import.go`](autolog/cmd/autolog/cmd_import.go) を読むと、
生ログから gkill への書き込みまでの流れが続けて追えます。

## 各ディレクトリ

| ディレクトリ | 内容 |
| --- | --- |
| [`autolog/`](autolog/) | Go の CLI。収集と取り込み。`go.mod` はここ |
| [`android/`](android/) | Android の収集アプリ。集めて共有ストレージへ書き出すだけ |
| [`chrome_ext/`](chrome_ext/) | Chrome 拡張 (Manifest V3)。閲覧と再生を送る |
| [`installer/`](installer/) | Windows インストーラー (Inno Setup)。画面と呼び出しだけで、処理は `setup`・`autostart` |
| [`scripts/`](scripts/) | PowerShell スクリプト。設定・取り込みの起動・切り分け。`linux/` に sh と systemd のユニット |
| [`tools/`](tools/) | ビルドの小物 (Node)。npm スクリプトから呼ばれる |

## autolog のパッケージ

| パッケージ | 責務 |
| --- | --- |
| `rawlog` | 生ログ。追記専用 SQLite とイベントの型 |
| `collect` | PC での収集。OS 依存は `platform_*.go` だけ |
| `winapi` | Win32 API のラッパ |
| `linuxapi` | Linux の収集 (D-Bus・evdev・X11)。解析だけの部分はビルドタグ無し |
| `shot` | スクリーンショットの撮影と WebP 変換 |
| `ingest` | Chrome 拡張の受信サーバー (HTTP)。拡張から閲覧・再生を受け取る |
| `inbox` | Android の受信フォルダ。収集アプリが置いた JSONL の取り込み |
| `normalize` | 生ログ → 書き込み候補。**中心になる処理** |
| `gkillclient` | gkill の HTTP API クライアント |
| `ledger` | 書き込み履歴 |
| `config` | 設定とディレクトリの解決 |
| `proclock` | 多重起動を防ぐファイルロック (collect / import) |
| `setup` | インストーラーの処理の本体。調べる (`setup detect`) と、設定・接続・タスクを整える (`setup apply`) |
| `autostart` | タスクスケジューラのタスク（ログオン時の常駐・毎日の取り込み）と穏やかな停止 (Windows) |
| `connect` | 設定から gkill への接続を組み立てる（`auto_users`・`password`） |
| `localgkill` | 同じ PC の gkill を API と既存のサブコマンドで整える（端末別の専用利用者・`Auto` の rep・スクリーンショットの登録） |

## ビルドとテスト

```powershell
npm run build                # Windows (amd64) 向け（autolog.exe とウィンドウなしの autologw.exe）
npm run build_windows_installer  # Windows インストーラー（Inno Setup 6 が要る）
npm run build_linux_amd64    # Linux (amd64) 向け
npm run build_android_arm64  # Android (arm64) 向け

npm test                     # 資料の検査・別プラットフォームの型検査・Go と Chrome 拡張とビルドの小物と Android のテスト
npm run vet_linux            # Linux 向けの型検査だけ
npm run vet_android          # Android 向けの型検査だけ (linux && !android の抜けを捕まえる)
cd autolog
go test ./...                # Go のテストだけ
```

詳しくは [dev-setup.md](../documents/reverse/dev-setup.md) を参照してください。

## 書くときに気をつけること

- コメントは日本語。gkill 本体に合わせています
- **端末名・利用者名をコードに書かない。** 設定で決めます
- PowerShell スクリプトと設定ファイルは **UTF-8 (BOM 付き)** で保存します
- PowerShell は **5.1 で確認**します。7 では起きない問題があります

いずれも実際に起きた問題です。理由は
[design-philosophy.md](../documents/reverse/design-philosophy.md) と
[dev-setup.md](../documents/reverse/dev-setup.md) にあります。

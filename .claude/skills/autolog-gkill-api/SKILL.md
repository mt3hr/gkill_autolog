---
name: autolog-gkill-api
description: "gkill の HTTP API へ書き込む側（src/autolog/internal/gkillclient/）の約束。ステータスで打ち切らず本文の errors を見ること、add_urlog は URLogRateLimit で1秒に1件へ抑えタイトルは自分で埋めること、ファイルは送る前に「送信中」と記録し届いたと確かめてから消すこと、GPX は UTC の1日分がそろった単位でだけ上書きすること、ログインは IP ごと15分10回で一度失敗したらその実行中は再試行しないこと、ログイン方法は password と auto_users の2つであること、同じ PC の gkill はインストーラーが gkill 本体を変更せず DB も読まずに既存の API と既存のサブコマンド（reset_password・idf）だけで整え管理者のパスワードは1回だけ使って保存しないこと、rep の名前はファイル名から付くので Auto で始めるにはファイル名を Auto<種別>_<端末名>.db にすること、rep_name は無視され書き分けは利用者で行うこと、update_user_reps は全件置換であること、IDF は mtime を記録時刻にすること、Kyou の ID とタグ ID を毎回同じ値になるように導く名前ベース UUID を扱う。src/autolog/internal/gkillclient/client.go・writer.go・internal/connect/・internal/localgkill/・internal/upload/ を編集するとき、gkill へ送る種別を足すとき必読。「取り込みが途中から全部書けなくなる」「ログインできない」の調査でも必読。"
---

# gkill API へ書き込む側の約束

対象: `src/autolog/internal/gkillclient/**` / `internal/connect/**` / `internal/localgkill/**` /
`internal/upload/**` / `cmd/autolog/cmd_sync.go`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**

## gkill 側で起きやすい問題

- **ステータスで打ち切る前に本文を読む。** gkill は異常時に 4xx/5xx を返すが（ADR-0045）、
  **エラーの中身（`error_code`）は本文の `errors` にしか入っていない**。
  ステータスだけを見ると「HTTP 401」しか分からず、セッション切れなのか権限不足なのか
  判別できない。逆に HTTP 200 でも `errors` に中身が入ることがあるので、両方を見る。
  `client.go` の `post()` は先に本文をデコードしてから両方を見る形になっている。
  ここを崩すと `isAuthError`（再ログイン）も `isRateLimited`（15分待ちの案内）も
  一切働かなくなり、その端末の取り込みが丸ごと止まる
- **`rep_name` は無視される。** 追加ユースケースが書き込み用リポジトリ固定。書き分けは書き込む利用者で行う
- **ログインは IP ごとに 15 分で 10 回まで。** ユーザー単位ではない。確認スクリプトの連打で本番の取り込みが全滅する。一度失敗したら実行中は再試行しない
- **`add_urlog` はサーバが対象 URL を取得しに行く。** 1秒に1件へ抑え、タイトルは自分で埋める
- **`add_urlog` が時間切れになったら、取得を省いて同じ ID で1回だけ送り直す。** 相手のサイトが遅いと autolog の
  HTTP の待ち時間を超える。失敗のままにすると、同じ URL が毎回失敗して取り込みの開始位置が進まなくなる。
  送り直しには `skip_fetch_metadata` と `skip_fetch_favicon` を付ける。呼び出し元の取り消しでは送り直さない
- **同じ ID が既にあると断られたら（409）、書き込み済みとして扱う**（`client.go` の `callAdd`）。gkill は上書きせずに断る。
  コードは種別ごとに違う（TimeIs `ERR000061`・URLog `ERR000059`・Kmemo `ERR000058`・タグ `ERR000056`）。
  書き込めたのに応答を受け取れなかった場合にあたり、失敗にすると取り込みの開始位置が進まなくなる
- **http / https 以外の URL は gkill が 400 で断る**（v1.1.15 から）。`normalize` の `isExcludedURL` で先に除外する
- **`update_user_reps` は全件置換。** 手動で呼び出さない
- **IDF は mtime を記録時刻にする。** 保存後に撮影時刻へ合わせる

## URLogRateLimit を外さない

```go
// URLogRateLimit は add_urlog の発行間隔。
//
// gkill サーバは add_urlog のたびに対象URLを再取得する
// (handle_add_urlog.go -> FillURLogField -> getBody が無条件実行)。
// 連続して投入するとサーバから大量の外向きフェッチが出るため間隔を空ける。
const URLogRateLimit = time.Second
```

## ログイン失敗はその実行中は再試行しない

`Client.loginErr` は直近のログイン失敗を覚える。

> 一度失敗したらこの実行中は再試行しない。書き込み候補ごとに再ログインすると、
> ログイン試行の回数制限 (IP ごとに 15 分で 10 回) をさらに使い切り、
> 復帰を遅らせるだけになる。書けなかった分は書き込み履歴へ記録されないので、
> 次回の取り込みでやり直される。

回数制限は `codeLoginRateLimit = "ERR000374"` で判定する
（gkill 本体 `gkill_server_api_rate_limit.go` の limit/window）。
認証エラーコードは `ERR000002` / `ERR000013` / `ERR000238` / `ERR000373` の4つで、
**これらが返ったときだけセッションを取り直す**。セッション切れは**1度だけ**ログインし直して再試行する。

`errorBodyLimit = 512` —— HTTPS のサーバへ HTTP で繋いだときのように JSON ではない応答が返ることがある。
原因が分かる程度には見せたいが、丸ごとログへ出したくはない。

## 入り方は2つ。設定の `GKILL_AUTH` で決める

| `GKILL_AUTH` | 書き込む先 | 入り方 |
|---|---|---|
| `auto_users` | 端末別の専用利用者（`GKILL_AUTO_USER_PREFIX` + 端末名）。インストーラーのデフォルト | `GKILL_AUTO_PASSWORD_SHA256` で `/api/login` |
| `password` | 今ある利用者（`GKILL_USER`） | `GKILL_PASSWORD_SHA256` で `/api/login` |

`GKILL_AUTH` が無い設定（手動で入れた環境）は、プレフィックスと共通のパスワードがあれば `auto_users`、無ければ `password` と読む。
組み立ては `internal/connect` の1か所（取り込みと `setup apply` の確かめが同じものを使う）。

- **クイックインストールの利用者のパスワードは誰も知らない。** autolog のためにその利用者のパスワードを再設定しない。
  同じ PC なら端末別の専用利用者（autolog が乱数のパスワードを決めて sha256 で持つ）へ書く
- 取り込み先を後から変えても、取り込み済みの分は書き込み履歴に載っているので移さないし二重にも送らない。変えた後の分から新しい先へ入る

## ファイルの送信は「送信中」を記録してから行う（internal/upload）

`autolog sync`（Android の収集アプリが使う）は、取り込みとファイルの送信を**1つのプロセス・1回のログイン**で行う。
分けると、間隔を短くしただけでログインの回数（IP ごとに15分で10回）を使い切る。

- **送る前に `uploaded` へ「送信中」と記録し、応答を受け取れなかったファイルは次回 `/files/<rep>/<名前>` で確かめる。**
  gkill のアップロードは毎回新しい ID を発行するので、確かめずに送り直すと同じ画像が2件になる
- **端末から消すのは、登録を確かめられたファイルだけ。** 失敗と更新から1分たたないものは残す
- `last_modified` で撮影時刻を渡す。渡さないと送った時刻が記録時刻になる
- 送り先の rep が gkill に無ければ、送る前に止める（大きな音声を毎回送っては断られるため）
- base64 の種類が API で違う: `/api/upload_files` は `StdEncoding`、`/api/upload_gpslog_files` は `RawStdEncoding`
- **GPX をそのまま上書きで送らない。** gkill は時刻を UTC のまま日付で分けて保存するが、端末のファイルは現地の日付で分かれている。
  1日分のファイルをそのまま上書きで送ると、**前後の日の軌跡が消える**。UTC の1日ごとに組み直し、変わった日だけ送る。
  1日の途中からしか点が無い日は上書きせず、日が終わってから別名で1度だけ送る。前より点が減った日は送らない
- **種類ごとの rep に分けて送るには gkill 側の対応が要る。** 古い gkill は書き込み先に指定した rep しか受け付けない

## 証明書は、通常の検証に通らないときだけフィンガープリントで許す

`GKILL_CERT_SHA256` があるとき、通常の検証に通らない証明書を**完全一致のときだけ**受け入れる（`transport.go`）。
`GKILL_INSECURE`（検証しない）とは別物で、アプリからは `GKILL_INSECURE` を使わない。

## 同じ PC の gkill を整える（internal/localgkill）

インストーラー（`setup apply`）が端末別の専用利用者を用意する。**gkill 本体に手を入れず、gkill の DB も直接は読み書きしない**
（利用者の方針）。使うのは起動中の gkill の HTTP API と、gkill に既にあるサブコマンド（`reset_password`・`idf`）だけ。

- **管理者のパスワードは1回だけ使い、保存しない。** 管理者のログインも IP ごと15分10回の枠を使うので、`setup apply` 1回で1度だけ入る。
  一度整えた後の「設定を変える」は管理者なしで通す（`linkedBefore`）
- **管理者のパスワードを誰も知らない**（gkill のクイックインストール）ときは、`gkill_server reset_password <管理者>` の出力の
  `/set_new_password?user_id=…&reset_token=…` からトークンを読み、乱数で再設定してからログインする。再設定したパスワードは捨てる
  （クイックインストールの直後と同じ「誰も知らない」状態）。`set_new_password` で止まると管理者が無効のまま残るので、エラーに
  `reset_password` での直し方を添える
- **`/api/reset_password` の応答の `password_reset_path_without_host` は、名前と違ってトークンそのもの。**
  作ったばかりの利用者のトークンは `get_server_configs` の `accounts[].password_reset_token` にある（gkill の setup と同じ）
- **rep の名前は gkill がファイル名から付ける**（`Repository.RepName` は保存されず、読むときに拡張子を除いたファイル名になる）。
  デフォルトの利用者に見せる rep を `Auto` で始めるため、端末別の利用者の書き込み先（TimeIs・URLog・Kmemo・タグ）を
  `Auto<種別>_<端末名>.db` へ付け替え、デフォルトの利用者には同じファイルを読み取り専用（`use_to_write` オフ・
  `is_watch_target_for_update_rep` オン）で足す。スクリーンショットはフォルダ `AutoScreenshot_<端末名>` の rep
- **付け替えるのは gkill が作ったまま空のファイルだけ。** 中身のある書き込み先を付け替えると、書いた記録が見えなくなる。
  手動で設定した端末別の利用者（手動で入れた環境）には触らず、デフォルトの利用者にも足さない。
  付け替えで残った元のファイルを消すのは `update_user_reps` が通った後で、空のままかつどの利用者の rep も指していないものだけ
- **`update_user_reps` は全件置換。** `get_server_configs` の `repositories` を読んでから足す。既にある rep は消さない。
  同じファイルを指す rep（`$HOME/Kyou/AutoTimeIs_*.db` のようなパターンに一致するものを含む）が既にあれば足さない（二重に見える）
- **デフォルトの利用者は gkill の自動ログインと同じ条件で選ぶ**（パスワードなしの設定・有効・管理者でない・再設定待ちでない利用者が
  ちょうど1人。gkill の `localAutoLoginTarget`）。当たらなければ有効な一般の利用者がちょうど1人ならその人。端末別の利用者は数えない
- **スクリーンショットは mtime を保って転送する**（IDF は mtime を記録時刻にする）。撮影は名前を変えた後に mtime を合わせるので、
  更新から1分たたないものは転送しない。転送した後に `gkill_server idf <フォルダ>` で登録する
- gkill 側の既知の制約: gkill の `setup` の保守は有効な一般の利用者を全員数える（`soleGeneralUserID`）ので、端末別の利用者が
  いると gkill の `setup` がデフォルトの利用者を決められない。gkill 本体を変更しない方針なので autolog 側では直さない

## Kyou の ID は書き込み候補から毎回同じ値になるように導く

```go
// kyouIDFor は書き込み候補から Kyou の ID を毎回同じ値になるように導く。
//
// gkill は同じ id の追加を上書きせずに断る（409）ので、書き込みは成功したのに
// 応答を受け取れなかった・書き込み履歴への記録前に異常終了した、という再試行でも
// 同じ Kyou がもう1つ増えることはない。断られたときは書き込み済みとして扱う (Client.callAdd)。
```

`tagIDFor` は書き込み候補とタグ名からタグ行の ID を毎回同じ値になるように導く（再試行で同じタグが2行になるのを防ぐ）。
どちらも `deterministicKyouID` = 名前ベース (SHA-1) の UUID。

**二重に書き込まないためには、これだけでは足りない。** 書き込み履歴との2段階である理由は
[autolog-pipeline](../autolog-pipeline/SKILL.md)。

## 端末ごとに別の接続を持つ

`ClientResolver` は端末に対応する接続を返す。**`auto_users` では端末ごとに別の gkill ユーザーへ書き分けるため、
接続も端末ごとに要る**（`rep_name` が無視されるため）。今ある利用者へ書くとき（`password`）は
どの端末の記録も同じ利用者へ入り、端末は記録の `create_device` で見分ける。

## エラーメッセージの言語

利用者に見える経路（`config`・`cmd`・`gkillclient`・`inbox`）は日本語。
内部診断（`winapi`・`rawlog` の低層など）は英語のままでよい。

## 関連スキル

- [autolog-pipeline](../autolog-pipeline/SKILL.md) — 書き込み履歴・書き込み候補・カーソル（書き込みの前の処理）
- [autolog-powershell](../autolog-powershell/SKILL.md) — `check_connection.ps1` を続けて何度も実行するとログインの回数制限を使い切る
- [autolog-windows-collect](../autolog-windows-collect/SKILL.md) — スクリーンショットの mtime（IDF 対策）

---
name: autolog-chrome-ext
description: "Chrome 拡張（src/chrome_ext/、Manifest V3）と受信サーバー（src/autolog/internal/ingest/）の約束。chrome.storage の get から set の間に別の処理が割り込めるので Promise チェーンで1つずつ順に実行すること、ロックの中から withState を呼ぶとデッドロックするので入口だけでロックを取ること（例外は removeFromQueue）、イベントを積んでから区間を消す順序、4xx は件数を半分に絞って原因を探し1件まで絞れたら捨てて先へ進むこと、再生の区間を一時停止でまたがせず広告では切らないこと、受信サーバーは 127.0.0.1 のみに bind し Bearer トークンを要求し本文上限 8MB であること、インストーラーが拡張のフォルダに書く installed_settings.json を revision が新しいときだけ settings へ反映し反映済みの revision を settings と別のキーに持つこと、画面の文言は chrome.i18n の 7 言語（_locales、デフォルト en）で出し受信サーバーへ送る値は訳さないことを扱う。src/chrome_ext/background.js・content_media.js・shared.js・options.js・options.html・i18n.js・_locales/・src/autolog/internal/ingest/server.go を編集するとき必読。「閲覧が送られてこない」「キューが減らない」「一時停止しているのに再生の TimeIs が伸びる」の調査でも必読。"
---

# Chrome 拡張と受信サーバーで必ず守る条件

対象: `src/chrome_ext/**` / `src/autolog/internal/ingest/**`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**

## 状態は Promise チェーンで1つずつ順に実行する。ロックの中から withState を呼ばない

`src/chrome_ext/background.js` の「処理を1つずつ順に実行する」節を基準にする。

> `chrome.storage` の読み書きは get → 変更 → set の3手動で、途中に別の処理が割り込める。
> イベントリスナ (タブ閉鎖・メッセージ・アラーム) は await の切れ目で交錯するため、
> **2つの処理が同じスナップショットを読むと、後から書いたほうが残り、もう片方の変更がエラーも出ずに消える。**
> 再生中のタブを閉じると閲覧の確定 (onRemoved) と再生の確定 (pagehide の報告) が
> ほぼ同時に走るので、実際に起きる。
>
> Service Worker は単一インスタンスなので、状態を触る処理をメモリ上の
> Promise チェーンで1列に並べれば足りる。SW が止まればチェーンごと消えるが、
> そのとき実行中の処理も一緒に止まるので取り残しは起きない。
>
> **ロックの中から `withState` を呼ぶとデッドロックする。** 状態を触る関数
> (`syncView` / `closeView` / `recordProgress` / `finalizePlays` / `enqueue`) は
> ロックを取らず、入口 (イベントリスナ) だけで取る。
> **例外は `removeFromQueue`** で、ロックの外で走る flush から呼ばれるため自分で取る。

## イベントを積んでから区間を消す

> イベントを積んでから区間を消す。**逆順だと、消してから積むまでの間に
> SW が止まったとき区間ごと失われる。** この順なら、積んだ直後に止まっても
> 次の `closeView` が毎回同じ値になる event_id を積み直すだけで、
> 受信サーバーの `(device, event_id)` が1件にまとめる。

毎回同じ値になる event_id は `browser_view:${view.tabId}:${view.startedAt}`。
`syncView` は複数のイベント (タブ切替・URL遷移・定期処理) から並行に呼ばれることがあり、
同じ区間を2回積んでも受信サーバーの `(device, event_id)` で1件にまとめられる。

Service Worker が止まっていた場合、**現在時刻は終了時刻として信用できない**
（`now - view.heartbeatAt > STALE_MS` なら `heartbeatAt` を終了時刻にする）。

## 再生の区間は一時停止をまたがない。広告では切らない

`content_media.js` の `tick`。`play.endedAt` は再生中だけ進むので末尾の一時停止は
入らないが、**`play.startedAt` は固定なので途中の長い一時停止は区間に残る。**

- 止まったまま `PAUSE_SPLIT_MS` を超えたら `report(true)` して `play` を捨てる。
  再開後は新しい `playId` の再生になる
- **停止中のページからは計測を始めない。** 開いたまま再生していない動画を起点にすると、
  再生していない時間が丸ごと区間に入る。ticker を止めても `play` / `playing` イベントが
  動かし直すので取りこぼさない
- **広告 (`isAdShowing`) では切らない。** 切ると1本の視聴が広告のたびに分断され、
  **同じ動画の URLog が広告の数だけできる**（30秒未満の広告で対象が消えても待つ、と同じ理由）
- **`PAUSE_SPLIT_MS` は normalize の `WindowMergeWindow`（1分）と同値にすること。**
  短くすると、切った区間を normalize が結合し直して分割が無意味になる。
  Android の `MediaCollector.kt` も同じ値を持つ

分割は実際の経過時刻で測るので、`content_media.test.mjs` は `Date.now` を差し替えて検証する。
デフォルトは固定（＝時計が進まない前提の既存テストをそのまま生かす）で、
進めたいテストだけが `advanceClock` で動かす。

## 4xx は半分に絞って原因を追い込み、1件まで絞れたら捨てて前進する

> `flushing` は flush の多重実行を防ぐ。キューが長いと1回の flush が
> 次の定期処理の時刻を過ぎることがある。Service Worker が止まれば flush も一緒に
> 止まるので、メモリ上のフラグで足りる。
>
> flush はキューを先頭から分けて送る。送信できたものだけをキューから外すので、
> 収集側が動いていなくても失われない。
>
> 受信サーバーはバッチに1件でも不正なイベントがあると全体を 400 で拒む。
> **そのまま同じバッチを再送し続けると、以後のイベントがすべて詰まる。**
> 4xx のときは件数を半分に絞って原因のイベントを追い込み、1件まで絞れたら
> それを捨てて先へ進む。5xx とネットワークエラーは次の定期処理で再試行する。

## 確定済み再生の記録の保持期間

`FINALIZED_TTL_MS` は確定済み再生の記録を覚えておく長さ。
この記録は「同じ playId の報告が確定後も続いたとき」の差分計算にだけ使う。
長い動画を見続ける1日は十分に収まり、無制限には溜めない（24時間）。

## 受信サーバーは 127.0.0.1 限定・Bearer 必須・本文 8MB まで

`Package ingest` の doc コメントを基準にする。

> `POST /ingest` Chrome 拡張から。**127.0.0.1 のみに bind する。**
> `Authorization: Bearer <token>` を要求し、受け取ったイベントは
> 生ログストアへ追記する（何度送られても結果は同じ）。**同じ event_id の再送は無視される。**
>
> 端末をまたぐ受信機能は持たない。各端末は自分で集めて自分の gkill へ取り込む。

**収集する対象で止めた種別（閲覧 `AUTOLOG_COLLECT_BROWSING=off`・再生 `AUTOLOG_COLLECT_PLAYBACK=off`）も 2xx で受けて捨てる。**
4xx を返すと拡張は件数を半分に絞る処理に入り、止めた種別しか来ないキューが永久に減らない。
中身の検査は止めていない種別と同じに行い（不正なものは 400）、通ったものを書かずに捨てる。
応答の `accepted` は受け取った件数、`inserted` は書いた件数。閲覧も再生も止めたら受信サーバーそのものを起動しない
（`ingest.Options` の `SkipBrowsing`・`SkipPlayback`）。

`maxBodyBytes = 8 << 20` —— Chrome 拡張はまとめて送ってくるが、それでもこの大きさを超えることはない。
`shutdownTimeout = 5 * time.Second` —— 停止時に送信中のリクエストを待つ時間。

## インストーラーの設定は revision が新しいときだけ反映する。適用済みの revision は settings と別のキーに持つ

`src/chrome_ext/shared.js` の `applyInstalledSettings` を基準にする。

Windows のインストーラーは拡張のフォルダに `installed_settings.json`
（`{"endpoint", "token", "revision"}`）を書く。`flush` が `loadSettings` の前に
`chrome.runtime.getURL` で読み、`revision` が反映済みのものより大きいときだけ
`settings` へ反映する。定期処理のたびに読むので、受信ポートを変えても Chrome の再起動なしで反映される。

- **反映済みの revision は `settings` と別のキー（`installedSettingsRevision`）に持つ。**
  設定画面の保存は `settings` を `{endpoint, token}` で丸ごと書くので、同じキーに持つと
  保存のたびに revision が消え、次の定期処理でインストーラーの値が**手動で直した設定を警告なしに上書きする**
- **ファイルが無い・不正な JSON・欄の欠けは何もしない。** 半端な値で今の設定を上書きしない。
  Chrome は無い拡張リソースを 404 ではなく取得の失敗で返すことがあるので、両方を「無い」と扱う
- `flush` はロックの外で走るので、ここでも **`withState` を呼ばない**。`settings` は
  状態の処理が触らないキーなので順番に実行する必要はない
- 設定画面の「インストーラーの設定を読み直す」は revision に関係なく反映する（`force`）
- `installed_settings.json` はトークンを含むので追跡しない（`.gitignore`）。
  テストは `fetch` を URL で振り分け、拡張のオリジンへの取得と受信サーバーへの送信を別々に差し替える

## 画面の文言は chrome.i18n の 7 言語。受信サーバーへ送る値は訳さない

`src/chrome_ext/i18n.js` と `_locales/<言語>/messages.json` が文言の定義元。言語は gkill と同じ ja / en / zh_CN / ko / es / fr / de、
`manifest.json` の `"default_locale": "en"` で対応外の言語は英語になる。

- **文言を足すときは 7 言語すべてに同じキーで足す。** `i18n.test.mjs` がキーの揃い・空でないこと・
  `placeholders` の定義と文言中の `$NAME$` の一致を検査する。文言に `$` をそのまま書くと Chrome が `$1` などとして何も知らせずに消す
- `options.html` には文言を書かず `data-i18n` / `data-i18n-placeholder` で指す。`data-i18n` の要素の子要素は
  出現順に `$1`, `$2`, … として埋め込まれ、**同じ要素が使い回される**（`queue-count` の `<span>` を
  `getElementById` で取った参照が有効なまま残る）。訳文にプレースホルダが抜けていると、その子要素は画面から消える
- `localizePage()` は `options.js` の先頭で、要素を取る前に呼ぶ
- **訳すのは画面に出る文言だけ。** `chrome.storage` のキー、受信サーバーへ送る JSON のキーと値（`event_type`・`source`・`service`）は
  Go 側が読むので訳さない。記録に入るタイトル・URL はページから取った値のまま送る（拡張が日本語の固定文言を記録へ入れることは無い）。
  `console` のログは開発者向けで日本語のまま

## 関連スキル

- [autolog-pipeline](../autolog-pipeline/SKILL.md) — 受信サーバーが書き込む生ログストアと、遅れて届いたイベントの扱い
- [autolog-build-release](../autolog-build-release/SKILL.md) — 拡張のテスト（Node 標準ランナー + chrome スタブ）

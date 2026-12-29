---
name: autolog-android
description: "Android 収集アプリ（src/android/）と Android 上で動く Go の約束。書き出しファイル名の衝突で rename が警告なしに上書きすること、GpsPointStore の onUpgrade でテーブルを作り直さないこと、記録種別のデフォルト値を false にしないことと「端末の利用」に切り替えを置かないこと、再生の区間を一時停止でまたがせないこと、マイク種別のフォアグラウンドサービスは失敗しても止めず残りの種別で開始し直すこと、ioExecutor が単一スレッドであること、MediaRecorder は使うスレッドで生成すること、定期録音と手動録音のマイクは AudioRecorder ただ1つが持つこと、撮影のカメラは CameraCapture ただ1つが持ちプレビュー用の出力を混ぜないこと、バックグラウンドで届く録音の命令（RecordingReceiver）からマイクを宣言し直さないこと、収集中に届いた action なしの開始で collector_start を重ねないこと、共有ストレージに SQLite を置かないこと、Go の time.Local が UTC 固定であること、アプリから gkill への書き込みは同梱の autolog を nativeLibraryDir から実行し ioExecutor に載せず秘密を環境変数だけで渡すこと、画面の文言は7言語の strings.xml（デフォルトは英語）に置き生ログ・ファイル名・インテントなどの値は訳さないことを扱う。src/android/・src/autolog/internal/config/timezone_android.go を編集するとき必読。「更新後に何も記録しなくなった」「当日の GPX が短くなる」「一時停止しているのに再生の TimeIs が伸びる」の調査でも必読。"
---

# Android 収集アプリで必ず守る条件

対象: `src/android/**` / `src/autolog/internal/config/timezone_android.go`

**このファイルは全文が、実際に起きた事故の再発防止である。該当作業では飛ばさずに読むこと。**
多くは「例外もエラーも出さずに正しく動かなくなる」種類で、守らなくてもその場ではエラーにならない。

## Android で起きやすい問題

- **Go は `time.Local` を UTC に固定する。** 標準ライブラリの Android 実装がそうなっている。`TZ` を設定しても反映されない。システム設定から読んで自分で設定する
- **共有ストレージに SQLite を置かない。** FUSE でロックが働かない。JSONL で受け渡す
- **書き出しは排他する。** 常駐サービスと WorkManager が同時に走ると二重に書き出す
- **`su` 経由のシェルは補助グループを持たない。** ネットワークも `/sdcard` も使えない。実際の Termux とは別物
- **マイクは位置情報の真似をしてはいけない。** 「バックグラウンドでのマイク」に当たる
  権限が無いので、マイク種別のフォアグラウンドサービスはバックグラウンドからは開始できず、再起動からは明示的に
  禁止されている。バッテリー最適化の対象外も免除にならない。位置情報と同じ形で
  `startForeground` の種別に足すと、再起動のたびに失敗して `stopSelf` で終了し、
  **収集が丸ごと止まる。** マイクだけ失敗を飲み込んで残りの種別で入り直す。
  一度使い始めたものは、宣言し直せなくても取り除かない
- **カメラもマイクと同じ。** カメラ種別のフォアグラウンドサービスはバックグラウンドからは開始できず、
  再起動からは明示的に禁止されている。`startForegroundCompat` は望む種別の組を
  優先順に試し、減らしながら**最後は特別利用（＋位置情報）だけで必ず開始する**。
  一度使い始めたものは、宣言し直せなくても取り除かない
- **常駐の `ioExecutor` は単一スレッド。** screencap・Chrome 履歴・GPX・生ログの
  書き出しが全部載っている。数分かかる処理を載せると収集が丸ごと止まる
- **`MediaRecorder` は使うスレッドの上で生成する。** コールバックは生成したときの
  Looper へ渡される。メインスレッドで作ると停止処理までメインスレッドに来る。
  `prepare`/`start` が投げたら `release` する。使用中のままだとマイクが使えず、
  次の区切りも失敗し続ける
- **`getMaxAmplitude()` の最初の1回は 0 を返す。** 録り始めに一度読んで捨てておかないと、
  停止の直前に読む値がいつも 0 になり、無音の検出が働かない
- **アプリのキャッシュから `/sdcard` へは `renameTo` で移せない。** 別のマウントなので
  失敗する。中身をコピーしてから、`/sdcard` の中で tmp → 最終名の rename をする
- **区切りで丸めた時刻を、途中から始めた記録に付けない。** 収集を始めた時点の
  区切りは頭から観測できていない。そこを 0 に戻して即座に記録すると、12:47 に
  始めたものが「12:00 の記録」として残る。IDF は mtime を記録時刻にするので、
  そのまま gkill へ入る
- **記録をやめる設定にするときは、開いている接続区間を閉じる。** Wi-Fi・Bluetooth・充電。
  切断を書かずに止めると、取り込み側は継続中とみなす。常駐が続く限り観測の切れ目は
  来ないので、区間が何日でも伸び続ける。そのために接続中のものを保存しておく

## 録音のマイクは AudioRecorder ただ1つが持つ

`collect/AudioRecorder.kt`（プロセスで1つの `object`）。

- **定期録音（`AudioCollector`）も手動録音（`ManualRecording`）も必ずここを通す。**
  MediaRecorder を別に作らない。同じアプリから2本同時に開くと、端末と OS のバージョンによって
  片方が無音になったり開始に失敗したりし、録れたつもりの音が残らない
- 開始・停止・時間切れ・書き出しは録音スレッド1本の上で順に起きる。
  「定期を止めてから手動を始める」の順序はこれで保証している
- **録り終えたときに取り消すのは、その録音のタイマーだけ。**
  `removeCallbacksAndMessages(null)` にすると、同じスレッドに積まれた次の録音の開始
  （定期→手動の切り替え、手動の区切りの継ぎ目）までエラーも出ずに消え、録音が始まらない
- 保存先の名前は既存と重ならない番号を付ける（`-2`、`-3`…）。`renameTo` は行き先があると
  警告なしに上書きする（下の「書き出しファイル名」と同じ理由）

## バックグラウンドで届く録音の命令からマイクを使い始め直さない

`RecordingReceiver.kt` / `AutologService.kt`。

- Tasker のブロードキャストはバックグラウンドで届く。そこから `startForegroundService` で
  マイク種別を宣言すると例外になる。**常駐サービスが既に使っているマイクで録る。**
  外部操作を受け付ける設定なら、定期録音がオフでも常駐サービスがマイクを使用中にしておく
  （`wantsMicrophoneForegroundService`）。使用中にできていなければ理由をトーストに出して断る
- **外部からの録音操作の設定（`acceptExternalRecordingControl`）はデフォルト false。**
  記録種別の「デフォルトを false にしない」の対象ではない（新しく開ける経路で、止まるものは無い）。
  true にすると、入れただけで他のアプリが録音を始められるようになる
- **収集中に届いたaction なしの開始では、`startForeground` も `collector_start` も
  呼び直さない。** 再起動の直後は、画面（Tasker が開く）からの開始と BootReceiver からの
  開始が前後して届く。呼び直すと、バックグラウンドからはマイクを宣言し直せずに解放し、
  `collector_start` が重なって取り込み側の利用セッションが割れる。
  既にフォアグラウンドで動いているサービスへの `startForegroundService` は改めての `startForeground` を求めない
- **画面を足すときは `AutologActivity` を継承する。** マイクとカメラを使い始め直せるのは画面が前に出ている間だけで、
  その処理は `AutologActivity.onResume` にある。最近使ったアプリから戻るとホーム以外の画面が前に出るので、
  ホームだけで行うと音声と写真が止まったままになる
- 手動録音の区切りの継ぎ目は録音スレッドの上でその場で次を始める。
  メインスレッドを経由すると、その間に定期録音の開始が割り込む

## 書き出しファイル名は既存と重ならない番号を付ける

`export/JsonlExporter.kt` の `writeBatch`。

> 名前が既存ファイルと重なると **rename が警告なしに上書きし、
> 書き出し済み（＝端末からは削除済み）の生ログが失われる。**
> 時計の巻き戻りや同一ミリ秒でも重ならないよう、連番を足したうえで既存の名前を避ける。

`stamp` + `sequence.incrementAndGet()` + `do { } while (destination.exists() || temporary.exists())`
の3点セットが防御。rename の前に `out.fd.sync()` で確実に書き終える。

## 撮影のカメラは CameraCapture ただ1つが持つ

`collect/CameraCapture.kt`（プロセスで1つの `object`）。ロック解除時の撮影と
外部（Tasker）からの撮影は、どちらもここを通す。

- **プレビュー用の `Surface` を作らない。** 出力は `ImageReader` だけにする。
  画面に出す出力を混ぜると、撮影中に画面を占有して**解除直後の操作を受け付けなくなる**
  （Tasker の Take Photo がそうで、これを避けるために移してきた）
- **カメラを2台同時に開かない。** 同時に開けるかは端末によって違い、開けない
  端末では後から開いたほうが失敗する。背面を撮って閉じてから前面を開く
- **スレッドは2本。** 撮影スレッド（`AutologCamera`）はカメラの応答を待って止まる。
  コールバックを同じスレッドへ配ると、待っている間に処理できず**待ちが永遠に明けない**。
  受けるのは `AutologCameraCb` 側
- **`ioExecutor` には載せない**（録音と同じ理由）
- **露出の収束を待ってから撮る。** 開いた直後の1枚は真っ暗か真っ白になる。
  小さな出力へ数枚撮って `CONTROL_AE_STATE` を見る。待ちの上限（1.5秒）で
  打ち切って撮ること。収束を伝えてこない端末がある
- **露出用に届いた画像を閉じ続ける。** 溜めると次が来ず、収束を待つループが意味なく回り続ける
- **`finally` で session・device・reader を必ず閉じる。** 使用中のままにすると、
  次の撮影も他のアプリのカメラも開けなくなる
- 保存先の名前は既存と重ならない番号を付ける（`-2`、`-3`…）。`renameTo` は行き先があると
  警告なしに上書きする（下の「書き出しファイル名」と同じ理由）
- **mtime を撮影時刻へ合わせるのは rename より先。** IDF が mtime を記録時刻にする
- **`Context.getDisplay()` を使わない。** 常駐やレシーバの Context は画面に
  結びついていないので例外になる。`DisplayManager` から取る
- 保存済みの大きさが端末の一覧から消えていても撮るのをやめない。
  画素数の最も近いものを代わりに使う（`pickSize`）。**選べる大きさは端末ごとに、
  背面と前面でも違う**ので、決め打ちの一覧を持たない
- 保存先は `config.env` の `AUTOLOG_TPUL_REAR_DIR` / `AUTOLOG_TPUL_FRONT_DIR` で
  動かせる。**これは「アプリから見たパス」**で、`AUTOLOG_SCREENSHOT_DIR` のような
  autolog（Termux）から見たパスとは別物。流用すると書けない

## バックグラウンドで届く撮影の命令からカメラを使い始め直さない

`PhotoReceiver.kt` / `AutologService.kt`。録音（下の節）と同じ形。

- Tasker のブロードキャストはバックグラウンドで届く。そこから `startForegroundService` で
  カメラ種別を宣言すると例外になる。**常駐サービスが既に使っているカメラで撮る。**
  外部操作を受け付ける設定なら、ロック解除時の撮影がオフでも常駐サービスがカメラを使用中にしておく
  （`wantsCameraForegroundService`）。使用中にできていなければ理由をトーストに出して断る
- **外部からの撮影操作の設定（`acceptExternalPhotoControl`）はデフォルト false。**
  録音の `acceptExternalRecordingControl` と同じ理由
- ロック解除のために新しいレシーバを足さない。`SystemEventCollector` が
  既に `ACTION_USER_PRESENT` を受けているので、そこから渡してもらう
- 撮影中に次の解除が来たら、その回は捨てる（`capturing`）。
  積むと解除をやめたあとも撮り続ける

## GpsPointStore の onUpgrade でテーブルを作り直さない

```kotlin
/**
 * 移行する。**テーブルを作り直してはいけない。**
 *
 * [com.mt3hr.gkill_autolog.export.GpxWriter] はその日の GPX を
 * DB の全点から毎回作り直す。ここで点を消すと、次の書き出しで
 * 書き出し済みの当日分の軌跡が短くなって消えてしまう。
 */
```

列を足すときは `ALTER TABLE ... ADD COLUMN`。移行前の点は精度が分からないので
NULL のままにして「精度不明」として扱う。

## 記録種別のデフォルト値を false にしない／「端末の利用」に切り替えを置かない

`Config.kt` の記録種別。

> 記録する種類。ここから下の6つはデフォルトが true。
>
> **後から足した設定なので、デフォルトを false にすると更新した時点で
> それまで記録できていたものがエラーも出ずに止まる。**
>
> **端末の利用 (ロック解除・画面消灯・収集の開始と終了) には切り替えを置かない。**
> 取り込み側がこれを使って利用セッションの区間を組み立てており、
> 止めるとアプリ利用も再生も区間として閉じられなくなる
> (normalize の `window.go` の継続中セッション、`state.go` の観測の切れ目)。

## 再生の区間は一時停止をまたがない

`collect/MediaCollector.kt`。実再生秒数 (`playedMillis`) は一時停止中を数えていないが、
**区間の終わりに `now`（観測した時点の現在時刻）を使うと、止めていた時間がそのまま
TimeIs の長さになる。** MediaSession は一時停止しても数時間セッションを残すので、
1曲の TimeIs が何時間にも育つ。

- 区間の終わりは `lastPlayingAt`（最後に再生を観測した時刻）。`now` ではない
- 止まったまま `PAUSE_SPLIT_MS` を超えたら区間を閉じ、再開後を別の区間として数え直す
- **停止中のセッションからは区間を始めない。** 一時停止のまま残っているセッションを
  起点にすると、再生していない時間が丸ごと区間に入る
- **`PAUSE_SPLIT_MS` は normalize の `WindowMergeWindow`（1分）と同値にすること。**
  短くすると、切った区間を normalize が結合し直して一時停止が区間へ戻り、
  分割そのものが無意味になる。Chrome 拡張の `content_media.js` も同じ値を持つ
  （[autolog-pipeline](../autolog-pipeline/SKILL.md) の閾値の節）
- 途中経過の保存 (checkpoint) のキーを変えたら、**旧キーも読めるようにする。**
  更新前のバージョンが書いた途中経過が `endedAt <= startedAt` でエラーも出ずに捨てられ、
  計測途中だった再生が失われる

## 書き出しはサービス自身が行う。WorkManager は予備

`AutologService.kt` の `exportIfDue`。

> WorkManager の周期タスクは最初の実行まで最大15分待たされるうえ、
> 端末の状態によっては後回しにされる。常駐しているのだから、
> サービス自身が定期的に書き出すほうが確実で速い。
> WorkManager 側はサービスが動いていないときの保険として残してある。

`ExportWorker` の `INTERVAL_MINUTES = 15L` —— **WorkManager の周期の下限は15分**。

## gkill への書き込みは同梱の autolog に任せる

`sync/GkillSync.kt` / `GkillSettingsActivity.kt` / `export/JsonlExporter.kt`。

- **整理・重複の除外・書き込み履歴を Kotlin に書かない。** APK に入れた Go の `autolog sync` が行い、アプリは
  渡すものを用意して実行し、標準出力の JSON 1行（`cmd_sync.go` の `syncResult`）を読むだけ。
  案内の出し分けは `error_kind` で決め、文言を解析しない
- **実行できるのは `nativeLibraryDir` の中だけ。** targetSdk 29 以降、アプリのデータ領域に置いたファイルは実行できない。
  `useLegacyPackaging = true` を外すと APK の中に置かれたままになり、実体のファイルが作られず、起動できない
- **`ioExecutor` に載せない。** 大きな音声を送ると何分もかかり、撮影・書き出し・GPX が全部止まる。専用のスレッドで
  行い、`running` で同時に1つだけにする（常駐サービス・WorkManager・「今すぐ」の3か所から呼ばれる）
- **パスワード（SHA-256）は環境変数でだけ渡す。** 引数・ログ・`config.env`・共有ストレージに書かない。保存は Android Keystore の鍵で
  暗号化する。接続先かユーザー ID を変えたときは入力し直してもらう（保存済みの値を別の相手へ送らないため）
- **生ログの JSONL を2か所へ書かない。** 書き込みがオンならアプリ専用領域、オフなら共有ストレージ。書き込み履歴は
  同梱の autolog と Termux で別々なので、両方が取り込むと同じ記録が2件になる。切り替えたときは
  `moveLeftovers` が前の書き出し先の残りを移す（この端末の名前のファイルだけ。別のマウントなので中身を書いてから元を消す）
- **書き込みのデフォルトはオフ。** 新しく開ける経路で、止まるものは無い（記録種別の「デフォルトを false にしない」の対象外）
- **名前解決はアプリ側で行い `GKILL_RESOLVED_ADDRS` で渡す。** CGO を使わない Go は Android で DNS を引けない
- **平文の `http://` は同じ端末だけ**（`GkillServerUrl.isAllowed`）。自己署名の証明書は、利用者がフィンガープリントを見て
  信頼したものだけを、ホストとポートごとに覚える
- **エミュレーターでは配布する APK の書き込みを試せない。** arm64 の Go のプログラムは x86_64 のエミュレーターの変換では起動しない
  （手順は `documents/reverse/testing-guide.md`）

## time.Local は UTC 固定。TZ を設定しても反映されない

`internal/config/timezone_android.go` の `InitLocalTimezone`。

> Go は Android では `time.Local` を UTC に固定する
> (標準ライブラリ `zoneinfo_android.go` の `initLocal` が `localLoc = *UTC` のまま)。
> そのままだと記録した時刻がすべて +00:00 になり、PC 側が書いた +09:00 の行と混ざる。
>
> 生ログも gkill も時刻を文字列で持ち、**その文字列で並べ替える**ため、
> オフセットが混ざると並び順が時刻順と一致しなくなる。
> **絶対時刻としては正しくても、記録してしまうと後から直すのが難しい。**
>
> `time.LoadLocation` 自体は Android でも動く（tzdata を読める）ので、
> どのタイムゾーンかを自分で決めて `time.Local` に入れてやればよい。

## 画面の文言は7言語の strings.xml。値は訳さない

`res/values/strings.xml`（**デフォルト = 英語**）と `values-{ja,zh,ko,es,fr,de}/strings.xml` が文言の定義元（gkill 本体と同じ7言語）。
端末の言語がこの7つのどれでもなければ英語になる。Kotlin に利用者へ見せる文言を直書きしない
（トースト・通知・状況表示・失敗の理由・`am broadcast` の結果データも含む）。

- **キーを足したら7ファイル同時に足す。** Android はキーが欠けても例外を出さずデフォルト（英語）にエラーも出ずに切り替わる。
  検出するのは lint の `MissingTranslation`（`npm run test_android`）と、埋め込む値の形も見る `StringsParityTest`
- **訳さないもの**: 生ログのイベント種別・JSON のキー・書き出すファイル名・インテントのアクション・
  通知チャンネル ID・SharedPreferences のキー・`Log` の文言（logcat は日本語のまま）・`crash.log` の見出し。
  取り込み側（Go）や外部のスクリプトが読む値で、言語で変わるとエラーも出ずに正しく動かなくなる
- **ExportReceiver の結果データの文言は端末の言語で変わる。** 呼び出し側が見てよいのは結果コード
  （件数。失敗は -1）だけで、文言を解析しない
- 中国語は `values-zh` の簡体字だけ。Android 7 以降は文字体系で判定するので、繁体字の端末（zh-TW・zh-HK）は英語になる
- 数を含む文は `plurals`（ja・zh・ko は `other` だけ、es・fr は `many` も要る）。仏語などのアポストロフィは `\'`
  と書く（そのままだと aapt2 がビルドを止める）。前後の空白を残したい値は `"…"` で囲む
- 詳しい状況（`MainActivity.buildStatusText`）は項目名と値を別のキーにし、桁揃えは `alignedRows` が
  表示幅（全角は2桁）から計算する。空白を文言に埋め込むと他の言語で崩れる
- Android 13 以降のアプリ別の言語は `res/xml/locales_config.xml` と manifest の `android:localeConfig`。
  `build.gradle.kts` の `localeFilters` と同じ7言語にそろえる（依存ライブラリの他の言語を除くため）。
  アプリ内に言語の切り替えは無いので AppCompat の `autoStoreLocales` は使わない

## 関連スキル

- [autolog-pipeline](../autolog-pipeline/SKILL.md) — JSONL の受信フォルダ（`inbox`）と、開いている区間の持ち越し
- [autolog-build-release](../autolog-build-release/SKILL.md) — APK の署名と versionCode
- [autolog-gkill-api](../autolog-gkill-api/SKILL.md) — IDF が mtime を記録時刻にする話の出どころ

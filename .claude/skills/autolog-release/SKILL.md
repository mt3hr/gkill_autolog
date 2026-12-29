---
name: autolog-release
description: "gkill_autolog を GitHub Releases に公開する順序と、公開してよい状態かを調べる仕組みの約束。「リリースして」「次のバージョンを出して」「リリース準備をして」「npm run release を実行して」と頼まれたら最初に読む。テストの記録は作業ツリーの tree hash に結び付くので記録の後に1文字でも変えたらやり直しになること、バージョンを上げたら Nightly を実行し直すこと、ゲートを飛ばすオプションを作らず記録を手動で書かないこと、配布する zip には git が追跡しているファイルだけを入れること（手元の autolog.env には認証情報がある）、タグはゲートの記録の head に打つこと、公開は下書きを見せて了承を取ってから行うことを扱う。src/tools/attestation.mjs・run_test_suite.mjs・verify_release_gate.mjs・package_release.mjs・verify_release_artifacts.mjs・license_getter.mjs・.github/workflows/・documents/releasenote/ を編集するときも必読。"
---

# 公開の順序と必ず守る条件

対象: `src/tools/{attestation,run_test_suite,verify_release_gate,package_release,verify_release_artifacts,license_getter}.mjs` /
`.github/workflows/**` / `documents/releasenote/**`。形は gkill 本体の `gkill-release` に合わせてある。

ビルドそのもの（クロスコンパイル・APK の署名・インストーラー）は [autolog-build-release](../autolog-build-release/SKILL.md)。

## 必ず守ること

- **`npm run release` が終わっただけでは、何も公開されていない。** タグ・下書き・公開は別の工程で、そのつど利用者の了承を取る
- **ゲートを緩めない。** 飛ばすオプションを作らない。記録（`build/attestation/`・`build/release_attestation.json`）を手動で書かない
- **テストの後に追跡ファイルを1つでも変えたら、記録は全部使えない。** 記録は作業ツリーの tree hash に結び付く。
  リリースノートの下書きも、最後のテストより前にコミットする
- **バージョンか依存を変えたら Nightly を実行し直す。** `package.json`・`package-lock.json`・`go.mod`・`go.sum` が Nightly の後に変わっていると、ゲートで止まる
- **zip に入れるのは `git ls-files` にあるファイルだけ。** 手元の `src/scripts/autolog.env`（パスワードのハッシュ）や
  拡張のフォルダの `installed_settings.json`（共有トークン）は追跡していないだけで、フォルダごと入れると公開される
- **公開したファイルを、何も知らせずに差し替えない。** 直すなら新しいバージョンとして出す
- インストーラーと APK を利用者の PC・端末で試すときは、先に聞く。普段使いのものを置き換える

## 順序

Windows の PowerShell で行う（インストーラーは Windows でしか作れない）。

1. **変更をそろえる。** 作業ツリーに関係ない変更が無いことを見る。`npm audit` と Nightly が失敗していればここで直す
2. **バージョンを上げる。** `npm version <バージョン> --no-git-tag-version` と、`src/chrome_ext/manifest.json` の `version`。
   食い違うと `npm run test_tools` が失敗する
3. **依存を変えたら `npm run license_getter`。** `LICENSES_DEPENDENCE` が `go.mod` と違うと、同じくテストが失敗する
4. **リリースノートの下書き**を [documents/releasenote/](../../../documents/releasenote/README.md) に置く。利用者が更新するときの注意を先頭に書く
5. コミット → push → `gh workflow run nightly.yml --ref main`
6. **`npm test`**（6種類のテスト。コード由来）を通す。成功したものから記録される。1種類ずつ `npm run test_go` のように実行してもよい
7. CI と Nightly が success になったら `npm run verify_release_gate`
8. **`npm run release`** — ゲート → `release/` を空にする → 全プラットフォームのビルド → インストーラー → zip と APK → 成果物の検査 → `SHA256SUMS_<バージョン>.txt`
9. **タグ・本文・添付するファイルの一覧を見せて了承を取り**、下書きを作る。タグは今の main ではなく、ゲートの記録の `head` に打つ:

   ```bash
   V=1.4.0
   git tag "v$V" "$(node -p "require('./release/RELEASE_ATTESTATION_$V.json').head")"
   git push origin "v$V"
   (cd release && gh release create "v$V" --draft --verify-tag --title "v$V" \
     --notes-file ../documents/releasenote/v${V}_*_XXXXXXXX.md \
     $(awk '{print $2}' "SHA256SUMS_$V.txt") "SHA256SUMS_$V.txt")
   ```

10. 下書きの本文と添付の数（`SHA256SUMS` の行数 + それ自身）を見直し、**了承を取ってから公開する**: `gh release edit "v$V" --draft=false --latest`
11. **ダウンロードし直して比べる。** ここまで済んで「公開した」と言える:

    ```bash
    gh release download "v$V" --dir "build/release_check_$V"
    (cd "build/release_check_$V" && sha256sum -c "SHA256SUMS_$V.txt")
    ```

12. 次の準備: リリースノートの名前と一覧を直し、`package.json` を次の `-dev` に上げる（拡張の manifest は数字だけなので `-dev` を付けない）

## 仕組み

| ファイル | 役目 |
| --- | --- |
| `run_test_suite.mjs` | テストを1種類実行し、成功したら tree hash と一緒に記録する。引数付き・CI の中・実行中にツリーが変わったときは記録しない |
| `verify_release_gate.mjs` | 変更なし・全テスト記録済み・この HEAD の CI 成功・48時間以内の Nightly 成功を調べる。GitHub に問い合わせられないときも失敗 |
| `package_release.mjs` | 公開するファイルの名前と中身の定義元（`releaseArtifacts`・`zipPlans`）。Linux と Termux の実行権限を zip に記録する |
| `verify_release_artifacts.mjs` | 形式と CPU・zip の中身と権限・APK の署名とバージョンと同梱の autolog・ホームフォルダのパスの混入・ゲートの後に HEAD が動いていないことを調べる |
| `license_getter.mjs` | 実際に組み込まれる依存のライセンスを `LICENSES_DEPENDENCE` に集める |

- 記録がスイートごとに別のファイルなのは、テストを並べて実行しても記録を消し合わないため
- テストには `AUTOLOG_*` と `GKILL_*` の環境変数を渡さない。普段使いの PC で、本物の保存先や gkill を見ないようにするため
- 記録・ゲート・配布物の中身のテストは `src/tools/__tests__/release.test.mjs`

## 関連スキル

- [autolog-build-release](../autolog-build-release/SKILL.md) — ビルド・署名・versionCode・インストーラー
- [autolog-docs](../autolog-docs/SKILL.md) — `npm run verify_docs` が検査すること

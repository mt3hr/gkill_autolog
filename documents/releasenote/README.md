# リリースノート

GitHub のリリースページに載せた本文を保管したものです。

まだ公開していないものは下書きです。ハッシュを `XXXXXXXX` にした名前で、**リリース前の最後のテストより前に**コミットします
（後から足すと作業ツリーが変わり、テストの記録が使えなくなります）。リリース全体の順序は
[autolog-release スキル](../../.claude/skills/autolog-release/SKILL.md) にあります。

## ファイル名

```
<タグ>_<公開日(JST)>_<タグが指すコミットのハッシュの先頭8桁>.md
```

## 一覧

| バージョン | 公開日 | コミット | ファイル |
|---|---|---|---|
| [v1.4.0](https://github.com/mt3hr/gkill_autolog/releases/tag/v1.4.0) | 2026-12-30 | `69648fcf` | [v1.4.0_20261230_69648fcf.md](v1.4.0_20261230_69648fcf.md) |

## 下書きを公開後の名前に直す

タグを打って公開したあと、リポジトリの直下で実行します。上の表の公開日とコミットも直します。

```bash
TAG=v1.4.0
HASH=$(git rev-list -n 1 "$TAG")
DATE=$(gh release view "$TAG" --json publishedAt --jq '.publishedAt' | xargs -I{} date -u -d "{} +9 hours" +%Y%m%d)
git mv documents/releasenote/${TAG}_*_XXXXXXXX.md "documents/releasenote/${TAG}_${DATE}_${HASH:0:8}.md"
```

GitHub 側の本文を手直ししたときは、`gh release view "$TAG" --json body --jq .body` で取り直して上書きします。

# CLAUDE.md

このリポジトリの規約は [AGENTS.md](AGENTS.md) にある（Claude Code / Codex CLI / Cursor / Gemini CLI 等で共通）。
次の1行がその内容をこのファイルへ展開する。**規約の編集は AGENTS.md 側で行うこと。**

@AGENTS.md

## Claude Code 固有

- 領域ごとに必ず守る条件は `.claude/skills/autolog-*/`（10スキル）で定義する。該当するファイルを編集するとスキルとして自動で読める。
  スキルが発動しなくても、AGENTS.md のルーティング表から同じファイルを Read すれば同じ内容になる。
- このファイルと AGENTS.md に領域ごとの規約本文を書き足さないこと。`npm run verify_docs` が
  サイズ上限・スキル索引の網羅・個人情報パターンを自動で検査する。

// 編集前に読む: .claude/skills/autolog-release/SKILL.md（この領域で必ず守る条件の定義元）
//
// 「このツリーでテストが通った」という記録の共有ライブラリ。gkill 本体の同名ファイルから、要る分だけを移した。
//   - run_test_suite.mjs      … 各テストが成功したときに記録する
//   - verify_release_gate.mjs … npm run release の先頭で、記録がそろっているかを調べる
//
// 記録はコミットではなく作業ツリーの tree hash に結び付ける。未コミットのままテストを通し、
// そのまま全部コミットすれば HEAD^{tree} が一致するので、テストをやり直さずにリリースできる。
//
// 記録はスイートごとに1ファイル（build/attestation/<スイート>.json。追跡しない）。
// 1つのファイルにまとめると、テストを並べて実行したときに互いの記録を消し合う。

import { spawnSync } from "node:child_process";
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";

export const ROOT = path.resolve(import.meta.dirname, "..", "..");

/** npm test が実行し、リリースが要求するスイート。run_test_suite.mjs の SUITES と同じ並び。 */
export const REQUIRED_SUITES = ["verify_docs", "vet_all", "test_go", "test_chrome_ext", "test_tools", "test_android"];

/**
 * 依存の宣言。Nightly（脆弱性の検査）の後にここが変わっていたら、その Nightly の結果は使えない。
 */
export const DEPENDENCY_MANIFESTS = ["package.json", "package-lock.json", "src/autolog/go.mod", "src/autolog/go.sum"];

export const NIGHTLY_MAX_AGE_HOURS = 48;

// ---------------------------------------------------------------- git

/** git を実行する。GIT_INDEX_FILE は pre-commit フックの中で設定されているので、引き継がない。 */
export function git(args, { cwd = ROOT, env = {}, allowStatus = [0] } = {}) {
  const merged = { ...process.env };
  delete merged.GIT_INDEX_FILE;
  Object.assign(merged, env);
  const res = spawnSync("git", args, { cwd, env: merged, encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
  if (res.error) throw new Error(`git ${args[0]} を実行できない: ${res.error.message}`);
  if (!allowStatus.includes(res.status)) {
    throw new Error(`git ${args.join(" ")} が失敗した（終了コード ${res.status}）: ${(res.stderr || "").trim()}`);
  }
  return { status: res.status, stdout: (res.stdout || "").trim() };
}

export const head = (cwd = ROOT) => git(["rev-parse", "HEAD"], { cwd }).stdout;
export const headTree = (cwd = ROOT) => git(["rev-parse", "HEAD^{tree}"], { cwd }).stdout;

/**
 * 作業ツリーの変更の一覧（追跡していないファイルも含む）。空なら変更なし。
 *
 * git status は改行コードの違いだけでサイズが変わったファイルも「変更あり」と言うことがある。
 * git diff は改行を変換して中身を比べるので、こちらを使う。
 */
export function dirtyEntries(cwd = ROOT) {
  const lines = (args) => git(args, { cwd }).stdout.split("\n").filter(Boolean);
  return [
    ...lines(["diff", "--name-only", "HEAD", "--"]).map((p) => ` M ${p}`),
    ...lines(["ls-files", "--others", "--exclude-standard"]).map((p) => `?? ${p}`),
  ];
}

/** 作業ツリー全体の tree hash。変更があるときは一時 index で計算し、実際の index には触らない。 */
export function workingTree(cwd = ROOT) {
  if (dirtyEntries(cwd).length === 0) return headTree(cwd);
  const realIndex = path.resolve(cwd, git(["rev-parse", "--git-path", "index"], { cwd }).stdout);
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), "autolog-attest-"));
  try {
    const env = { GIT_INDEX_FILE: path.join(tmpDir, "index") };
    if (existsSync(realIndex)) copyFileSync(realIndex, env.GIT_INDEX_FILE);
    git(["add", "-A"], { cwd, env });
    return git(["write-tree"], { cwd, env }).stdout;
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
}

/** sha が HEAD の祖先か。手元に無い SHA は祖先でないとして扱う。 */
export function isAncestor(sha, cwd = ROOT) {
  return git(["merge-base", "--is-ancestor", sha, "HEAD"], { cwd, allowStatus: [0, 1, 128] }).status === 0;
}

export function pathsChangedSince(sha, paths, cwd = ROOT) {
  return git(["diff", "--quiet", sha, "HEAD", "--", ...paths], { cwd, allowStatus: [0, 1] }).status === 1;
}

/** remote の URL から { owner, repo } を読む。https:// と git@host: の両方に対応する。 */
export function parseGithubRepo(remoteUrl) {
  const m = String(remoteUrl ?? "").trim()
    .match(/^(?:https?:\/\/[^/]+\/|ssh:\/\/[^/]+\/|[^@]+@[^:]+:)([^/]+)\/([^/]+?)(?:\.git)?\/?$/);
  return m ? { owner: m[1], repo: m[2] } : null;
}

// ---------------------------------------------------------------- 記録

const recordPath = (suite, root) => path.join(root, "build", "attestation", `${suite}.json`);

export function recordSuite(suite, entry, root = ROOT) {
  const file = recordPath(suite, root);
  mkdirSync(path.dirname(file), { recursive: true });
  writeFileSync(file, `${JSON.stringify(entry, null, 2)}\n`);
}

/** 記録を読む。無い・読めないものは「記録なし」として扱う（ゲートが不足として挙げる）。 */
export function readSuites(root = ROOT, suites = REQUIRED_SUITES) {
  const out = {};
  for (const suite of suites) {
    try {
      out[suite] = JSON.parse(readFileSync(recordPath(suite, root), "utf8"));
    } catch {
      // 記録なし
    }
  }
  return out;
}

export const releaseAttestationName = (version) => `RELEASE_ATTESTATION_${version}.json`;

/** ゲートが書く記録の場所。release/ はこの後のビルドで空にするので、build/ に置く。 */
export const gateRecordPath = (root = ROOT) => path.join(root, "build", "release_attestation.json");

// ---------------------------------------------------------------- 判定（入出力なし）

export function evaluateSuites(records, tree, required = REQUIRED_SUITES) {
  return required.map((suite) => {
    const entry = records[suite];
    if (!entry) return { suite, ok: false, reason: "記録なし" };
    if (entry.tree !== tree) return { suite, ok: false, reason: `別のツリーの記録（${String(entry.tree).slice(0, 7)}）` };
    return { suite, ok: true, reason: `記録済み ${entry.finished_at}`, entry };
  });
}

export function evaluateCiRuns(runs) {
  const list = Array.isArray(runs) ? runs : [];
  const success = list.find((r) => r.status === "completed" && r.conclusion === "success");
  if (success) return { ok: true, run: success, reason: "success" };
  const pending = list.find((r) => r.status !== "completed");
  if (pending) return { ok: false, run: pending, reason: `CI が ${pending.status}。完了を待つこと` };
  if (list.length === 0) return { ok: false, run: null, reason: "この HEAD の CI が無い（push していない）" };
  return { ok: false, run: list[0], reason: `CI が ${list[0].conclusion}` };
}

export function evaluateNightly(run, { isAncestor: ancestor, depsChangedSince, now = new Date() }) {
  if (!run) return { ok: false, reason: "main の完了済み Nightly が無い" };
  if (run.conclusion !== "success") return { ok: false, reason: `直近の Nightly が ${run.conclusion}` };
  const ageHours = (now.getTime() - new Date(run.created_at).getTime()) / 3_600_000;
  if (!(ageHours <= NIGHTLY_MAX_AGE_HOURS)) {
    return { ok: false, reason: `直近の Nightly が古い（${NIGHTLY_MAX_AGE_HOURS} 時間以内が必要）` };
  }
  if (!ancestor(run.head_sha)) return { ok: false, reason: `Nightly が見た ${run.head_sha.slice(0, 7)} が HEAD の祖先でない` };
  if (depsChangedSince(run.head_sha)) return { ok: false, reason: "Nightly の後に依存の宣言が変わっている" };
  return { ok: true, reason: `success ${run.created_at}` };
}

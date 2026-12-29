// 編集前に読む: .claude/skills/autolog-release/SKILL.md（この領域で必ず守る条件の定義元）
//
// リリースしてよい状態かを調べる。npm run release の先頭で実行し、1つでも欠ければ止まる。
// 飛ばすためのオプションは作らない。GitHub に問い合わせられないときも失敗にする。
//
//   1. 作業ツリーに変更が無い（追跡していないファイルも不可）
//   2. 全部のテストが、この HEAD のツリーで記録済み
//   3. この HEAD の CI（ci.yml）が success
//   4. 直近の Nightly（nightly.yml）が success・48時間以内・HEAD の祖先・その後に依存の宣言が変わっていない
//
// 通ったら build/release_attestation.json を書く。package_release.mjs が配布物に加える。

import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";
import {
  DEPENDENCY_MANIFESTS, ROOT, dirtyEntries, evaluateCiRuns, evaluateNightly, evaluateSuites, gateRecordPath,
  git, head, headTree, isAncestor, parseGithubRepo, pathsChangedSince, readSuites,
} from "./attestation.mjs";

async function workflowRuns(repo, file, params, fetchImpl) {
  const url = `https://api.github.com/repos/${repo.owner}/${repo.repo}/actions/workflows/${file}/runs?${new URLSearchParams(params)}`;
  const headers = { Accept: "application/vnd.github+json", "User-Agent": "gkill-autolog-release-gate" };
  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetchImpl(url, { headers });
  if (!res.ok) throw new Error(`GitHub API が ${res.status} を返した（${file}）`);
  return (await res.json()).workflow_runs ?? [];
}

export async function runGate({ cwd = ROOT, version, fetchImpl = globalThis.fetch, now = new Date(), log = console.log } = {}) {
  const outFile = gateRecordPath(cwd);
  // 前回の記録を残すと、失敗したのに古い記録で先へ進めてしまう
  rmSync(outFile, { force: true });

  let failed = 0;
  const report = (label, { ok, reason }) => {
    log(`  ${ok ? "OK" : "NG"}   ${label.padEnd(16)} ${reason}`);
    if (!ok) failed++;
  };

  const sha = head(cwd);
  const tree = headTree(cwd);
  log(`リリース前の検査: HEAD ${sha.slice(0, 7)} (tree ${tree.slice(0, 7)}) version ${version}`);

  report("version", { ok: /^\d+\.\d+\.\d+$/.test(version), reason: version });
  const dirty = dirtyEntries(cwd);
  report("作業ツリー", { ok: dirty.length === 0, reason: dirty.length === 0 ? "変更なし" : `変更がある: ${dirty.slice(0, 5).join(" / ")}` });
  const suites = evaluateSuites(readSuites(cwd), tree);
  for (const result of suites) report(result.suite, result);

  let ciRun = null;
  let nightlyRun = null;
  const repo = parseGithubRepo(git(["config", "--get", "remote.origin.url"], { cwd, allowStatus: [0, 1] }).stdout);
  if (!repo) {
    report("GitHub", { ok: false, reason: "remote.origin.url からリポジトリを読めない" });
  } else {
    try {
      const result = evaluateCiRuns(await workflowRuns(repo, "ci.yml", { head_sha: sha, per_page: "10" }, fetchImpl));
      ciRun = result.run;
      report("CI", result);
    } catch (err) {
      report("CI", { ok: false, reason: err.message });
    }
    try {
      const runs = await workflowRuns(repo, "nightly.yml", { branch: "main", status: "completed", per_page: "1" }, fetchImpl);
      nightlyRun = runs[0] ?? null;
      report("Nightly", evaluateNightly(nightlyRun, {
        isAncestor: (s) => isAncestor(s, cwd),
        depsChangedSince: (s) => pathsChangedSince(s, DEPENDENCY_MANIFESTS, cwd),
        now,
      }));
    } catch (err) {
      report("Nightly", { ok: false, reason: err.message });
    }
  }

  if (failed > 0) return { ok: false, failed };

  const link = (run) => ({ id: run.id, url: run.html_url, head_sha: run.head_sha });
  mkdirSync(path.dirname(outFile), { recursive: true });
  writeFileSync(outFile, `${JSON.stringify({
    version, head: sha, tree, gate_time: now.toISOString(),
    suites: Object.fromEntries(suites.map((s) => [s.suite, s.entry])),
    ci_run: link(ciRun),
    nightly_run: { ...link(nightlyRun), created_at: nightlyRun.created_at },
  }, null, 2)}\n`);
  return { ok: true, failed: 0 };
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  const { version } = JSON.parse(readFileSync(path.join(ROOT, "package.json"), "utf8"));
  const result = await runGate({ version });
  if (!result.ok) {
    console.error(`\nリリースできない（NG ${result.failed} 件）。足りないテストは npm run <名前> で通して記録すること`);
    process.exitCode = 1;
  } else {
    console.log("\nリリースしてよい状態です");
  }
}

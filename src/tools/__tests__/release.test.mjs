// リリースの仕組み（検査の記録・ゲート・配布物の中身・バージョンの一致）のテスト。
//
//   npm run test_tools

import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { after, describe, test } from "node:test";
import {
  REQUIRED_SUITES, ROOT, evaluateCiRuns, evaluateNightly, evaluateSuites, gateRecordPath, headTree,
  parseGithubRepo, recordSuite, workingTree,
} from "../attestation.mjs";
import { buildZip, releaseArtifacts, trackedFiles, zipPlans } from "../package_release.mjs";
import { SUITES, skipReason, suiteEnv } from "../run_test_suite.mjs";
import { findHomePath, inspect, zipModes, zipProblems } from "../verify_release_artifacts.mjs";
import { runGate } from "../verify_release_gate.mjs";

const read = (file) => readFileSync(path.join(ROOT, file), "utf8");
const pkg = JSON.parse(read("package.json"));

const tmpDirs = [];
after(() => tmpDirs.forEach((dir) => rmSync(dir, { recursive: true, force: true })));

/** 1コミットだけのリポジトリを作る。 */
function tempRepo() {
  const dir = mkdtempSync(path.join(os.tmpdir(), "autolog-release-test-"));
  tmpDirs.push(dir);
  const run = (...args) => execFileSync("git", ["-c", "user.name=testuser", "-c", "user.email=testuser@example.com", ...args], { cwd: dir, encoding: "utf8", stdio: "pipe" }).trim();
  run("init", "-q", "-b", "main");
  writeFileSync(path.join(dir, ".gitignore"), "/build/\n");
  writeFileSync(path.join(dir, "a.txt"), "a\n");
  run("add", "-A");
  run("commit", "-q", "-m", "init");
  run("remote", "add", "origin", "https://github.com/owner/repo-alpha.git");
  return { dir, run };
}

describe("検査の記録", () => {
  test("必須のスイートと実行できるスイートが同じ", () => {
    assert.deepEqual(Object.keys(SUITES), REQUIRED_SUITES);
    for (const suite of REQUIRED_SUITES) {
      assert.equal(pkg.scripts[suite], `node src/tools/run_test_suite.mjs ${suite}`);
      assert.ok(pkg.scripts.test.includes(`npm run ${suite}`), `npm test に ${suite} が無い`);
    }
  });

  test("一部だけの実行・CI・実行中の変更は記録しない", () => {
    const base = { ci: false, args: [], treeBefore: "t", treeAfter: "t" };
    assert.equal(skipReason(base), null);
    assert.ok(skipReason({ ...base, ci: true }));
    assert.ok(skipReason({ ...base, args: ["-run", "TestA"] }));
    assert.ok(skipReason({ ...base, treeAfter: "u" }));
  });

  test("普段使いの設定をテストへ渡さない", () => {
    assert.deepEqual(suiteEnv({ PATH: "p", AUTOLOG_HOME: "h", GKILL_URL: "u", gkill_user: "x" }), { PATH: "p" });
  });

  test("未コミットの tree hash が、そのままコミットした後の tree hash と一致する", () => {
    const { dir, run } = tempRepo();
    writeFileSync(path.join(dir, "a.txt"), "b\n");
    writeFileSync(path.join(dir, "new.txt"), "n\n");
    const before = workingTree(dir);
    assert.equal(run("diff", "--cached", "--name-only"), "", "実際の index に触っている");
    run("add", "-A");
    run("commit", "-q", "-m", "change");
    assert.equal(headTree(dir), before);
  });

  test("記録が無い・別のツリーの記録は NG", () => {
    const results = evaluateSuites({ a: { tree: "t" }, b: { tree: "old" } }, "t", ["a", "b", "c"]);
    assert.deepEqual(results.map((r) => r.ok), [true, false, false]);
  });
});

describe("GitHub の判定", () => {
  test("CI は成功した実行が1つあればよい", () => {
    const run = (status, conclusion) => ({ status, conclusion });
    assert.ok(evaluateCiRuns([run("in_progress", null), run("completed", "success")]).ok);
    assert.ok(!evaluateCiRuns([run("in_progress", null)]).ok);
    assert.ok(!evaluateCiRuns([run("completed", "failure")]).ok);
    assert.ok(!evaluateCiRuns([]).ok);
  });

  test("Nightly は成功・48時間以内・祖先・依存の変更なしのすべてが要る", () => {
    const now = new Date("2024-01-03T00:00:00Z");
    const run = { conclusion: "success", created_at: "2024-01-02T00:00:00Z", head_sha: "0123456789" };
    const context = { isAncestor: () => true, depsChangedSince: () => false, now };
    assert.ok(evaluateNightly(run, context).ok);
    assert.ok(!evaluateNightly(null, context).ok);
    assert.ok(!evaluateNightly({ ...run, conclusion: "failure" }, context).ok);
    assert.ok(!evaluateNightly({ ...run, created_at: "2024-01-01T00:00:00Z" }, { ...context, now: new Date("2024-01-03T01:00:00Z") }).ok);
    assert.ok(!evaluateNightly({ ...run, created_at: "" }, context).ok);
    assert.ok(!evaluateNightly(run, { ...context, isAncestor: () => false }).ok);
    assert.ok(!evaluateNightly(run, { ...context, depsChangedSince: () => true }).ok);
  });

  test("remote の URL を読む", () => {
    const want = { owner: "owner", repo: "repo-alpha" };
    assert.deepEqual(parseGithubRepo("https://github.com/owner/repo-alpha.git"), want);
    assert.deepEqual(parseGithubRepo("git@github.com:owner/repo-alpha.git"), want);
    assert.equal(parseGithubRepo(""), null);
  });
});

describe("リリース前の検査", () => {
  const now = new Date("2024-01-02T00:00:00Z");
  const api = (sha, over = {}) => async (url) => ({
    ok: over.status === undefined,
    status: over.status ?? 200,
    json: async () => ({
      workflow_runs: [{ id: 1, html_url: "https://example.com", status: "completed", conclusion: "success", head_sha: sha, created_at: "2024-01-01T12:00:00Z", ...(url.includes("ci.yml") ? over.ci : over.nightly) }],
    }),
  });
  const gate = (dir, fetchImpl, version = "1.0.0") => runGate({ cwd: dir, version, now, fetchImpl, log: () => {} });

  function readyRepo() {
    const { dir, run } = tempRepo();
    for (const suite of REQUIRED_SUITES) recordSuite(suite, { tree: headTree(dir), finished_at: "2024-01-01T00:00:00Z" }, dir);
    return { dir, sha: run("rev-parse", "HEAD") };
  }

  test("全部そろえば通り、記録を書く", async () => {
    const { dir, sha } = readyRepo();
    assert.deepEqual(await gate(dir, api(sha)), { ok: true, failed: 0 });
    const record = JSON.parse(readFileSync(gateRecordPath(dir), "utf8"));
    assert.equal(record.head, sha);
    assert.deepEqual(Object.keys(record.suites), REQUIRED_SUITES);
  });

  test("1つでも欠ければ止まり、前回の記録も残さない", async () => {
    const { dir, sha } = readyRepo();
    const failures = {
      "CI の失敗": () => gate(dir, api(sha, { ci: { conclusion: "failure" } })),
      "Nightly の失敗": () => gate(dir, api(sha, { nightly: { conclusion: "failure" } })),
      "GitHub に問い合わせられない": () => gate(dir, api(sha, { status: 503 })),
      "-dev のバージョン": () => gate(dir, api(sha), "1.0.0-dev"),
      "テストの記録なし": () => {
        rmSync(path.join(dir, "build", "attestation", "test_go.json"));
        return gate(dir, api(sha));
      },
      "追跡していないファイル": () => {
        writeFileSync(path.join(dir, "new.txt"), "n\n");
        return gate(dir, api(sha));
      },
    };
    for (const [label, run] of Object.entries(failures)) {
      mkdirSync(path.dirname(gateRecordPath(dir)), { recursive: true });
      writeFileSync(gateRecordPath(dir), "{}");
      assert.equal((await run()).ok, false, label);
      assert.ok(!existsSync(gateRecordPath(dir)), label);
    }
  });
});

describe("配布物", () => {
  const plans = zipPlans("1.0.0", trackedFiles());
  const filesOf = (prefix) => plans.find((p) => p.name.startsWith(prefix)).files.map((f) => f.to);

  test("公開するファイルは9件（コード由来）で、名前が重ならない", () => {
    const names = releaseArtifacts("1.0.0", trackedFiles());
    assert.equal(new Set(names).size, 9);
    assert.ok(names.every((n) => n.includes("1.0.0")));
  });

  test("Windows の zip は exe とライセンスだけ", () => {
    assert.deepEqual(filesOf("windows_"), ["autolog.exe", "autologw.exe", "LICENSE", "LICENSES_DEPENDENCE"].map((n) => `gkill_autolog/${n}`));
  });

  test("Linux の zip は展開した場所でスクリプトが autolog を見つけられる並び", () => {
    for (const arch of ["amd64", "arm64", "arm"]) {
      const files = filesOf(`linux_${arch}_`);
      for (const need of ["autolog", "src/scripts/autolog.env.example", "src/scripts/linux/_autolog.sh", "src/scripts/linux/install_units.sh", "src/scripts/linux/gkill-autolog-import.timer"]) {
        assert.ok(files.includes(`gkill_autolog/${need}`), `${arch}: ${need}`);
      }
    }
    assert.match(read("src/scripts/linux/_autolog.sh"), /"\$root\/autolog"/);
  });

  test("拡張の zip は manifest が参照するファイルを含み、テストを含まない", () => {
    const files = filesOf("gkill_autolog_chrome_ext_");
    const manifest = JSON.parse(read("src/chrome_ext/manifest.json"));
    const refs = [manifest.background.service_worker, ...(manifest.content_scripts ?? []).flatMap((c) => c.js), "shared.js", "i18n.js", "_locales/ja/messages.json", "manifest.json"];
    for (const ref of refs) assert.ok(files.includes(`gkill_autolog_chrome_ext/${ref}`), ref);
    assert.ok(!files.some((f) => /\.test\.mjs$|README|installed_settings/.test(f)));
  });

  test("認証情報を含みうるファイルを入れない", () => {
    // 手元にだけある autolog.env が追跡対象になっていないこと自体も確かめる
    for (const file of plans.flatMap((p) => p.files)) assert.doesNotMatch(file.from, /(autolog\.env|installed_settings\.json|ingest_token\.txt)$/);
    assert.ok(!trackedFiles().includes("src/scripts/autolog.env"));
  });

  test("zip に Unix の実行権限が残る", () => {
    const data = Buffer.from(buildZip([{ from: "a", to: "t/a.sh", exec: true }, { from: "b", to: "t/b" }], (f) => Buffer.from(f)));
    assert.deepEqual([...zipModes(data)], [["t/a.sh", 0o755], ["t/b", 0o644]]);
  });

  // Windows では実行権限を試せないので、CI（Ubuntu）で確かめる
  test("Linux の zip を展開した場所で、スクリプトが動く", { skip: process.platform !== "linux" && "Linux だけ" }, () => {
    const dir = mkdtempSync(path.join(os.tmpdir(), "autolog-release-zip-"));
    tmpDirs.push(dir);
    const { files } = plans.find((p) => p.name.startsWith("linux_amd64_"));
    const stub = Buffer.from('#!/bin/sh\necho "autolog $*"\n');
    writeFileSync(path.join(dir, "a.zip"), buildZip(files, (f) => (f.startsWith("release/") ? stub : readFileSync(path.join(ROOT, f)))));
    execFileSync("unzip", ["-q", "a.zip"], { cwd: dir });
    const scripts = path.join(dir, "gkill_autolog", "src", "scripts", "linux");
    const env = { PATH: process.env.PATH, HOME: dir, AUTOLOG_HOME: path.join(dir, "home") };
    const run = (script, ...args) => execFileSync(path.join(scripts, script), args, { env, encoding: "utf8", stdio: "pipe" });
    assert.match(run("run_import.sh", "--dry-run"), /^autolog import --dry-run$/m);
    assert.ok(run("install_units.sh", "--dry-run").includes(`ExecStart=${scripts}/run_collect.sh`));
  });

  test("中身がおかしい zip を見つける", () => {
    const home = "C:\\Users\\testuser";
    const problems = (files, contents) =>
      zipProblems(Buffer.from(buildZip(files, (f) => Buffer.from(contents[f] ?? "x"))), [{ from: "a", to: "t/a.sh", exec: true }], home);
    const good = { from: "a", to: "t/a.sh", exec: true };
    assert.deepEqual(problems([good], {}), []);
    assert.equal(problems([], {}).length, 1);
    assert.match(problems([{ ...good, exec: false }], {}).join(), /実行権限/);
    assert.match(problems([good, { from: "b", to: "t/src/scripts/autolog.env" }], {}).join(), /認証情報/);
    assert.match(problems([good], { a: "x\r\n" }).join(), /CRLF/);
    assert.match(problems([good], { a: "C:/Users/testuser/x" }).join(), /ホームフォルダ/);
  });

  test("ホームフォルダのパスを、書き方が違っても見つける", () => {
    const home = "C:\\Users\\testuser";
    for (const text of ["C:\\Users\\testuser\\x", "C:/Users/testuser/x", "/c/Users/testuser/x", "C:\\\\Users\\\\testuser"]) {
      assert.ok(findHomePath(Buffer.from(text), home), text);
    }
    assert.ok(findHomePath(Buffer.from("C:\\Users\\testuser", "utf16le"), home));
    assert.equal(findHomePath(Buffer.from("C:\\Program Files"), home), null);
  });

  test("形式と CPU を中身から読む", () => {
    const elf = Buffer.alloc(64);
    elf.write("\x7fELF", "latin1");
    elf.writeUInt16LE(0xb7, 18);
    assert.equal(inspect(elf), "elf arm64");
    const pe = Buffer.alloc(256);
    pe.write("MZ");
    pe.writeUInt32LE(0x40, 0x3c);
    pe.writeUInt32LE(0x4550, 0x40);
    pe.writeUInt16LE(2, 0x40 + 4 + 20 + 68);
    assert.equal(inspect(pe), "pe gui");
    assert.equal(inspect(Buffer.from("PK\x03\x04")), "zip");
  });
});

describe("バージョンと依存の一致", () => {
  test("package.json・package-lock.json・拡張の manifest が同じバージョン", () => {
    const lock = JSON.parse(read("package-lock.json"));
    assert.equal(lock.version, pkg.version);
    assert.equal(lock.packages[""].version, pkg.version);
    // 拡張のバージョンは数字だけなので、-dev は付けない
    assert.equal(JSON.parse(read("src/chrome_ext/manifest.json")).version, pkg.version.replace(/-.*$/, ""));
  });

  test("LICENSES_DEPENDENCE が今の go.mod と Android の依存に合っている（違えば npm run license_getter）", () => {
    const licenses = read("LICENSES_DEPENDENCE");
    const gomod = read("src/autolog/go.mod");
    assert.ok(licenses.includes(`=== Go ${gomod.match(/^go (\S+)/m)[1]} ===`), "Go のバージョン");
    for (const [, module, version] of gomod.matchAll(/^\t(\S+) (v\S+)/gm)) {
      assert.ok(licenses.includes(`=== ${module} ${version} ===`), `${module} ${version}`);
    }
    const material = read("src/android/gradle/libs.versions.toml").match(/^material = "([^"]+)"/m)[1];
    assert.ok(licenses.includes(`=== com.google.android.material:material:${material} ===`), "material");
  });
});

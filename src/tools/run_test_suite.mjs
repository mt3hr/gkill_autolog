// 編集前に読む: .claude/skills/autolog-release/SKILL.md（この領域で必ず守る条件の定義元）
//
// テストを1種類実行し、成功したら「このツリーで通った」と記録する。
//
//   node src/tools/run_test_suite.mjs test_go
//
// 記録しない場合（テストの成否には影響しない）:
//   - CI の中（誰も読まない）
//   - 引数を付けたとき（-run などで一部だけ実行したものを「全部通った」にしない）
//   - 実行中に作業ツリーが変わったとき（どちらの内容で通ったか分からない）
//
// AUTOLOG_* と GKILL_* の環境変数は消して渡す。普段使いの設定が入った PC で、
// テストが本物の保存先や本物の gkill を見ないようにするため。

import { spawnSync } from "node:child_process";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";
import { ROOT, head, recordSuite, workingTree } from "./attestation.mjs";

const node = process.execPath;
const go = process.platform === "win32" ? "go.exe" : "go";
const goDir = path.join(ROOT, "src", "autolog");
const tool = (name) => path.join(ROOT, "src", "tools", name);
const vet = (goos, goarch) => ({
  command: [go, "vet", "./..."],
  cwd: goDir,
  env: { CGO_ENABLED: "0", GOOS: goos, GOARCH: goarch },
});

export const SUITES = {
  verify_docs: [{ command: [node, tool("verify_docs.mjs")], cwd: ROOT }],
  vet_all: [vet("windows", "amd64"), vet("linux", "amd64"), vet("linux", "arm"), vet("android", "arm64")],
  test_go: [{ command: [go, "test", "./..."], cwd: goDir }],
  test_chrome_ext: [{ command: [node, "--test", "src/chrome_ext/*.test.mjs"], cwd: ROOT }],
  test_tools: [{ command: [node, "--test", "src/tools/__tests__/*.test.mjs"], cwd: ROOT }],
  test_android: [{ command: [node, tool("build_apk.mjs"), "test"], cwd: ROOT }],
};

export function suiteEnv(env = process.env) {
  return Object.fromEntries(Object.entries(env).filter(([key]) => !/^(AUTOLOG|GKILL)_/i.test(key)));
}

/** 記録しない理由を返す。null なら記録する。 */
export function skipReason({ ci, args, treeBefore, treeAfter }) {
  if (ci) return "CI の中";
  if (args.length > 0) return `引数 ${args.join(" ")} が付いている`;
  if (treeBefore !== treeAfter) return "実行中に作業ツリーが変わった";
  return null;
}

function main() {
  const [suite, ...args] = process.argv.slice(2);
  const steps = SUITES[suite];
  if (!steps) {
    console.error(`使い方: node src/tools/run_test_suite.mjs <${Object.keys(SUITES).join(" | ")}>`);
    process.exit(2);
  }
  const ci = Boolean(process.env.CI);
  const treeBefore = ci ? null : workingTree();
  for (const { command, cwd, env } of steps) {
    const [bin, ...rest] = command;
    const res = spawnSync(bin, [...rest, ...args], { cwd, stdio: "inherit", env: { ...suiteEnv(), ...env } });
    if (res.error) console.error(`${suite}: ${bin} を実行できない: ${res.error.message}`);
    if (res.error || res.status !== 0) process.exit(res.status || 1);
  }

  const treeAfter = ci ? null : workingTree();
  const reason = skipReason({ ci, args, treeBefore, treeAfter });
  if (reason) {
    console.error(`[attestation] ${suite} は記録しない: ${reason}`);
    return;
  }
  recordSuite(suite, { tree: treeAfter, head: head(), finished_at: new Date().toISOString(), platform: process.platform });
  console.error(`[attestation] ${suite} を記録した: tree=${treeAfter.slice(0, 7)}`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) main();

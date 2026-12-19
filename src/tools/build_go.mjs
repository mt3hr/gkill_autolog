// autolog を1つのプラットフォーム向けにビルドする。
//
//   node src/tools/build_go.mjs <出力ディレクトリ名> <ファイル名>
//
// GOOS / GOARCH / CGO_ENABLED は呼び出し側（npm スクリプト）が渡す。
// 出力は release/<出力ディレクトリ名>/<ファイル名>。
//
// CGO は使わない。SQLite が純 Go の実装なので不要で、
// Windows 上で NDK の clang を指定すると Windows のバイナリが出てしまう。
//
// バージョンは package.json の version を -ldflags -X main.version で埋める（autolog version）。
//
// Windows 向けのときは、同じ cmd/autolog から2つ作る。
//   - autolog.exe: コンソールの CLI（インストーラーと手動の操作が使う）
//   - autologw.exe: -H windowsgui のウィンドウなし（タスクとトレイが使う。黒いコンソール画面を出さない）
// どちらにも exe のアイコン（src/autolog/cmd/autolog/assets/autolog.ico）を埋める。
// gkill と同じく rsrc で .syso を作り、ビルドが終わったら消す（リポジトリには置かない）。

import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";

const [target, fileName] = process.argv.slice(2);
if (!target || !fileName) {
  console.error("使い方: node src/tools/build_go.mjs <出力ディレクトリ名> <ファイル名>");
  process.exit(1);
}

const repoRoot = path.resolve(import.meta.dirname, "..", "..");
const moduleDir = path.join(repoRoot, "src", "autolog");
const cmdDir = path.join(moduleDir, "cmd", "autolog");
const outDir = path.join(repoRoot, "release", target);
const outFile = path.join(outDir, fileName);
const version = JSON.parse(readFileSync(path.join(repoRoot, "package.json"), "utf8")).version;
const ldflags = `-s -w -X main.version=${version}`;

mkdirSync(outDir, { recursive: true });

function goBuild(extraLdflags, output) {
  execFileSync(
    "go",
    ["build", "-trimpath", "-ldflags", `${ldflags}${extraLdflags}`, "-o", output, "./cmd/autolog"],
    { cwd: moduleDir, stdio: "inherit" },
  );
  console.log(`${target}: ${path.relative(repoRoot, output)}`);
}

// findRsrc は rsrc の場所を返す。PATH に無ければ go install の保存先を見る。
function findRsrc() {
  const name = process.platform === "win32" ? "rsrc.exe" : "rsrc";
  for (const dir of (process.env.PATH ?? "").split(path.delimiter)) {
    if (dir && existsSync(path.join(dir, name))) return path.join(dir, name);
  }
  const gopath = process.env.GOPATH || path.join(os.homedir(), "go");
  const candidate = path.join(gopath, "bin", name);
  return existsSync(candidate) ? candidate : null;
}

if (process.env.GOOS !== "windows") {
  goBuild("", outFile);
} else {
  const arch = process.env.GOARCH || "amd64";
  // 名前に _windows_<arch> を付けると、そのプラットフォームのビルドにだけ入る（並べて走る Linux 向けに混ざらない）。
  const syso = path.join(cmdDir, `rsrc_windows_${arch}.syso`);
  const rsrc = findRsrc();
  if (rsrc) {
    execFileSync(rsrc, ["-ico", path.join(cmdDir, "assets", "autolog.ico"), "-arch", arch, "-o", syso], { stdio: "inherit" });
  } else {
    console.warn("warning: rsrc が見つからないため、exe にアイコンを埋めない（go install github.com/akavel/rsrc@latest）");
  }
  try {
    goBuild("", outFile);
    const guiName = fileName.replace(/\.exe$/i, "") + "w.exe";
    goBuild(" -H windowsgui", path.join(outDir, guiName));
  } finally {
    rmSync(syso, { force: true });
  }
}

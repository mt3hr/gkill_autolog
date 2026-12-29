// Windows インストーラー gkill_autolog_setup_<バージョン>.exe を作る。
//
//   npm run build_windows_installer            … build/installer/out/ に作る（配らない）
//   node src/tools/build_windows_installer.mjs --release
//                                              … npm run release だけが使う。exe は作り直さず release/windows_amd64/ のものを使い、
//                                                出来たインストーラーを release/ にも置く
//
// 作るもの（build/installer/ の下。追跡しない）:
//   autolog.exe / autologw.exe … build_go.mjs と同じフラグとアイコン（autologw.exe は -H windowsgui）
//   chrome_ext/                … 拡張の実行に要るファイルだけ（テスト・README・installed_settings.json は除く）
//   LICENSE.txt / LICENSES_DEPENDENCE.txt … このリポジトリと依存のライセンス
//   out/gkill_autolog_setup_<バージョン>.exe
//
// 画面と呼び出しは src/installer/windows/autolog.iss、処理は autolog.exe の setup / autostart にある。
// ISCC.exe（Inno Setup 6）が見つからなければ止める（何も知らせずに省略しない）。

import { spawnSync } from "node:child_process";
import { copyFileSync, cpSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";

const repoRoot = path.resolve(import.meta.dirname, "..", "..");
const buildDir = path.join(repoRoot, "build", "installer");
const issPath = path.join(repoRoot, "src", "installer", "windows", "autolog.iss");
const extSrcDir = path.join(repoRoot, "src", "chrome_ext");

// installerFileName は出来上がるインストーラーの名前（autolog.iss の OutputBaseFilename と同じ形）。
export function installerFileName(version) {
  return `gkill_autolog_setup_${version}.exe`;
}

// isExtensionRuntimeFile は拡張のフォルダから同梱するファイルかを返す。
// テストと README は実行に要らない。installed_settings.json はインストール先で setup apply が書くもので、
// 開発中の手元の値を配らない。
export function isExtensionRuntimeFile(name) {
  if (name.endsWith(".test.mjs")) return false;
  if (name === "README.md" || name === "installed_settings.json") return false;
  return true;
}

// findISCC は ISCC.exe を探す。PATH → Inno Setup 6 のデフォルトのインストール先（全利用者・利用者単位）の順。
export function findISCC(env = process.env, exists = existsSync) {
  const candidates = [];
  for (const dir of (env.PATH || env.Path || "").split(path.delimiter)) {
    if (dir) candidates.push(path.join(dir, "ISCC.exe"));
  }
  const bases = [env["ProgramFiles(x86)"], env.ProgramFiles, env.LOCALAPPDATA && path.join(env.LOCALAPPDATA, "Programs")];
  for (const base of bases.filter(Boolean)) {
    candidates.push(path.join(base, "Inno Setup 6", "ISCC.exe"));
  }
  return candidates.find((candidate) => exists(candidate)) ?? null;
}

function run(command, args, options = {}) {
  const res = spawnSync(command, args, { stdio: "inherit", ...options });
  if (res.error) throw new Error(`${command} を起動できません: ${res.error.message}`);
  if (res.status !== 0) throw new Error(`${command} ${args.join(" ")} が失敗しました（終了コード ${res.status}）`);
}

function copyExtension(destDir) {
  mkdirSync(destDir, { recursive: true });
  for (const entry of readdirSync(extSrcDir, { withFileTypes: true })) {
    const from = path.join(extSrcDir, entry.name);
    const to = path.join(destDir, entry.name);
    if (entry.isDirectory()) {
      cpSync(from, to, { recursive: true });
    } else if (isExtensionRuntimeFile(entry.name)) {
      copyFileSync(from, to);
    }
  }
}

function main() {
  if (process.platform !== "win32") {
    throw new Error("インストーラーは Windows で作る（ISCC.exe が要る）");
  }
  const release = process.argv.includes("--release");
  const version = JSON.parse(readFileSync(path.join(repoRoot, "package.json"), "utf8")).version;

  const iscc = findISCC();
  if (!iscc) {
    throw new Error("ISCC.exe（Inno Setup 6）が見つからない。winget install JRSoftware.InnoSetup で入れてから実行すること");
  }

  // 1. exe を作る（build_go.mjs が autolog.exe と autologw.exe を release/windows_amd64/ に出す）。
  //    --release は npm run release の build_x_compile が作った直後なので、作り直さずそれを使う
  if (!release) {
    run(process.execPath, [path.join(repoRoot, "src", "tools", "build_go.mjs"), "windows_amd64", "autolog.exe"], {
      env: { ...process.env, CGO_ENABLED: "0", GOOS: "windows", GOARCH: "amd64" },
    });
  }

  // 2. build/installer/ に揃える。前回の残りを混ぜない
  rmSync(buildDir, { recursive: true, force: true });
  mkdirSync(buildDir, { recursive: true });
  for (const name of ["autolog.exe", "autologw.exe"]) {
    const from = path.join(repoRoot, "release", "windows_amd64", name);
    if (!existsSync(from)) throw new Error(`${path.relative(repoRoot, from)} が無い（npm run build で作る）`);
    copyFileSync(path.join(repoRoot, "release", "windows_amd64", name), path.join(buildDir, name));
  }
  for (const name of ["LICENSE", "LICENSES_DEPENDENCE"]) copyFileSync(path.join(repoRoot, name), path.join(buildDir, `${name}.txt`));
  copyExtension(path.join(buildDir, "chrome_ext"));

  // 3. ISCC
  run(iscc, ["/Q", `/DAppVersion=${version}`, `/DBuildDir=${buildDir}`, issPath]);
  const built = path.join(buildDir, "out", installerFileName(version));
  if (!existsSync(built)) throw new Error(`ISCC の出力が無い: ${built}`);
  console.log(`installer: ${path.relative(repoRoot, built)}`);

  if (release) {
    const dest = path.join(repoRoot, "release", installerFileName(version));
    copyFileSync(built, dest);
    console.log(`release: ${path.relative(repoRoot, dest)}`);
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  try {
    main();
  } catch (err) {
    console.error(err.message);
    process.exit(1);
  }
}

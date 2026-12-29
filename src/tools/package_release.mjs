// 編集前に読む: .claude/skills/autolog-release/SKILL.md（この領域で必ず守る条件の定義元）
//
// ビルド済みの実行ファイル・APK・拡張を、GitHub Releases に載せる名前の配布物にまとめる。
//
//   node src/tools/package_release.mjs
//
// zip は fflate で作る。Windows で動かしても、Linux と Termux の実行権限を zip に記録できるため。
// 入れるファイルは git が追跡しているものだけから選ぶ。手元の src/scripts/autolog.env（認証情報入り）や
// src/chrome_ext/installed_settings.json（共有トークン入り）を、フォルダごと入れてしまわないように。

import { copyFileSync, existsSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";
import { zipSync } from "fflate";
import { ROOT, gateRecordPath, git, releaseAttestationName } from "./attestation.mjs";
import { installerFileName, isExtensionRuntimeFile } from "./build_windows_installer.mjs";

const LICENSES = ["LICENSE", "LICENSES_DEPENDENCE"];
const LINUX_ARCHES = ["amd64", "arm64", "arm"];

export const trackedFiles = (root = ROOT) => git(["ls-files"], { cwd: root }).stdout.split("\n");

/**
 * zip ごとの中身。files は { from: リポジトリからのパス, to: zip の中のパス, exec: 実行権限 }。
 *
 * Linux の zip はリポジトリと同じ並びにする。スクリプトは自分の3つ上のフォルダにある autolog を探す
 * （src/scripts/linux/_autolog.sh）ので、展開した場所でそのまま動く。
 */
export function zipPlans(version, tracked) {
  const top = "gkill_autolog";
  const licenses = LICENSES.map((name) => ({ from: name, to: `${top}/${name}` }));
  const linuxScripts = tracked
    .filter((f) => f.startsWith("src/scripts/linux/") || f === "src/scripts/autolog.env.example")
    .map((f) => ({ from: f, to: `${top}/${f}`, exec: f.endsWith(".sh") }));
  const extTop = "gkill_autolog_chrome_ext";
  const extension = tracked
    .filter((f) => f.startsWith("src/chrome_ext/") && isExtensionRuntimeFile(path.posix.basename(f)))
    .map((f) => ({ from: f, to: `${extTop}/${f.slice("src/chrome_ext/".length)}` }));

  return [
    {
      name: `windows_amd64_gkill_autolog_${version}.zip`,
      files: [
        { from: "release/windows_amd64/autolog.exe", to: `${top}/autolog.exe` },
        { from: "release/windows_amd64/autologw.exe", to: `${top}/autologw.exe` },
        ...licenses,
      ],
    },
    ...LINUX_ARCHES.map((arch) => ({
      name: `linux_${arch}_gkill_autolog_${version}.zip`,
      files: [{ from: `release/linux_${arch}/autolog`, to: `${top}/autolog`, exec: true }, ...linuxScripts, ...licenses],
    })),
    {
      name: `android_arm64_gkill_autolog_${version}.zip`,
      files: [{ from: "release/android_arm64/autolog", to: `${top}/autolog`, exec: true }, ...licenses],
    },
    {
      name: `gkill_autolog_chrome_ext_${version}.zip`,
      files: [...extension, { from: "LICENSE", to: `${extTop}/LICENSE` }],
    },
  ];
}

export const apkName = (version) => `gkill_autolog_${version}.apk`;

/** 公開するファイルの一覧。SHA256SUMS に載せる順。 */
export function releaseArtifacts(version, tracked) {
  return [
    installerFileName(version),
    ...zipPlans(version, tracked).map((plan) => plan.name),
    apkName(version),
    releaseAttestationName(version),
  ];
}

/** zip のバイト列を作る。read はパスから中身を返す関数。 */
export function buildZip(files, read) {
  const entries = {};
  for (const { from, to, exec } of files) {
    // os: 3 は Unix。上位16ビットがファイルの種類と権限になる。
    entries[to] = [new Uint8Array(read(from)), { os: 3, attrs: ((exec ? 0o100755 : 0o100644) << 16) >>> 0, level: 9 }];
  }
  return zipSync(entries);
}

function main() {
  const { version } = JSON.parse(readFileSync(path.join(ROOT, "package.json"), "utf8"));
  const releaseDir = path.join(ROOT, "release");
  const read = (file) => readFileSync(path.join(ROOT, file));

  for (const { name, files } of zipPlans(version, trackedFiles())) {
    writeFileSync(path.join(releaseDir, name), buildZip(files, read));
    console.log(`package: release/${name}（${files.length} ファイル）`);
  }
  copyFileSync(path.join(releaseDir, "android_apk", "gkill_autolog.apk"), path.join(releaseDir, apkName(version)));
  if (!existsSync(gateRecordPath())) throw new Error("リリース前の検査の記録が無い。npm run release から実行すること");
  copyFileSync(gateRecordPath(), path.join(releaseDir, releaseAttestationName(version)));
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) main();

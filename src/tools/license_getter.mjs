// 編集前に読む: .claude/skills/autolog-release/SKILL.md（この領域で必ず守る条件の定義元）
//
// 配布物に入る依存のライセンスを集めて、リポジトリ直下の LICENSES_DEPENDENCE に書く。
//
//   npm run license_getter      （JDK と Android SDK が要る）
//
//   1. Go  … autolog に実際に組み込まれるモジュール（全プラットフォーム分）と Go 自体。本文全文
//   2. Android … APK に入るライブラリ（releaseRuntimeClasspath）。名前と URL
//
// npm のパッケージはビルドにしか使わず、Chrome 拡張も外部のライブラリを使わないので、対象が無い。
// 依存を変えたら実行し直す。go.mod のバージョンと食い違うと src/tools/__tests__/release.test.mjs が失敗する。

import { execFileSync, execSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { pathToFileURL } from "node:url";
import { ROOT } from "./attestation.mjs";

const MAX_BUFFER = 64 * 1024 * 1024;
const TARGETS = [["windows", "amd64"], ["linux", "amd64"], ["linux", "arm64"], ["linux", "arm"], ["android", "arm64"]];
const LICENSE_FILE = /^(licen[cs]e|copying|notice|unlicense)([.-].*)?$/i;

const lf = (text) => text.replace(/\r\n?/g, "\n").trimEnd();

function goSection() {
  const cwd = path.join(ROOT, "src", "autolog");
  const go = (args, env = {}) =>
    execFileSync("go", args, { cwd, encoding: "utf8", maxBuffer: MAX_BUFFER, env: { ...process.env, CGO_ENABLED: "0", ...env } }).trim();

  const modules = new Map();
  for (const [GOOS, GOARCH] of TARGETS) {
    const format = "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}";
    for (const line of go(["list", "-deps", "-f", format, "./cmd/autolog"], { GOOS, GOARCH }).split("\n")) {
      const [id, dir] = line.trim().split("\t");
      if (dir) modules.set(id, dir);
    }
  }
  const [version, goroot] = go(["env", "GOVERSION", "GOROOT"]).split(/\r?\n/);
  const entries = [[`Go ${version.replace(/^go/, "")}`, goroot], ...[...modules].sort(([a], [b]) => (a < b ? -1 : 1))];

  return entries.map(([id, dir]) => {
    const files = readdirSync(dir, { withFileTypes: true }).filter((e) => e.isFile() && LICENSE_FILE.test(e.name));
    if (files.length === 0) throw new Error(`ライセンスのファイルが見つからない: ${id}`);
    const texts = files.map((f) => `[${f.name}]\n\n${lf(readFileSync(path.join(dir, f.name), "utf8"))}`);
    return `=== ${id} ===\n${texts.join("\n\n")}`;
  });
}

// 解決した依存ごとに POM を取り寄せ、ライセンスの名前と URL を読む。親の POM にだけ書かれているものもあるので、親もたどる。
const INIT_SCRIPT = String.raw`
allprojects { p ->
  p.tasks.register("licenseReport") {
    doLast {
      def pomOf = { group, name, version ->
        def dep = p.dependencies.create("$group:$name:$version@pom")
        def conf = p.configurations.detachedConfiguration(dep)
        conf.transitive = false
        new groovy.xml.XmlSlurper(false, false).parse(conf.singleFile)
      }
      def licensesOf
      licensesOf = { group, name, version, depth ->
        def pom = pomOf(group, name, version)
        def found = pom.licenses.license.collect { [name: it.name.text().trim(), url: it.url.text().trim()] }
        if (found || depth > 5 || !pom.parent.artifactId.text()) return found
        licensesOf(pom.parent.groupId.text(), pom.parent.artifactId.text(), pom.parent.version.text(), depth + 1)
      }
      def ids = p.configurations.getByName("releaseRuntimeClasspath").incoming.resolutionResult.allComponents*.id
        .findAll { it instanceof org.gradle.api.artifacts.component.ModuleComponentIdentifier }
      new File(p.property("licenseOut")).text = groovy.json.JsonOutput.toJson(
        ids.collect { [id: "$it.group:$it.module:$it.version".toString(), licenses: licensesOf(it.group, it.module, it.version, 0)] })
    }
  }
}
`;

function androidSection() {
  const androidDir = path.join(ROOT, "src", "android");
  const tmpDir = mkdtempSync(path.join(os.tmpdir(), "autolog-license-"));
  try {
    const init = path.join(tmpDir, "license.init.gradle");
    const out = path.join(tmpDir, "out.json");
    writeFileSync(init, INIT_SCRIPT);
    const gradlew = process.platform === "win32" ? `"${path.join(androidDir, "gradlew.bat")}"` : "./gradlew";
    execSync(`${gradlew} :app:licenseReport -I "${init}" "-PlicenseOut=${out}" --no-configuration-cache --quiet`, { cwd: androidDir, stdio: "inherit" });
    const deps = JSON.parse(readFileSync(out, "utf8")).sort((a, b) => (a.id < b.id ? -1 : 1));
    if (deps.length === 0) throw new Error("Android の依存が1つも取れなかった");
    return deps.map(({ id, licenses }) => {
      if (licenses.length === 0) throw new Error(`POM からライセンスが分からない: ${id}`);
      return `=== ${id} ===\n${licenses.map((l) => `${l.name} ${l.url}`.trim()).join("\n")}`;
    });
  } finally {
    rmSync(tmpDir, { recursive: true, force: true });
  }
}

function main() {
  if (!existsSync(path.join(ROOT, "src", "android", "gradlew"))) throw new Error("gradlew が無い");
  const goEntries = goSection();
  const androidEntries = androidSection();
  // 全部集まってから書く。途中で失敗したとき、今ある一覧を欠けたものに置き換えない。
  writeFileSync(path.join(ROOT, "LICENSES_DEPENDENCE"), [
    "gkill_autolog に含まれるソフトウェアのライセンス",
    "",
    "########## autolog（Windows・Linux・Android） ##########",
    "",
    goEntries.join("\n\n"),
    "",
    "########## Android アプリ ##########",
    "",
    androidEntries.join("\n\n"),
    "",
  ].join("\n"));
  console.log(`LICENSES_DEPENDENCE を書いた（Go ${goEntries.length} 件 / Android ${androidEntries.length} 件）`);
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) main();

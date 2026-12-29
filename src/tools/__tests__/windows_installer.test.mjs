// Windows インストーラー（src/installer/windows/autolog.iss）のテスト。
//
//   - autolog.iss が呼ぶ autolog.exe のサブコマンドが、すべて登録されていること
//     （サブコマンドを改名・削除しても Inno のビルドは通り、インストールの最中に初めて失敗する）
//   - 画面が setup apply へ渡すキーを、setup apply がすべて読むこと（綴りを違えるとエラーも出ずに無視される）
//   - [Code] に処理（DB・HTTP・schtasks・ファイルの直接操作）が無いこと（処理は Go の setup / autostart に置く約束）
//   - パスワードをコマンドラインに載せないこと
//   - 7言語（gkill と同じ）の文言がそろっていること（欠けると Inno は何も知らせずに英語のデフォルトで出す）と、画面の言語を setup apply へ渡すこと
//   - build_windows_installer.mjs の同梱するファイルの選び方と ISCC の探し方
//
//   npm run test_tools

import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { describe, test } from "node:test";
import { findISCC, installerFileName, isExtensionRuntimeFile } from "../build_windows_installer.mjs";

const repoRoot = path.resolve(import.meta.dirname, "..", "..", "..");
const read = (...parts) => readFileSync(path.join(repoRoot, ...parts), "utf8");
const ISS = read("src", "installer", "windows", "autolog.iss");
const CMD_DIR = path.join(repoRoot, "src", "autolog", "cmd", "autolog");
const MAIN_GO = read("src", "autolog", "cmd", "autolog", "main.go");
const SETUP_GO = read("src", "autolog", "internal", "setup", "setup.go");

function codeSection() {
  const index = ISS.indexOf("\n[Code]");
  assert.ok(index > 0, "[Code] が無い");
  return ISS.slice(index);
}

// cmd/autolog の Go ファイルから、Use: "名前" で定義したコマンドの名前を集める
function definedCommands() {
  const names = new Set();
  for (const file of readdirSync(CMD_DIR).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"))) {
    for (const m of readFileSync(path.join(CMD_DIR, file), "utf8").matchAll(/Use:\s+"(\w+)"/g)) names.add(m[1]);
    // autostart の register / unregister / start / stop は sub("名前", ...) で作る
    for (const m of readFileSync(path.join(CMD_DIR, file), "utf8").matchAll(/\bsub\("(\w+)"/g)) names.add(m[1]);
  }
  return names;
}

describe("autolog.iss", () => {
  test("呼ぶサブコマンドがすべて autolog に登録されている", () => {
    const invoked = new Set();
    for (const m of ISS.matchAll(/['"](setup|autostart) (\w+)/g)) invoked.add(`${m[1]} ${m[2]}`);
    assert.deepEqual([...invoked].sort(), ["autostart stop", "autostart unregister", "setup apply", "setup detect"]);

    assert.match(MAIN_GO, /newSetupCmd\(\)/);
    assert.match(MAIN_GO, /newAutostartCmd\(\)/);
    const commands = definedCommands();
    for (const name of ["setup", "detect", "apply", "autostart", "stop", "unregister"]) {
      assert.ok(commands.has(name), `cmd/autolog に ${name} が無い`);
    }
    // 試験用の引数で渡すフラグ（--home は全サブコマンド共通、--task_prefix は setup と autostart の両方）
    assert.match(MAIN_GO, /PersistentFlags\(\)\.StringVar\(&home, "home"/);
    for (const file of ["cmd_setup.go", "cmd_autostart.go"]) {
      assert.match(readFileSync(path.join(CMD_DIR, file), "utf8"), /PersistentFlags\(\)\.StringVar\([^,]+, "task_prefix"/, file);
    }
    assert.match(read("src", "autolog", "cmd", "autolog", "cmd_setup.go"), /Flags\(\)\.StringVar\(&input, "input"/);
  });

  test("画面が setup apply へ渡すキーを、setup apply がすべて読む", () => {
    const written = new Set([...codeSection().matchAll(/AddLine\('(\w+)'/g)].map((m) => m[1]));
    assert.ok(written.size > 0);
    const readKeys = new Set([
      ...[...SETUP_GO.matchAll(/in\["(\w+)"\]/g)].map((m) => m[1]),
      // 集める対象は collectKeys の {"collect_app", config.EnvCollectApp} の形で読む
      ...[...SETUP_GO.matchAll(/\{"(\w+)", config\.Env\w+\}/g)].map((m) => m[1]),
    ]);
    for (const key of written) {
      assert.ok(readKeys.has(key), `setup apply が ${key} を読まない（綴りの違いはエラーも出ずに無視される）`);
    }
  });

  test("[Code] に処理を持たない（DB・HTTP・タスク登録・直接のファイル操作は Go 側）", () => {
    const code = codeSection().toLowerCase();
    for (const forbidden of [".db", "http.", "winhttp", "schtasks", "sqlite", "createoleobject", "copyfile", "renamefile", "createdir", "savestringtofile("]) {
      assert.ok(!code.includes(forbidden), `[Code] に ${forbidden} がある`);
    }
    // 外部コマンドとして起動してよいのは autolog.exe（インストール済みのものか、{tmp} に取り出したこれから入れるもの）と、
    // 保守の画面から起動するアンインストーラー（ShellExec の第1引数は ''）だけ
    const execs = [...codeSection().matchAll(/\b(Exec|ExecAndCaptureOutput|ShellExec)\(([^,]*),\s*([^,]*),/g)].map((m) => ({ target: m[2].trim(), params: m[3].trim() }));
    assert.ok(execs.length > 0);
    for (const { target, params } of execs) {
      if (target === "ExpandConstant('{tmp}\\autolog.exe')") {
        // これから入れるバージョンは画面の初期値を埋めるためだけに呼ぶ（何も書かない）
        assert.ok(params.startsWith("'setup detect'"), params);
        continue;
      }
      assert.ok(target === "ExpandConstant('{app}\\autolog.exe')" || target === "''", target);
    }
  });

  test("パスワードをコマンドラインに載せない（入力ファイル経由）", () => {
    const code = codeSection();
    assert.match(code, /'setup apply --input '/);
    assert.doesNotMatch(code, /--password|--auto_password/);
    // 入力ファイルは {tmp}（インストーラーが終わると消える）に置き、setup apply は読んだら消す
    assert.match(code, /ExpandConstant\('\{tmp\}\\autolog_setup_input\.txt'\)/);
    assert.match(SETUP_GO, /os\.Remove\(inputPath\)/);
  });

  test("gkill と同じ7言語に、同じ文言がそろっている", () => {
    const LANGS = ["en", "ja", "zh", "ko", "es", "fr", "de"];
    const languages = [...ISS.matchAll(/^Name: "(\w+)"; MessagesFile: "([^"]+)"/gm)].map((m) => m[1]);
    // 先頭は英語（LanguageDetectionMethod=uilanguage で7言語のどれにも当たらないときに選ばれる）
    assert.deepEqual(languages, LANGS);
    assert.match(ISS, /^LanguageDetectionMethod=uilanguage$/m);

    const messages = [...ISS.matchAll(/^(en|ja|zh|ko|es|fr|de)\.(\w+)=(.*)$/gm)].map((m) => ({ lang: m[1], key: m[2], text: m[3].trim() }));
    const keysOf = (lang) => messages.filter((m) => m.lang === lang).map((m) => m.key).sort();
    assert.ok(keysOf("ja").length > 0);
    for (const lang of LANGS) assert.deepEqual(keysOf(lang), keysOf("ja"), lang);
    for (const m of messages) assert.notEqual(m.text, "", `${m.lang}.${m.key} が空`);
    // プレースホルダ（%1 %2）と改行（%n）の数は言語ごとに同じ
    for (const key of keysOf("ja")) {
      const text = (lang) => messages.find((m) => m.lang === lang && m.key === key).text;
      const placeholders = (lang) => (text(lang).match(/%\d/g) ?? []).sort().join();
      const breaks = (lang) => (text(lang).match(/%n/g) ?? []).length;
      for (const lang of LANGS) {
        assert.equal(placeholders(lang), placeholders("ja"), `${lang}.${key}`);
        assert.equal(breaks(lang), breaks("ja"), `${lang}.${key} の %n`);
      }
    }
    // [Code] と [Run] が引く文言は定義済み
    const defined = new Set(keysOf("ja"));
    for (const m of ISS.matchAll(/CustomMessage\('(\w+)'\)|\{cm:(\w+)/g)) {
      const key = m[1] ?? m[2];
      assert.ok(defined.has(key), `${key} が [CustomMessages] に無い`);
    }
  });

  test("画面の言語を setup apply へ渡す（config.env に言語が無いときだけ書くのは setup apply の役目）", () => {
    assert.match(codeSection(), /AddLine\('language', ActiveLanguage\)/);
    assert.match(SETUP_GO, /in\["language"\]/);
  });

  test("BOM 付きの UTF-8 で保存されている（BOM が無いと ISCC が ANSI と読み、日本語の文言が化ける）", () => {
    assert.equal(ISS.charCodeAt(0), 0xfeff);
  });

  test("利用者単位のインストール（UAC なし）で、デフォルトの保存先と記録の保存先が分かれている", () => {
    assert.match(ISS, /^PrivilegesRequired=lowest$/m);
    assert.match(ISS, /^DefaultDirName=\{localappdata\}\\Programs\\gkill_autolog$/m);
    // Restart Manager に止めさせない（止めるのは autostart stop。強制終了だと collector_stop が残らない）
    assert.match(ISS, /^CloseApplications=no$/m);
  });

  test("アンインストールは、入れたときと同じ記録の保存先とタスク名で止める（試験のプレフィックスで入れたものを本番の名前で消さない）", () => {
    assert.match(ISS, /ValueName: "AutologHomeDir"/);
    assert.match(ISS, /ValueName: "TaskPrefix"/);
    assert.match(codeSection(), /IsUninstaller\(\)[\s\S]*?RegQueryStringValue\(HKCU, InstallerKey, 'TaskPrefix'/);
  });
});

describe("build_windows_installer", () => {
  test("拡張はテスト・README・手元の installed_settings.json を同梱しない", () => {
    assert.equal(isExtensionRuntimeFile("background.js"), true);
    assert.equal(isExtensionRuntimeFile("manifest.json"), true);
    assert.equal(isExtensionRuntimeFile("background.test.mjs"), false);
    assert.equal(isExtensionRuntimeFile("README.md"), false);
    assert.equal(isExtensionRuntimeFile("installed_settings.json"), false);
  });

  test("拡張の manifest が指すファイルはどれも同梱される", () => {
    const manifest = JSON.parse(read("src", "chrome_ext", "manifest.json"));
    const referenced = [
      manifest.background?.service_worker,
      manifest.options_page,
      manifest.options_ui?.page,
      ...(manifest.content_scripts ?? []).flatMap((c) => c.js ?? []),
    ].filter(Boolean);
    assert.ok(referenced.length > 0);
    for (const file of referenced) assert.equal(isExtensionRuntimeFile(path.basename(file)), true, file);
  });

  test("インストーラーの名前は autolog.iss の OutputBaseFilename と同じ形", () => {
    assert.match(ISS, /^OutputBaseFilename=gkill_autolog_setup_\{#AppVersion\}$/m);
    assert.equal(installerFileName("1.2.3"), "gkill_autolog_setup_1.2.3.exe");
  });

  test("ISCC は PATH → Inno Setup 6 のデフォルトの保存先（全利用者・利用者単位）の順に探す", () => {
    // 「C:」の「:」は Linux では PATH の区切りになるので、実行している OS の絶対パスで組み立てる
    const bin = (name) => path.resolve(name);
    const env = { PATH: [bin("bin1"), bin("bin2")].join(path.delimiter), ProgramFiles: "C:\\PF", LOCALAPPDATA: "C:\\LAD" };
    const userScope = path.join("C:\\LAD", "Programs", "Inno Setup 6", "ISCC.exe");
    assert.equal(findISCC(env, (p) => p === userScope), userScope);
    const onPath = path.join(bin("bin2"), "ISCC.exe");
    assert.equal(findISCC(env, (p) => p === onPath || p === userScope), onPath);
    assert.equal(findISCC(env, () => false), null);
  });
});

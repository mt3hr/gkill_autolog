// Android の収集アプリをビルドする。
//
//   npm run build_android_apk        （先に build_android_arm64 で autolog を作る）
//   node src/tools/build_apk.mjs embed （autolog を入れるだけ。手動で gradlew を実行するときに使う）
//   npm run test_android             （単体テストと lint。autolog は要らない）
//
// APK には android/arm64 の autolog を libautolog.so として入れ、アプリから実行する（sync/GkillSync.kt）。
//
// バージョンは package.json の version から決める。
// versionCode は major*10000 + minor*100 + patch（1.0.0 なら 10000）。
// Android は versionCode の引き下げを拒むので、上げ忘れると入れ替えられなくなる。
//
// 出力は release/android_apk/gkill_autolog.apk。
//
// release ビルドで作る。debug ビルドは debuggable なうえ、署名鍵が
// 機械ごとの debug keystore になるため、別の機械で組み直すと署名不一致で
// 上書きできず、アンインストール（＝未書き出しの記録の喪失）を強いられる。
// 署名の設定は ~/.gradle/gradle.properties か環境変数から読む
// （リポジトリには置かない。作り方は documents/reverse/dev-setup.md）。

import { execSync } from "node:child_process";
import { chmodSync, copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import process from "node:process";

const repoRoot = path.resolve(import.meta.dirname, "..", "..");
const androidDir = path.join(repoRoot, "src", "android");
const outDir = path.join(repoRoot, "release", "android_apk");

const { version } = JSON.parse(readFileSync(path.join(repoRoot, "package.json"), "utf8"));

// 1.0.0-dev のような末尾の文字列は versionCode の計算から外す。
const [major = 0, minor = 0, patch = 0] = version.replace(/-.*$/, "").split(".").map(Number);
const versionCode = major * 10000 + minor * 100 + patch;

const mode = process.argv[2] ?? "release";

if (mode !== "test") embedAutolog();
if (mode === "embed") process.exit(0);

// gradlew は Unix のシェルスクリプト。CRLF だと実行できないので均しておく。
// .gitattributes で LF に固定しているが、手元で変わっていることがある。
const gradlew = path.join(androidDir, "gradlew");
writeFileSync(gradlew, readFileSync(gradlew, "utf8").replace(/\r\n/g, "\n"));
try {
  chmodSync(gradlew, 0o755);
} catch {
  // Windows では chmod は働かないが、gradlew.bat を使うので問題ない。
}

// Windows では絶対パスで呼ぶ。cwd を指定しても cmd が
// カレントディレクトリの gradlew.bat を見つけてくれないことがある。
const command =
  process.platform === "win32" ? `"${path.join(androidDir, "gradlew.bat")}"` : "./gradlew";

function gradle(args) {
  execSync(`${command} ${args}`, { cwd: androidDir, stdio: "inherit" });
}

if (mode === "test") {
  gradle(":app:testDebugUnitTest :app:lintDebug");
  process.exit(0);
}

gradle(`assembleRelease -PversionName=${version} -PversionCode=${versionCode}`);

mkdirSync(outDir, { recursive: true });
const built = path.join(androidDir, "app", "build", "outputs", "apk", "release", "app-release.apk");
const released = path.join(outDir, "gkill_autolog.apk");
copyFileSync(built, released);

console.log(`android_apk: ${path.relative(repoRoot, released)} (${version} / ${versionCode})`);

// 同梱する autolog を jniLibs へ入れる。
//
// lib/<ABI>/ に1つでもファイルがあると、Android は一致する ABI が無い端末へのインストールを断る。
// arm64 だけにすると、これまで使えていた 32bit ARM の端末に入らなくなる。
// そのため、ほかの ABI には中身の無いファイルを置く。アプリは同梱の有無を見て、使えない理由を表示する。
function embedAutolog() {
  const built = path.join(repoRoot, "release", "android_arm64", "autolog");
  if (!existsSync(built)) {
    throw new Error("release/android_arm64/autolog がありません。先に npm run build_android_arm64 を実行してください");
  }
  const jniLibs = path.join(androidDir, "app", "src", "main", "jniLibs");
  // エミュレーターでの確認用に入れた別の ABI の autolog が、配布する APK に残らないように作り直す。
  rmSync(jniLibs, { recursive: true, force: true });
  mkdirSync(path.join(jniLibs, "arm64-v8a"), { recursive: true });
  copyFileSync(built, path.join(jniLibs, "arm64-v8a", "libautolog.so"));
  for (const abi of ["armeabi-v7a", "x86", "x86_64"]) {
    mkdirSync(path.join(jniLibs, abi), { recursive: true });
    writeFileSync(path.join(jniLibs, abi, "libautolog_unsupported.so"), "gkill autolog: this ABI is not supported\n");
  }
}

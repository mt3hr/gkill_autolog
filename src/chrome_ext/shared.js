// Service Worker と設定画面が共有する定数。
//
// 以前は両方で同じ文字列を宣言していた。片方だけ直すと、設定画面が書いた値を
// Service Worker が読まない（保存したのに送られない）という、気づきにくい
// 不具合になるので、1か所にまとめてある。

// chrome.storage.local のキー。
export const KEY_SETTINGS = "settings";
export const KEY_QUEUE = "queue";

// DEFAULT_ENDPOINT は Chrome 拡張の受信サーバー (autolog collect が開く HTTP サーバ) のデフォルト。
// Go 側の config.DefaultIngestAddr と揃えること。
export const DEFAULT_ENDPOINT = "http://127.0.0.1:19921/ingest";

// ---------------------------------------------------------------- インストーラーの設定
//
// Windows のインストーラーは、拡張のフォルダに installed_settings.json を書く。
//   {"endpoint": "http://127.0.0.1:<port>/ingest", "token": "<共有トークン>", "revision": <整数>}
// これを読んで settings へコピーすれば、利用者がトークンを設定画面へ貼り付けなくても送り始める。
// 受信ポートを変えるとインストーラーが revision を上げるので、
// Chrome を再起動しなくても次の送信で追従する。

export const INSTALLED_SETTINGS_FILE = "installed_settings.json";

// KEY_INSTALLED_REVISION はコピー済みの installed_settings.json の revision。
// settings とは別のキーに持つ。設定画面の保存は settings を {endpoint, token} で
// 丸ごと書き換えるので、同じキーに持つと保存のたびに消え、次の送信で
// インストーラーの値が手動で直した設定を上書きしてしまう。
export const KEY_INSTALLED_REVISION = "installedSettingsRevision";

// readInstalledSettings は installed_settings.json を読んで検査する。
// ファイルが無い・読めない・正しくない・欄が欠けている場合は null を返す
// （今の設定を保つ。半端な値で上書きしない）。
export async function readInstalledSettings() {
  let text;
  try {
    // 拡張自身のオリジンからの取得なので host_permissions は要らない。
    // ファイルが無いと Chrome は 404 ではなく取得の失敗で返すことがある。
    const response = await fetch(chrome.runtime.getURL(INSTALLED_SETTINGS_FILE), { cache: "no-store" });
    if (!response.ok) {
      return null;
    }
    text = await response.text();
  } catch {
    return null;
  }

  let data;
  try {
    data = JSON.parse(text);
  } catch {
    console.warn("gkill autolog: installed_settings.json が JSON として読めない。今の設定を保つ");
    return null;
  }
  if (!data || typeof data !== "object") {
    return null;
  }
  const endpoint = typeof data.endpoint === "string" ? data.endpoint.trim() : "";
  const token = typeof data.token === "string" ? data.token.trim() : "";
  if (!endpoint || !token || !Number.isSafeInteger(data.revision)) {
    console.warn("gkill autolog: installed_settings.json の欄が欠けている。今の設定を保つ");
    return null;
  }
  return { endpoint, token, revision: data.revision };
}

// applyInstalledSettings は installed_settings.json を settings へコピーする。
// force でなければ、コピー済みの revision より新しいときだけコピーする。
// 戻り値は "applied"（コピーした）/ "unchanged"（新しくない）/ "missing"（無い・読めない）。
//
// Service Worker の flush と設定画面のボタンから呼ばれる。flush はロックの外で
// 走るので、ここでも withState は使わない（settings は状態の処理が触らないキー）。
export async function applyInstalledSettings({ force = false } = {}) {
  const installed = await readInstalledSettings();
  if (!installed) {
    return "missing";
  }
  if (!force) {
    const stored = await chrome.storage.local.get(KEY_INSTALLED_REVISION);
    const applied = stored[KEY_INSTALLED_REVISION];
    if (Number.isSafeInteger(applied) && installed.revision <= applied) {
      return "unchanged";
    }
  }
  await chrome.storage.local.set({
    [KEY_SETTINGS]: { endpoint: installed.endpoint, token: installed.token },
    [KEY_INSTALLED_REVISION]: installed.revision,
  });
  return "applied";
}

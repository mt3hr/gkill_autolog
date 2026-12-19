import { localizePage, t } from "./i18n.js";
import { applyInstalledSettings, DEFAULT_ENDPOINT, KEY_QUEUE, KEY_SETTINGS } from "./shared.js";

// 文言を先に埋める。子要素（件数の <span> など）は使い回されるので、
// この後の getElementById の参照はそのまま生きる。
localizePage();

const endpointInput = document.getElementById("endpoint");
const tokenInput = document.getElementById("token");
const statusLabel = document.getElementById("status");
const queueCount = document.getElementById("queue-count");

async function load() {
  const stored = await chrome.storage.local.get([KEY_SETTINGS, KEY_QUEUE]);
  const settings = stored[KEY_SETTINGS] || {};
  endpointInput.value = settings.endpoint || DEFAULT_ENDPOINT;
  tokenInput.value = settings.token || "";
  queueCount.textContent = String((stored[KEY_QUEUE] || []).length);
}

document.getElementById("save").addEventListener("click", async () => {
  const endpoint = endpointInput.value.trim();
  const token = tokenInput.value.trim();

  if (!token) {
    statusLabel.textContent = t("statusTokenRequired");
    return;
  }

  // {endpoint, token} だけを書く。コピー済みのインストーラーの revision は別のキーにあるので
  // ここでは消えず、インストーラーが revision を上げるまで手動の設定が保たれる。
  await chrome.storage.local.set({ [KEY_SETTINGS]: { endpoint, token } });
  showStatus(t("statusSaved"));
});

// インストーラーが書いた installed_settings.json を、コピー済みの revision に関係なくコピーする。
// 手動で直した設定をインストーラーの設定へ戻したいときに使う。
document.getElementById("reload-installed").addEventListener("click", async () => {
  const result = await applyInstalledSettings({ force: true });
  if (result !== "applied") {
    showStatus(t("statusInstalledMissing"));
    return;
  }
  await load();
  showStatus(t("statusInstalledReloaded"));
});

function showStatus(text) {
  statusLabel.textContent = text;
  setTimeout(() => {
    if (statusLabel.textContent === text) {
      statusLabel.textContent = "";
    }
  }, 2000);
}

// 開いた時点でもインストーラーの設定を（新しければ）コピーする。導入の直後に開くと、
// Service Worker の次の定期処理より先にトークンが欄へ入っている。
applyInstalledSettings().finally(load);

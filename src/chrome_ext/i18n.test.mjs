// 拡張の多言語化（_locales/*/messages.json と i18n.js）を検証する。
//
// chrome.i18n.getMessage は messages.json を読むスタブで再現する
// （名前付きプレースホルダ $NAME$ → content の $1 → 置換文字列、の2段階の置き換え）。
//
// 実行: npm run test_chrome_ext

import test from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

const extDir = import.meta.dirname;

// 対応する言語。gkill と同じ 7 言語（中国語は Chrome の決まりで zh_CN）。
const LOCALES = ["en", "ja", "zh_CN", "ko", "es", "fr", "de"];

function loadMessages(locale) {
  return JSON.parse(readFileSync(path.join(extDir, "_locales", locale, "messages.json"), "utf8"));
}

// makeGetMessage は chrome.i18n.getMessage のスタブを作る。
// キーとプレースホルダ名は Chrome と同じく大小を区別しない。無いキーは "" を返す。
function makeGetMessage(locale) {
  const messages = {};
  for (const [key, entry] of Object.entries(loadMessages(locale))) {
    messages[key.toLowerCase()] = entry;
  }
  return (key, substitutions) => {
    const entry = messages[String(key).toLowerCase()];
    if (!entry) return "";
    const subs = substitutions === undefined ? [] : [].concat(substitutions);
    const placeholders = {};
    for (const [name, def] of Object.entries(entry.placeholders ?? {})) {
      placeholders[name.toLowerCase()] = def.content;
    }
    const named = entry.message.replace(/\$([A-Za-z0-9_@]+)\$/g, (whole, name) =>
      placeholders[name.toLowerCase()] ?? whole,
    );
    return named.replace(/\$(\$|[1-9])/g, (_, g) => (g === "$" ? "$" : (subs[Number(g) - 1] ?? "")));
  };
}

function useLocale(locale) {
  globalThis.chrome = { i18n: { getMessage: makeGetMessage(locale) } };
}

// テスト用の小さな DOM。localizeElement / localizePage が使う所だけを持つ。
class FakeElement {
  constructor(tag, attrs = {}, children = []) {
    this.tag = tag;
    this.attrs = { ...attrs };
    this.nodes = children;
  }
  get children() {
    return this.nodes.filter((n) => n instanceof FakeElement);
  }
  getAttribute(name) {
    return this.attrs[name] ?? null;
  }
  setAttribute(name, value) {
    this.attrs[name] = value;
  }
  replaceChildren(...nodes) {
    this.nodes = nodes;
  }
  get textContent() {
    return this.nodes.map((n) => (n instanceof FakeElement ? n.textContent : n)).join("");
  }
}

function fakeDocument(elements) {
  return {
    documentElement: { lang: "" },
    querySelectorAll(selector) {
      const attr = selector.slice(1, -1);
      return elements.filter((el) => el.getAttribute(attr) !== null);
    },
  };
}

const { localizeElement, localizePage, splitWithChildren, t } = await import("./i18n.js");

// ---------------------------------------------------------------- messages.json の揃い

test("対応する 7 言語の messages.json がそろい、余計な言語が無い", () => {
  const dirs = readdirSync(path.join(extDir, "_locales")).sort();
  assert.deepEqual(dirs, [...LOCALES].sort());
});

test("どの言語も en と同じキーを持ち、文言が空でない", () => {
  const enKeys = Object.keys(loadMessages("en")).sort();
  for (const locale of LOCALES) {
    const messages = loadMessages(locale);
    assert.deepEqual(Object.keys(messages).sort(), enKeys, locale);
    for (const [key, entry] of Object.entries(messages)) {
      assert.match(key, /^[A-Za-z0-9_]+$/, `${locale}: ${key} は Chrome が受け付けない名前`);
      assert.equal(typeof entry.message, "string", `${locale}: ${key}`);
      assert.notEqual(entry.message.trim(), "", `${locale}: ${key} が空`);
    }
  }
});

test("プレースホルダの定義が en と同じで、文言が定義どおりに使っている", () => {
  const en = loadMessages("en");
  for (const locale of LOCALES) {
    const messages = loadMessages(locale);
    for (const [key, entry] of Object.entries(messages)) {
      const defs = entry.placeholders ?? {};
      const enDefs = en[key].placeholders ?? {};
      const contents = (d) => Object.fromEntries(Object.entries(d).map(([n, v]) => [n.toLowerCase(), v.content]));
      assert.deepEqual(contents(defs), contents(enDefs), `${locale}: ${key} の placeholders`);

      // 文言が参照する $NAME$ と定義が過不足なく一致する（抜けると子要素が画面から消える）。
      const used = [...entry.message.matchAll(/\$([A-Za-z0-9_@]+)\$/g)].map((m) => m[1].toLowerCase()).sort();
      assert.deepEqual(used, Object.keys(contents(defs)).sort(), `${locale}: ${key} の $NAME$`);

      // $NAME$ を除いた残りに $ があれば、置換の書き損じ（Chrome は $1 などを何も知らせずに消す）。
      assert.doesNotMatch(entry.message.replace(/\$([A-Za-z0-9_@]+)\$/g, ""), /\$/, `${locale}: ${key}`);
    }
  }
});

test("htmlLang は言語ごとの BCP 47 タグ", () => {
  const expected = { en: "en", ja: "ja", zh_CN: "zh-CN", ko: "ko", es: "es", fr: "fr", de: "de" };
  for (const locale of LOCALES) {
    assert.equal(loadMessages(locale).htmlLang.message, expected[locale], locale);
  }
});

test("製品名は訳さない", () => {
  for (const locale of LOCALES) {
    assert.equal(loadMessages(locale).extName.message, "gkill autolog", locale);
  }
});

// ---------------------------------------------------------------- manifest と画面の参照

test("manifest は default_locale が en で、__MSG_ の参照先がそろっている", () => {
  const manifest = JSON.parse(readFileSync(path.join(extDir, "manifest.json"), "utf8"));
  assert.equal(manifest.default_locale, "en");
  const refs = [...JSON.stringify(manifest).matchAll(/__MSG_([A-Za-z0-9_@]+)__/g)].map((m) => m[1]);
  assert.ok(refs.includes("extName") && refs.includes("extDescription"));
  const en = loadMessages("en");
  for (const ref of refs) assert.ok(en[ref], ref);
});

test("options.html の data-i18n はすべて en にあり、子要素の数がプレースホルダの数と一致する", () => {
  const html = readFileSync(path.join(extDir, "options.html"), "utf8").replace(/<!--[\s\S]*?-->/g, "");
  const en = loadMessages("en");
  const elements = [...html.matchAll(/<(\w+)\b[^>]*\sdata-i18n="([^"]+)"[^>]*>([\s\S]*?)<\/\1>/g)];
  assert.ok(elements.length > 0);
  // 正規表現が取りこぼした要素は検査されないので、属性の数と比べる。
  assert.equal(elements.length, (html.match(/\sdata-i18n="/g) ?? []).length);
  for (const [, , key, inner] of elements) {
    assert.ok(en[key], `options.html の ${key} が messages.json に無い`);
    const childCount = [...inner.matchAll(/<[a-z]+\b/gi)].length;
    assert.equal(childCount, Object.keys(en[key].placeholders ?? {}).length, `${key} の子要素の数`);
    // 子要素以外の文字は置かない（訳文で置き換わって消えるので、書いても無意味）。
    assert.equal(inner.replace(/<(\w+)\b[^>]*>[\s\S]*?<\/\1>/g, "").trim(), "", `${key} に子要素以外の文がある`);
  }
  for (const [, key] of html.matchAll(/data-i18n-placeholder="([^"]+)"/g)) {
    assert.ok(en[key], `options.html の ${key} が messages.json に無い`);
  }
});

test("options.js の t() のキーはすべて en にある", () => {
  const js = readFileSync(path.join(extDir, "options.js"), "utf8");
  const keys = [...js.matchAll(/\bt\("([^"]+)"/g)].map((m) => m[1]);
  assert.ok(keys.length >= 4);
  const en = loadMessages("en");
  for (const key of keys) assert.ok(en[key], key);
});

test("画面に出る文字列に日本語の直書きが残っていない（文言は _locales/ja だけ）", () => {
  const japanese = /[぀-ヿ㐀-鿿！-～]/;
  const html = readFileSync(path.join(extDir, "options.html"), "utf8").replace(/<!--[\s\S]*?-->/g, "");
  assert.doesNotMatch(html, japanese, "options.html");
  assert.doesNotMatch(readFileSync(path.join(extDir, "manifest.json"), "utf8"), japanese, "manifest.json");
  const code = readFileSync(path.join(extDir, "options.js"), "utf8")
    .split("\n")
    .map((line) => line.replace(/(^|\s)\/\/.*$/, ""))
    .join("\n");
  assert.doesNotMatch(code, japanese, "options.js");
});

// ---------------------------------------------------------------- 日本語は元の文言のまま

test("ja の文言が決めたとおりに出る", () => {
  const get = makeGetMessage("ja");
  assert.equal(get("extDescription"), "閲覧したページと動画・音楽の再生を gkill_autolog へ送る。");
  assert.equal(get("optionsTitle"), "gkill autolog の設定");
  assert.equal(get("optionsEndpointHint", ["autolog collect"]), "autolog collect が待ち受けているアドレス。デフォルトのままでよい。");
  assert.equal(
    get("optionsTokenHint", ["autolog collect", "ingest_token.txt"]),
    "autolog collect を初めて起動すると ingest_token.txt に生成される。その中身を貼り付ける。",
  );
  assert.equal(get("optionsQueue", "12"), "未送信のイベント: 12 件");
  assert.equal(get("statusSaved"), "保存しました");
});

// ---------------------------------------------------------------- i18n.js

test("splitWithChildren は目印の位置へ子要素を埋め込み、使われない子要素は捨てる", () => {
  const a = { name: "a" };
  const b = { name: "b" };
  assert.deepEqual(splitWithChildren("x \u00011\u0001 y \u00010\u0001", [a, b]), ["x ", b, " y ", a]);
  assert.deepEqual(splitWithChildren("\u00010\u0001", [a, b]), [a]);
  assert.deepEqual(splitWithChildren("plain", []), ["plain"]);
});

test("localizeElement は子要素を使い回して文言へ埋め込む（参照はそのまま使える）", () => {
  useLocale("en");
  const count = new FakeElement("span", { id: "queue-count" }, ["-"]);
  const queue = new FakeElement("div", { "data-i18n": "optionsQueue" }, [count]);
  localizeElement(queue);
  assert.equal(queue.textContent, "Unsent events: -");
  assert.equal(queue.children[0], count);
  count.replaceChildren("3");
  assert.equal(queue.textContent, "Unsent events: 3");

  useLocale("ja");
  const command = new FakeElement("code", {}, ["autolog collect"]);
  const filePath = new FakeElement("code", {}, ["ingest_token.txt"]);
  const hint = new FakeElement("p", { "data-i18n": "optionsTokenHint" }, [command, filePath]);
  localizeElement(hint);
  assert.deepEqual(hint.children, [command, filePath]);
  assert.equal(hint.textContent, "autolog collect を初めて起動すると ingest_token.txt に生成される。その中身を貼り付ける。");
});

test("localizeElement はキーが無ければ中身を変えない", () => {
  useLocale("en");
  const el = new FakeElement("p", { "data-i18n": "noSuchKey" }, ["keep"]);
  const warn = console.warn;
  console.warn = () => {};
  try {
    localizeElement(el);
  } finally {
    console.warn = warn;
  }
  assert.equal(el.textContent, "keep");
});

test("localizePage は中身・placeholder・<html lang> を表示する言語にそろえる", () => {
  useLocale("de");
  const title = new FakeElement("h1", { "data-i18n": "optionsTitle" });
  const token = new FakeElement("input", { "data-i18n-placeholder": "optionsTokenPlaceholder" });
  const doc = fakeDocument([title, token]);
  localizePage(doc);
  assert.equal(title.textContent, "gkill autolog – Einstellungen");
  assert.equal(token.getAttribute("placeholder"), "Von autolog collect erzeugtes Token");
  assert.equal(doc.documentElement.lang, "de");
});

test("t は無いキーでキー名を返す（空欄にしない）", () => {
  useLocale("fr");
  assert.equal(t("statusSaved"), "Enregistré.");
  assert.equal(t("noSuchKey"), "noSuchKey");
});

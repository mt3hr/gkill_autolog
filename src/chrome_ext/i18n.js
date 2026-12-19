// 拡張の画面（設定画面）の文言を chrome.i18n で引く。
//
// 文言の定義元は _locales/<言語>/messages.json。対応は gkill と同じ 7 言語
// （ja / en / zh_CN / ko / es / fr / de）。manifest.json の default_locale は en で、
// 対応していない言語のブラウザでは英語になる。
//
// HTML の文言は要素の属性で指す。
//   data-i18n="キー"             … 要素の中身を置き換える
//   data-i18n-placeholder="キー" … placeholder 属性を置き換える
// data-i18n の要素が子要素（<code> や件数の <span>）を持つときは、子要素を
// 出現順に $1, $2, … として文言へ埋め込む。子要素はそのまま使い回すので、
// <code> の中身（コマンド名・パス・ファイル名）は訳されず、
// getElementById で取った <span> の参照も生きたまま残る。
//
// **訳すのは画面に出る文言だけ。** storage のキー・受信サーバーへ送る JSON・イベントの種別は
// 訳さない（Go 側が読む値なので、言語で変わると取り込めなくなる）。

// 子要素を埋め込む位置の目印。文言に現れない制御文字で囲む。
const MARK = "\u0001";
const MARK_PATTERN = /\u0001(\d+)\u0001/;

// t はキーの文言を返す。キーが無ければキー名をそのまま返す
// （空欄にすると欠けに気づけないので、目に見える形で残す）。
export function t(key, substitutions) {
  const message = chrome.i18n.getMessage(key, substitutions);
  return message || key;
}

// splitWithChildren は文言を、文字列と子要素の並びに分ける。
// message は子要素の目印（MARK + 番号 + MARK）を含む文言。
// 使われなかった子要素は捨てる（訳文に子要素が抜けているときに二重に出さない）。
export function splitWithChildren(message, children) {
  const parts = message.split(MARK_PATTERN);
  const out = [];
  parts.forEach((part, i) => {
    if (i % 2 === 1) {
      const child = children[Number(part)];
      if (child) out.push(child);
    } else if (part !== "") {
      out.push(part);
    }
  });
  return out;
}

// localizeElement は data-i18n の要素1つを訳す。キーが無ければ何もしない。
export function localizeElement(el, getMessage = (key, subs) => chrome.i18n.getMessage(key, subs)) {
  const key = el.getAttribute("data-i18n");
  const children = Array.from(el.children);
  const marks = children.map((_, i) => `${MARK}${i}${MARK}`);
  const message = getMessage(key, marks.length > 0 ? marks : undefined);
  if (!message) {
    console.warn("gkill autolog: 文言が無い", key);
    return;
  }
  el.replaceChildren(...splitWithChildren(message, children));
}

// localizePage は root の下の data-i18n / data-i18n-placeholder をすべて訳し、
// <html lang> を表示している言語に合わせる。
export function localizePage(root = document) {
  for (const el of root.querySelectorAll("[data-i18n]")) {
    localizeElement(el);
  }
  for (const el of root.querySelectorAll("[data-i18n-placeholder]")) {
    el.setAttribute("placeholder", t(el.getAttribute("data-i18n-placeholder")));
  }
  if (root.documentElement) {
    root.documentElement.lang = t("htmlLang");
  }
}

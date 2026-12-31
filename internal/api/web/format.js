// Lays out the text of a fact. Agents write facts as one long paragraph, so each
// sentence gets a line of its own and names from code stand out. No character is
// lost but the marks of the little Markdown that agents use, and everything is
// put in as text, never as HTML.

import { el } from "./shared.js";

const LONG = 20000; // characters; a longer text would make too many elements
const LIST_ITEM = /^\s*(?:[-*•]|\d{1,3}[.)])\s+/;
const HEADING = /^\s*#{1,6}\s+/;
const FENCE = /^\s*```[\w+#.-]*\s*$/;
const FENCE_END = /^\s*```\s*$/;
const ABBREVIATION = /(?:^|[\s(])(?:e\.g|i\.e|etc|vs|cf|approx|incl)\.$/i;
const SENTENCE_GAP = /(?<=[.!?][)"'”’]?(?:\*\*)?)\s+(?=[\p{Lu}`"“(*])/gu;
// `code` and **bold**, but not the stars of a path such as src/**/*.go or of an address.
const MARK = /(?<!`)(`+)[^`]+\1(?!`)|(?<![^\s([{"'“‘—-])\*\*(?=[^\s*])[^*]*[^\s*]\*\*(?![\w/*])/g;

const unquote = (mark) => mark.replace(/^`+|`+$/g, "");

// sentences splits a paragraph, but not inside `code` or **bold**.
export function sentences(text) {
  const marks = [...text.matchAll(MARK)];
  const out = [];
  let start = 0;
  let next = 0; // the first mark that ends after the gap
  for (const gap of text.matchAll(SENTENCE_GAP)) {
    while (next < marks.length && marks[next].index + marks[next][0].length <= gap.index) next++;
    if (marks[next]?.index < gap.index || ABBREVIATION.test(text.slice(Math.max(start, gap.index - 10), gap.index))) continue;
    out.push(text.slice(start, gap.index));
    start = gap.index + gap[0].length;
  }
  if (start < text.length) out.push(text.slice(start));
  return out;
}

// blocks splits a text into paragraphs, lists, and code.
function blocks(text) {
  const out = [];
  let open = null; // the block that the next line may continue
  let fenced = false;
  const add = (type, line) => {
    if (open?.type !== type) out.push(open = { type, lines: [] });
    open.lines.push(line);
  };
  for (const line of text.split(/\r?\n/)) {
    if ((fenced ? FENCE_END : FENCE).test(line)) {
      fenced = !fenced;
      open = null;
    } else if (fenced) {
      add("code", line);
    } else if (!line.trim()) {
      open = null;
    } else if (HEADING.test(line)) {
      open = null;
      add("text", line.replace(HEADING, "").trim());
      open = null;
    } else if (LIST_ITEM.test(line)) {
      add(/^\s*\d/.test(line) ? "steps" : "list", line.trim().replace(/^[-*•]\s+/, ""));
    } else if ((open?.type === "list" || open?.type === "steps") && /^\s/.test(line)) {
      open.lines.push(`${open.lines.pop()} ${line.trim()}`);
    } else {
      add("text", line.trim());
    }
  }
  return out;
}

// layOutText returns the elements for a whole text. The first is the part that
// says what the fact is about.
export function layOutText(text) {
  if (text.length > LONG) {
    let cut = text.slice(0, 300).replace(/\S*$/, "").length; // after a whole word
    if (cut < 200) cut = /[\uDC00-\uDFFF]/.test(text[300]) ? 301 : 300; // or in a long one, but not in an emoji
    return [text.slice(0, cut), text.slice(cut)].map((part) => el("p", { className: "long", textContent: part }));
  }
  const out = blocks(text).flatMap(({ type, lines }) => {
    if (type === "code") return [el("pre", {}, el("code", { textContent: lines.join("\n") }))];
    if (type === "list" || type === "steps") return [el("ul", { className: type }, ...lines.map((line) => el("li", {}, ...inline(line))))];
    return sentences(lines.join("\n")).map((s) => el("p", {}, ...inline(s)));
  });
  return out;
}

// inline marks the code, bold words, and links in a line of text.
export function inline(text) {
  const out = [];
  let end = 0;
  for (const { 0: mark, index } of text.matchAll(MARK)) {
    out.push(...words(text.slice(end, index)));
    out.push(mark[0] === "`" ? el("code", { textContent: unquote(mark) }) : el("strong", {}, ...inline(mark.slice(2, -2))));
    end = index + mark.length;
  }
  return [...out, ...words(text.slice(end))];
}

const words = (text) => text.split(/(\s+)/).flatMap(word);

function word(text) {
  let start = 0;
  let end = text.length;
  while (start < end && "([\"'“‘".includes(text[start])) start++;
  // A closing parenthesis stays if it was opened in the word, as in call().
  let extra = 0;
  for (const c of text.slice(start)) extra += c === ")" ? 1 : c === "(" ? -1 : 0;
  while (end > start && ")]\"'”’.,;:!?".includes(text[end - 1])) {
    if (text[end - 1] === ")" && extra-- <= 0) break;
    end--;
  }
  const core = text.slice(start, end);
  let node = null;
  if (/^https?:\/\//i.test(core)) {
    if (isPlainAddress(core)) node = link(core, core);
  } else if (isCode(core)) {
    node = el("code", { textContent: core });
  }
  return node ? [text.slice(0, start), node, text.slice(end)].filter(Boolean) : [text];
}

// isPlainAddress rejects templates such as https://example.com/<name>, and
// addresses that can look like another site: https://bank.com@example.com,
// letters of other alphabets in the host, and invisible characters.
function isPlainAddress(text) {
  return /^https?:\/\/[\w.:[\]-]+(?:[/?#]|$)/i.test(text) && !/["<>{}\\\p{C}]/u.test(text);
}

// isCode guesses whether a word is a path, a name in code, or a flag.
function isCode(text) {
  if (text.includes("::") || /^--[a-z]/.test(text)) return true;
  if (/^\w+$/.test(text)) return /[a-z0-9]_/i.test(text);
  return /^[.\w-][^:]*\/$/.test(text) || (text.includes("/") && /^[^:]*\.[a-z]{1,6}$/.test(text));
}

export function link(text, href) {
  if (!/^https?:\/\//i.test(href)) return text;
  return el("a", { textContent: text, href, target: "_blank", rel: "noopener noreferrer" });
}

// headline is a fact in one line for the tree: the first sentence, without marks
// and what is in parentheses. cut says that text is only the start of the fact's.
export function headline(text, cut) {
  const [block, ...others] = blocks(text).filter((b) => b.lines.some((l) => l.trim()));
  const lines = block?.lines.filter((l) => l.trim()) ?? [];
  const start = block?.type === "text" ? lines.splice(0).join(" ") : (lines.shift() ?? "").replace(LIST_ITEM, "");
  const more = others.length + lines.length > 0;
  const all = sentences(start.replace(/\s+/g, " ").trim());
  const first = all[0] ?? "";
  const bare = first.replace(MARK, (mark) => mark[0] === "`" ? unquote(mark) : mark.slice(2, -2).replaceAll("`", ""));
  const plain = bare.replace(/ \([^()]*\)/g, "");
  return cut && !more && all.length < 2 ? `${plain.trimEnd()}…` : plain.replace(/[.:]$/, "");
}

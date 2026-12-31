// Lays out the text of a fact. Agents write facts as one long paragraph, so each
// sentence gets a line of its own and names from code stand out. No character is
// lost but the marks of the little Markdown that agents use, and everything is
// put in as text, never as HTML.

import { el } from "./shared.js";

const LIST_ITEM = /^\s*(?:[-*•]|\d{1,3}[.)])\s+/;
const ABBREVIATION = /(?:^|[\s(])(?:e\.g|i\.e|etc|vs|cf|approx|no|incl)\.$/i;

// sentences splits a paragraph, but not inside `code` or **bold**.
export function sentences(text) {
  const out = [];
  let current = "";
  for (const part of text.split(/(?<=[.!?][)"'”’]?)\s+(?=[\p{Lu}`"“(*])/u)) {
    current = current ? `${current} ${part}` : part;
    const inside = current.split("`").length % 2 === 0 || current.split("**").length % 2 === 0;
    if (inside || ABBREVIATION.test(current)) continue;
    out.push(current);
    current = "";
  }
  if (current) out.push(current);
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
    if (/^\s*```/.test(line)) {
      fenced = !fenced;
      open = null;
    } else if (fenced) {
      add("code", line);
    } else if (!line.trim()) {
      open = null;
    } else if (LIST_ITEM.test(line)) {
      add(/^\s*\d/.test(line) ? "steps" : "list", line.trim().replace(/^[-*•]\s+/, ""));
    } else if ((open?.type === "list" || open?.type === "steps") && /^\s/.test(line)) {
      open.lines.push(`${open.lines.pop()} ${line.trim()}`);
    } else {
      add("text", line.trim().replace(/^#{1,6}\s+/, ""));
    }
  }
  return out;
}

// layOutText returns the elements for a whole text. Its first sentence, which
// says what the fact is about, leads.
export function layOutText(text) {
  const out = blocks(text).flatMap(({ type, lines }) => {
    if (type === "code") return [el("pre", {}, el("code", { textContent: lines.join("\n") }))];
    if (type === "list" || type === "steps") return [el("ul", { className: type }, ...lines.map((line) => el("li", {}, ...inline(line))))];
    return sentences(lines.join(" ")).map((s) => el("p", {}, ...inline(s)));
  });
  if (out.length > 1 && out[0].tagName === "P") out[0].className = "lead";
  return out;
}

// inline marks the code, bold words, and links in a line of text.
export function inline(text) {
  return text.split(/(`[^`]+`|\*\*[^*]+\*\*)/).flatMap((part, i) => {
    if (i % 2 === 0) return part.split(/(\s+)/).flatMap(word);
    return part[0] === "`" ? el("code", { textContent: part.slice(1, -1) }) : el("strong", {}, ...inline(part.slice(2, -2)));
  });
}

function word(text) {
  let start = 0;
  let end = text.length;
  while (start < end && "([\"'“‘".includes(text[start])) start++;
  while (end > start && ")]\"'”’.,;:!?".includes(text[end - 1])) end--;
  const core = text.slice(start, end);
  let node = null;
  if (/^https?:\/\//i.test(core)) {
    if (!/["<>{}]/.test(core)) node = link(core, core); // not https://example.com/<name>
  } else if (isCode(core)) {
    node = el("code", { textContent: core });
  }
  return node ? [text.slice(0, start), node, text.slice(end)].filter(Boolean) : [text];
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
  const line = text.split(/\r?\n/).find((l) => l.trim()) ?? "";
  const more = text.trim().length > line.trim().length;
  const all = sentences(line.replace(/\s+/g, " ").trim());
  const first = all[0] ?? "";
  const plain = first.replace(/`|\*\*/g, "").replace(/^#{1,6} |^[-*•] /, "").replace(/ \([^()]*\)/g, "");
  return cut && !more && all.length < 2 ? `${plain.trimEnd()}…` : plain.replace(/[.:]$/, "");
}

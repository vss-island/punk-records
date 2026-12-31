import { $, busy, call, copyable, el, showError } from "./shared.js";
import { headline, inline, layOutText, link } from "./format.js";

let key = ""; // only here, never in a cookie or in browser storage
let company = "";
let org = null;
let facts = []; // of the whole company, or those that match the search
let total = null; // how many facts there are without a search, once known
let selected = null; // the ID of the fact that is open
let group = "Topic";
let filter = 0;
let flipped = new Map(); // branches opened or closed by hand
let shown = new Map(); // how many facts of a branch are listed, if more than PAGE

const PAGE = 8; // facts listed in a branch at first
const SMALL = 40; // up to so many facts, everything is open and listed
const SPLIT = 24; // a topic with more facts branches again
const SOON = 14 * 24 * 60 * 60 * 1000;
const PHONE = matchMedia("(max-width: 759px)");

const api = (path) => call("GET", path, { key });
const day = (time) => new Date(time).toLocaleDateString(undefined, { dateStyle: "medium" });
const count = (n) => `${n.toLocaleString()} ${n === 1 ? "fact" : "facts"}`;
const lastPart = (repo) => repo.split("/").pop();

const expiring = (f) => Boolean(f.expires_at) && new Date(f.expires_at) - Date.now() < SOON;
const filters = [
  { name: "All", test: () => true },
  { name: "Verified", dot: "verified", test: (f) => Boolean(f.verified) },
  { name: "Not verified", dot: "unverified", test: (f) => !f.verified },
  { name: "Expiring soon", dot: "expiring", test: expiring },
  { name: "Replaced an older fact", test: (f) => Boolean(f.replaced) },
];

// stateOf is what the dot of a fact says.
function stateOf(f) {
  if (expiring(f)) return { dot: "expiring", text: `Expires soon, ${f.verified ? "verified" : "not verified yet"}` };
  return f.verified ? { dot: "verified", text: "Verified" } : { dot: "unverified", text: "Not verified yet" };
}

// shortID is enough of an ID to tell facts apart, and to find one.
const shortID = (id) => id.slice(0, 8);

const dot = (name) => el("span", { className: `dot ${name}`, ariaHidden: "true" });

// Opening the page. Without PUNK_API_KEY on punkd, no key is needed.

$("insecure").hidden = isSecureContext;

async function start() {
  const { companies } = await api("companies");
  $("company").replaceChildren(...companies.map((c) => el("option", { value: c.slug, textContent: c.name })));
  $("company").hidden = companies.length < 2;
  if (!companies.length) {
    $("entry").hidden = true;
    $("status").textContent = "There is no company yet. Add yours with punk org apply.";
    return;
  }
  company = companies[0].slug;
  await load(); // if it fails, the form for the key is still there to try again
  $("entry").hidden = true;
  $("tools").hidden = false;
}

$("open").addEventListener("submit", (event) => {
  event.preventDefault();
  busy([event.submitter], async () => {
    key = $("key").value.trim();
    try {
      await start();
      $("key").value = "";
    } catch (error) {
      key = "";
      if (error.status === 401) error.message = "Punk Records doesn't know this key, or it was revoked.";
      throw error;
    }
  });
});

// load gets the facts of the company that match the search. Of several calls at
// once, only the last one counts.
let loads = 0;
async function load() {
  const turn = ++loads;
  const query = $("find").value.trim();
  if (!org) $("status").textContent = "Loading facts…";
  let answer;
  try {
    answer = await api(`facts/tree?${new URLSearchParams({ company, q: query })}`);
  } catch (error) {
    if (turn !== loads) return;
    if (!org) $("status").textContent = "";
    throw error;
  }
  if (turn !== loads) return;
  showError(null);
  ({ org, facts } = answer);
  if (!query) total = facts.length;
  flipped = new Map();
  shown = new Map();
  draw();
}

let typing;
$("find").addEventListener("input", () => {
  clearTimeout(typing);
  typing = setTimeout(() => load().catch(showError), 250);
});

$("company").addEventListener("change", () => {
  company = $("company").value;
  org = null;
  facts = [];
  total = null;
  $("find").value = "";
  close();
  draw();
  load().catch(showError);
});

// The tree.

// groupBy puts facts in branches by the name that nameOf gives, the largest first.
function groupBy(list, nameOf, none) {
  const groups = new Map();
  for (const f of list) {
    const name = nameOf(f) ?? "";
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(f);
  }
  return [...groups].map(([name, members]) => ({ id: name, name: name || none, facts: members }))
    .sort((a, b) => b.facts.length - a.facts.length || a.name.localeCompare(b.name));
}

// topics are the branches below one scope: the first tag of a fact, and the
// second one too if a topic is large. Agents write the main tag first. In the ID
// of a branch, a tag is encoded, so that a slash in it isn't taken for a step.
function topics(id, list) {
  const branches = group === "Topic"
    ? groupBy(list, (f) => f.tags?.[0], "No topic")
    : groupBy(list, (f) => f.repo, "No repository");
  return branches.map((b) => {
    const branch = { id: `${id}/${encodeURIComponent(b.id)}`, name: group === "Topic" ? b.name : lastPart(b.name), title: b.name, column: 3, count: b.facts.length };
    const parts = group === "Topic" && b.facts.length > SPLIT ? groupBy(b.facts, (f) => f.tags?.[1], "No second tag") : [];
    if (parts.length < 2) return { ...branch, facts: b.facts };
    return { ...branch, branches: parts.map((p) => ({ id: `${branch.id}/${encodeURIComponent(p.id)}`, name: p.name, title: p.name, column: 4, count: p.facts.length, facts: p.facts })) };
  });
}

// scopeID is the ID of the branch of a scope. A slug may have a slash too.
const scopeID = (type, slug) => type === "company" ? "company" : `${type}:${encodeURIComponent(slug)}`;

// build returns the company as a tree of the scopes that have facts in list.
function build(list) {
  const byScope = new Map();
  for (const f of list) {
    const id = scopeID(f.scope_type, f.scope_slug);
    if (!byScope.has(id)) byScope.set(id, []);
    byScope.get(id).push(f);
  }
  const scope = (type, item, column, inner = [], ownName = "") => {
    const id = scopeID(type, item.slug);
    const own = byScope.get(id) ?? [];
    const below = inner.filter(Boolean);
    const size = own.length + below.reduce((sum, b) => sum + b.count, 0);
    if (!size) return null;
    const ownTopics = topics(id, own);
    // Facts of the scope itself get a branch of their own beside the scopes below.
    const branches = below.length && own.length
      ? [{ id: `${id}#own`, name: ownName, title: ownName, column: column + 1, count: own.length, branches: ownTopics }, ...below]
      : [...below, ...ownTopics];
    return { id, name: item.name, title: `${item.name} (${type})`, column, count: size, scope: true, branches };
  };
  return scope("company", org.company, 0, [
    ...org.units.map((u) => scope("unit", u, 1, org.teams.filter((t) => t.unit_slug === u.slug).map((t) => scope("team", t, 2)), "Whole unit")),
    ...org.functions.map((f) => scope("function", f, 1)),
  ], "Everyone");
}

function draw() {
  const empty = total === 0 && !facts.length;
  $("bar").hidden = $("view").hidden = !org || empty;
  $("status").textContent = "";
  if (!org) return;
  if (empty) {
    $("status").textContent = "No facts are stored yet. Agents store them as they work.";
    return;
  }
  const active = document.activeElement?.dataset?.id;
  drawChoices();
  const list = facts.filter(filters[filter].test);
  const root = build(list);
  const canvas = el("div", { id: "canvas" });
  if (!root) {
    const all = el("button", { type: "button", className: "secondary", textContent: "Show all facts" });
    all.addEventListener("click", () => {
      filter = 0;
      $("find").value = "";
      load().catch(showError);
    });
    canvas.append(el("p", { className: "nothing", textContent: "No facts match. " }, all));
  } else {
    layOut(canvas, root, list.length <= SMALL);
  }
  $("tree").replaceChildren(canvas);
  if (active) $("tree").querySelector(`[data-id="${CSS.escape(active)}"]`)?.focus({ preventScroll: true });
}

// layOut fills canvas: every fact takes a row, and each branch sits beside what
// is in it. On a phone the same branches and facts are a list with steps.
function layOut(canvas, root, small) {
  const phone = PHONE.matches;
  const row = 36;
  const page = small ? Infinity : PAGE;
  const isOpen = (b) => flipped.get(b.id) ?? (small || b.scope && b.branches.length === 1 || b === root);
  const onPath = new Set();
  (function mark(b) {
    const found = b.branches ? b.branches.map(mark).some(Boolean) : b.facts.some((f) => f.id === selected);
    if (found) onPath.add(b);
    return found;
  })(root);

  let split = false; // whether a second tag is on show
  (function look(b) {
    if (b.column === 4) split = true;
    if (isOpen(b)) b.branches?.forEach(look);
  })(root);
  const names = ["Company", org.functions.length ? "Unit or function" : "Unit", "Team", group, ...(split ? ["Second tag"] : [])];
  const widths = [108, 112, 112, 124, 124];
  const gap = split ? 28 : 36;
  const left = [24];
  for (const width of widths) left.push(left.at(-1) + width + gap);
  const factLeft = left[names.length];
  const factWidth = Math.max(260, $("tree").clientWidth - factLeft - 24);

  canvas.className = `${phone ? "rows" : "drawn"}${factWidth < 340 ? " tight" : ""}`;
  const lines = [];
  const nodes = [];
  let y = 48;

  // put adds a button, at its place in the drawing or at its step in the list.
  const put = (button, depth, x, top, width, height) => {
    if (phone) button.style.paddingLeft = `${16 + depth * 16}px`;
    else Object.assign(button.style, { left: `${x}px`, top: `${top}px`, width: `${width}px`, height: `${height}px` });
    nodes.push(button);
  };

  // place adds branch b with what is open in it, and returns its middle.
  const place = (b, depth) => {
    const open = isOpen(b);
    const button = el("button", { type: "button", className: `branch${b.scope ? " scope" : ""}${onPath.has(b) ? " lit" : ""}`, title: b.title, ariaExpanded: String(open) },
      el("b", { textContent: b.name }), el("i", { textContent: count(b.count) }));
    button.dataset.id = b.id;
    button.addEventListener("click", () => {
      flipped.set(b.id, !open);
      draw();
    });
    nodes.push(button); // before what is in it, for the order of Tab
    const top = y;
    const ends = [];
    if (open) {
      for (const inner of b.branches ?? []) ends.push({ y: place(inner, depth + 1), x: left[inner.column], size: inner.count, lit: onPath.has(inner) });
      const limit = shown.get(b.id) ?? page;
      const listed = (b.facts ?? []).filter((f, i) => i < limit || f.id === selected);
      for (const f of listed) {
        put(factButton(f), depth + 1, factLeft, y, factWidth, row - 4);
        ends.push({ y: y + (row - 4) / 2, x: factLeft, size: 1, lit: f.id === selected });
        y += row;
      }
      const rest = (b.facts?.length ?? 0) - listed.length;
      if (rest > 0) {
        const more = el("button", { type: "button", className: "more", textContent: `Show ${Math.min(rest, 3 * PAGE)} more of ${b.facts.length.toLocaleString()}` });
        more.dataset.id = `${b.id}#more`;
        more.addEventListener("click", () => {
          shown.set(b.id, limit + 3 * PAGE);
          draw();
        });
        put(more, depth + 1, factLeft, y, factWidth, row - 4);
        y += row;
      }
    }
    y = Math.max(y, top + 50);
    // Beside the middle of a short part, but near the start of a long one.
    const middle = ends.length ? Math.min((ends[0].y + ends.at(-1).y) / 2, ends[0].y + 190) : top + 25;
    if (phone) button.style.paddingLeft = `${16 + depth * 16}px`;
    else Object.assign(button.style, { left: `${left[b.column]}px`, top: `${middle - 21}px`, width: `${widths[b.column]}px` });
    const from = left[b.column] + widths[b.column];
    for (const end of ends) lines.push({ from, middle, end });
    return middle;
  };
  place(root, 0);

  if (!phone) {
    canvas.style.width = `${factLeft + factWidth}px`;
    canvas.style.height = `${y + 32}px`;
    const heads = el("div", { className: "heads" });
    [...names, "Fact"].forEach((name, i) => {
      const head = el("span", { textContent: name });
      head.style.left = `${i < names.length ? left[i] : factLeft + 10}px`;
      heads.append(head);
    });
    canvas.append(drawLines(lines, factLeft + factWidth, y + 32), heads);
  }
  canvas.append(...nodes);
}

function factButton(f) {
  const state = stateOf(f);
  const text = f.summary || headline(f.content, f.content_truncated);
  const button = el("button", { type: "button", className: "fact", ariaPressed: String(f.id === selected) }, dot(state.dot),
    el("span", { className: "name", textContent: text }), el("code", { textContent: shortID(f.id) }));
  button.title = text;
  button.setAttribute("aria-label", `${state.text}: ${text}, ${shortID(f.id)}`);
  button.dataset.id = f.id;
  button.addEventListener("click", () => open(f.id));
  return button;
}

// drawLines draws what joins the branches: the more facts, the thicker, and the
// way to the open fact on top.
function drawLines(lines, width, height) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("width", width);
  svg.setAttribute("height", height);
  for (const { from, middle, end } of lines.sort((a, b) => a.end.lit - b.end.lit)) {
    const bend = (end.x - from) * 0.55;
    const path = document.createElementNS(ns, "path");
    path.setAttribute("d", `M${from} ${middle}C${from + bend} ${middle} ${end.x - bend} ${end.y} ${end.x} ${end.y}`);
    path.setAttribute("stroke-width", Math.min(13, 1.5 + 1.15 * Math.log2(end.size)));
    if (end.lit) path.setAttribute("class", "lit");
    svg.append(path);
  }
  return svg;
}

function drawChoices() {
  const fill = (id, choices) => {
    const label = $(id).firstElementChild;
    $(id).replaceChildren(label, ...choices.map(({ name, on, size, mark, pick }) => {
      const button = el("button", { type: "button", ariaPressed: String(on) }, ...(mark ? [dot(mark)] : []), size === undefined ? name : `${name} ${size.toLocaleString()}`);
      button.dataset.id = `${id}/${name}`;
      button.addEventListener("click", () => {
        pick();
        flipped = new Map();
        shown = new Map();
        draw();
        $(id).querySelector("[aria-pressed=true]").focus();
      });
      return button;
    }));
  };
  fill("groups", ["Topic", "Repository"].map((name) => ({ name, on: group === name, pick: () => { group = name; } })));
  fill("filters", filters.map((f, i) => ({ name: f.name, size: facts.filter(f.test).length, mark: f.dot, on: filter === i, pick: () => { filter = i; } }))
    .filter((choice) => choice.size || choice.on));
}

// One fact in full.

let opens = 0; // of several facts opened at once, only the last one counts
async function open(id) {
  const turn = ++opens;
  selected = id;
  let fact;
  try {
    fact = await api(`facts/${id}?${new URLSearchParams({ company })}`);
  } catch (error) {
    if (turn !== opens) return;
    close();
    showError(error);
    return;
  }
  if (turn !== opens) return;
  showError(null);
  showFact(fact);
  draw();
  if (PHONE.matches) $("fact").focus();
}

function close() {
  const id = selected;
  opens++;
  selected = null;
  $("fact").hidden = true;
  $("fact").replaceChildren();
  draw();
  if (id) $("tree").querySelector(`[data-id="${CSS.escape(id)}"]`)?.focus({ preventScroll: true });
}

function showFact(f) {
  const state = stateOf({ ...f, verified: f.last_verified_at });
  const closeButton = el("button", { type: "button", textContent: "Close" });
  closeButton.addEventListener("click", close);
  const rows = el("dl");
  const add = (name, ...values) => rows.append(el("dt", { textContent: name }), el("dd", {}, ...values));
  add("Belongs to", place(f));
  if (f.scope_wide) add("Applies to", "Everything in it, not one service");
  add("Stored", by(day(f.created_at), f));
  if (f.summary_added_at) add("Title added", day(f.summary_added_at) + (f.summary_added_by_key ? ` by ${f.summary_added_by_key}` : ""));
  if (f.last_verified_at) {
    const commits = Object.entries(f.last_verified_commits ?? {}).map(([repo, commit]) => el("div", {}, `${lastPart(repo)} at `, el("code", { textContent: commit.slice(0, 7) })));
    add("Verified", el("div", { textContent: day(f.last_verified_at) + (f.last_verified_by || f.last_verified_agent ? ` by ${f.last_verified_by || f.last_verified_agent}` : "") }), ...commits);
  }
  if (f.expires_at) add("Expires", day(f.expires_at));
  add("Confidence", `${Math.round(f.confidence * 100)}%`);
  add("Sources", ...(f.sources?.length ? f.sources.map(sourceLink) : ["None given"]));
  if (f.tags?.length) add("Tags", ...f.tags.map(tagButton));
  const [start, ...rest] = layOutText(f.content);
  $("fact").replaceChildren(
    el("div", { className: "title" }, el("span", { className: "state" }, dot(state.dot), state.text), el("code", { textContent: shortID(f.id) }), closeButton),
    ...(f.summary ? [el("h2", { textContent: f.summary })] : []),
    el("div", { className: "content" }, start ?? "", ...(rest.length ? [fold("Show more", ...rest)] : [])),
    fold("Details", rows, copyable("ID", f.id), ...history(f)),
  );
  $("fact").hidden = false;
  $("fact").scrollTop = 0;
}

// fold hides what not everyone needs behind its name.
const fold = (name, ...children) => el("details", {}, el("summary", { textContent: name }), ...children);

function place(f) {
  if (f.scope_type === "company") return `${org.company.name}, the whole company`;
  const list = { unit: org.units, team: org.teams, function: org.functions }[f.scope_type] ?? [];
  return `${list.find((s) => s.slug === f.scope_slug)?.name ?? f.scope_slug} ${f.scope_type}`;
}

// by adds who stored a fact: the key proves it, the rest is what the caller said.
function by(when, f) {
  const who = f.created_by_key || f.created_by || f.source_agent;
  return who ? `${when} by ${who}` : when;
}

function sourceLink(s) {
  if (s.url) return el("div", {}, link(s.url, s.url));
  const text = `${lastPart(s.repo)}/${s.path} at ${s.commit.slice(0, 7)}`;
  const path = s.path.split("/").map(encodeURIComponent).join("/");
  return el("div", {}, s.repo.startsWith("github.com/") ? link(text, `https://${s.repo}/blob/${s.commit}/${path}`) : text);
}

function tagButton(tag) {
  const button = el("button", { type: "button", className: "tag", textContent: tag, title: `Find facts with ${tag}` });
  button.addEventListener("click", () => {
    $("find").value = tag;
    filter = 0;
    if (PHONE.matches) close();
    load().catch(showError);
  });
  return button;
}

function history(f) {
  const versions = f.history ?? [];
  const at = versions.findIndex((v) => v.id === f.id);
  const older = versions.slice(0, Math.max(at, 0)).reverse();
  if (!older.length) return [];
  return [
    el("h3", { textContent: "What it replaced" }),
    ...older.map((v) => el("p", { className: "version" }, ...inline(v.content + (v.content_truncated ? "…" : "")), el("br"), el("small", { textContent: `Stored ${by(day(v.created_at), v)}` }))),
    ...(f.history_omitted ? [el("p", { className: "version", textContent: `${f.history_omitted} more versions aren't shown.` })] : []),
  ];
}

// Light and dark. The page follows the system until someone chooses.

const dark = matchMedia("(prefers-color-scheme: dark)");
const isDark = () => (document.documentElement.dataset.theme ?? (dark.matches ? "dark" : "light")) === "dark";
const nameTheme = () => { $("theme").textContent = isDark() ? "Light mode" : "Dark mode"; };
$("theme").addEventListener("click", () => {
  document.documentElement.dataset.theme = isDark() ? "light" : "dark";
  nameTheme();
});
dark.addEventListener("change", nameTheme);
nameTheme();

new ResizeObserver(() => { if (org) draw(); }).observe($("tree"));

start().catch((error) => {
  if (error.status === 401) {
    $("open").hidden = false;
    $("key").focus();
  } else {
    showError(error);
  }
});

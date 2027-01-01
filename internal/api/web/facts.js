import { $, busy, call, copyable, el, showError } from "./shared.js";
import { headline, inline, layOutText, link } from "./format.js";

const VIEW_STORAGE_KEY = "punk.facts.view";
function loadViewPref() {
  try {
    const saved = localStorage.getItem(VIEW_STORAGE_KEY);
    if (saved === "tree" || saved === "columns") return saved;
  } catch { /* ignore storage errors */ }
  return "tree";
}
function saveViewPref(next) {
  try { localStorage.setItem(VIEW_STORAGE_KEY, next); } catch { /* ignore storage errors */ }
}

let key = ""; // only here; the cookie of a session doesn't hold it
let session = {}; // expires_at is set if this browser stays signed in
let company = "";
let org = null;
let facts = []; // of the whole company, or those that match the search
let total = null; // how many facts there are without a search, once known
let selected = null; // ID of the open fact
let selectedFact = null; // cached full fact object for the selected ID
let inFlightFactID = null; // ID of the detail request currently in flight
let failedFactID = null; // ID whose last detail request failed (prevents auto-retry loops)
let failedFactError = null; // error from the failed detail request for failedFactID
let group = "Topic";
let filter = 0;
let view = loadViewPref();

// Tree state
let flipped = new Map();
let shown = new Map();
let visibleFactIDs = [];
let currentRoot = null;
let prevBtn = null;
let nextBtn = null;

// Columns state
let scopeList = [];
let topicList = [];
let factList = [];
let selectedScope = null;
let selectedTopic = null;
let activeCol = "topics"; // "scopes" | "topics" | "facts"
let pendingColumnFocus = null; // data-col-id to focus after next Columns redraw
let mobileStage = "topics"; // "scopes" | "topics" | "facts" | "reader"

const PAGE = 8;
const SMALL = 40;
const SPLIT = 24;
const SOON = 14 * 24 * 60 * 60 * 1000;
const PHONE = matchMedia("(max-width: 759px)");
const NARROW = matchMedia("(max-width: 1200px)");
const STILL = matchMedia("(prefers-reduced-motion: reduce)");

const api = async (path) => {
  try {
    return await call("GET", path, { key, session: true });
  } catch (error) {
    if (error.status === 401 && org) error.message = "You're no longer signed in. Reload the page to enter your key.";
    throw error;
  }
};
const day = (time) => new Date(time).toLocaleDateString(undefined, { dateStyle: "medium" });
const count = (n) => `${n.toLocaleString()} ${n === 1 ? "fact" : "facts"}`;
const lastPart = (repo) => repo.split("/").pop();
const shortID = (id) => id.slice(0, 8);
const expiring = (f) => Boolean(f.expires_at) && new Date(f.expires_at) - Date.now() < SOON;
const dot = (name) => el("span", { className: `dot ${name}`, ariaHidden: "true" });
const norm = (s) => (s ?? "").toLowerCase().replace(/[`*_.,:;!?'"()]/g, "").replace(/\s+/g, " ").trim();

const filters = [
  { name: "All", test: () => true },
  { name: "Verified", dot: "verified", test: (f) => Boolean(f.verified) },
  { name: "Not verified", dot: "unverified", test: (f) => !f.verified },
  { name: "Expiring soon", dot: "expiring", test: expiring },
  { name: "Replaced an older fact", test: (f) => Boolean(f.replaced) },
];

function stateOf(f) {
  if (expiring(f)) {
    const days = Math.max(0, Math.ceil((new Date(f.expires_at) - Date.now()) / 86400000));
    return { dot: `expiring${f.verified ? " verified" : ""}`, text: `Expires in ${days}d · ${f.verified ? "Verified" : "Not verified"}` };
  }
  return f.verified ? { dot: "verified", text: "Verified" } : { dot: "unverified", text: "Not verified yet" };
}

// Safely highlights query words using DOM nodes (<mark>), never innerHTML.
function highlighted(text, query) {
  const words = (query ?? "").trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return [text];
  const escaped = words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const re = new RegExp(`(${escaped.join("|")})`, "ig");
  const out = [];
  let last = 0;
  for (const m of text.matchAll(re)) {
    if (m.index > last) out.push(text.slice(last, m.index));
    out.push(el("mark", { textContent: m[0] }));
    last = m.index + m[0].length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

const scopeKey = (type, slug) => (type === "company" ? "company" : `${type}:${slug}`);
const scopeID = (type, slug) => (type === "company" ? "company" : `${type}:${encodeURIComponent(slug)}`);

function place(f) {
  if (f.scope_type === "company") return `${org.company.name}, the whole company`;
  const list = { unit: org.units, team: org.teams, function: org.functions }[f.scope_type] ?? [];
  return `${list.find((s) => s.slug === f.scope_slug)?.name ?? f.scope_slug} ${f.scope_type}`;
}

function by(when, f) {
  const who = f.created_by_key || f.created_by || f.source_agent;
  return who ? `${when} by ${who}` : when;
}

function sourceLink(s, inlineCommit = false) {
  if (s.url) return el("div", { className: "source-row" }, link(s.url, s.url));
  const path = s.path.split("/").map(encodeURIComponent).join("/");
  if (inlineCommit) {
    const label = `${lastPart(s.repo)}/${s.path}`;
    const node = s.repo.startsWith("github.com/") ? link(label, `https://${s.repo}/blob/${s.commit}/${path}`) : el("span", { textContent: label });
    return el("div", { className: "source-row" }, node, el("code", { className: "commit-pill", textContent: s.commit.slice(0, 7) }));
  }
  const text = `${lastPart(s.repo)}/${s.path} at ${s.commit.slice(0, 7)}`;
  return el("div", { className: "source-row" }, s.repo.startsWith("github.com/") ? link(text, `https://${s.repo}/blob/${s.commit}/${path}`) : text);
}

function copyButton(label, value, className = "icon-btn") {
  const btn = el("button", { type: "button", className, textContent: label });
  btn.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(value);
      btn.textContent = "Copied!";
    } catch {
      btn.textContent = "Copy failed";
    }
    setTimeout(() => { btn.textContent = label; }, 1600);
  });
  return btn;
}

function tagButton(tag) {
  const btn = el("button", { type: "button", className: "tag", textContent: `#${tag}`, title: `Find facts with ${tag}` });
  btn.addEventListener("click", () => {
    $("find").value = tag;
    filter = 0;
    if (PHONE.matches && view === "tree") closeFact();
    load().catch(showError);
  });
  return btn;
}

// Removes first sentence when it duplicates the summary verbatim.
function bodyBlocksFor(f) {
  const blocks = layOutText(f.content);
  if (f.summary && blocks.length > 1 && norm(blocks[0].textContent) === norm(f.summary)) {
    return blocks.slice(1);
  }
  return blocks;
}

function olderVersions(f) {
  const versions = f.history ?? [];
  const at = versions.findIndex((v) => v.id === f.id);
  const slice = at >= 0 ? versions.slice(0, at) : versions;
  return slice.reverse();
}

// ==================== STARTUP & LOADING ====================

$("insecure").hidden = isSecureContext;
$("remember-choice").hidden = !isSecureContext; // the cookie needs https

async function start() {
  const [{ companies }, current] = await Promise.all([api("companies"), key ? session : api("session")]);
  session = current;
  $("sign-out").hidden = !session.expires_at;
  if (session.expires_at) $("sign-out").title = `Signed in until ${day(session.expires_at)}`;
  $("company").replaceChildren(...companies.map((c) => el("option", { value: c.slug, textContent: c.name })));
  $("company").hidden = companies.length < 2;
  if (!companies.length) {
    $("entry").hidden = true;
    $("status").textContent = "There is no company yet. Add yours with punk org apply.";
    return;
  }
  company = companies[0].slug;
  await load();
  $("entry").hidden = true;
  $("tools").hidden = false;
}

$("open").addEventListener("submit", (event) => {
  event.preventDefault();
  busy([event.submitter], async () => {
    key = $("key").value.trim();
    try {
      // An earlier try may have signed in and then failed to load the facts.
      session = await call($("remember").checked ? "POST" : "DELETE", "session", { key, session: true });
      await start();
      $("key").value = "";
    } catch (error) {
      key = "";
      if (error.status === 401) error.message = "Punk Records doesn't know this key, or it was revoked.";
      throw error;
    }
  });
});

$("sign-out").addEventListener("click", () => busy([$("sign-out")], async () => {
  await call("DELETE", "session", { session: true });
  location.reload();
}));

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
  failedFactID = null;
  failedFactError = null;
  draw();
}

let typing;
$("find").addEventListener("input", () => {
  clearTimeout(typing);
  typing = setTimeout(() => load().catch(showError), 220);
});

$("company").addEventListener("change", () => {
  company = $("company").value;
  org = null;
  facts = [];
  total = null;
  selectedScope = null;
  selectedTopic = null;
  $("find").value = "";
  closeFact();
  draw();
  load().catch(showError);
});

// ==================== VIEW SWITCHER & SHARED BAR ====================

function syncColumnsFromSelected() {
  if (!selected) return;
  const f = facts.find((item) => item.id === selected);
  if (!f) {
    if (PHONE.matches && selectedFact?.id === selected) mobileStage = "reader";
    return;
  }
  selectedScope = scopeKey(f.scope_type, f.scope_slug);
  const rawTopic = group === "Topic" ? (f.tags?.[0] ?? "") : (f.repo ?? "");
  selectedTopic = rawTopic || "__none__";
  if (PHONE.matches) mobileStage = "reader";
}

function setView(next, redraw = true) {
  if (next === view) return;
  view = next;
  saveViewPref(next);
  hideTip();
  if (next === "columns") {
    syncColumnsFromSelected();
  }
  if (redraw) draw();
}

function drawChoices() {
  const fill = (id, choices) => {
    const label = $(id).firstElementChild;
    $(id).replaceChildren(label, ...choices.map(({ name, on, size, mark, pick }) => {
      const btn = el("button", { type: "button", ariaPressed: String(on) },
        ...(mark ? [dot(mark)] : []),
        size === undefined ? name : `${name} ${size.toLocaleString()}`);
      btn.dataset.id = `${id}/${name}`;
      btn.addEventListener("click", () => {
        pick();
        draw();
        $(id).querySelector("[aria-pressed=true]")?.focus();
      });
      return btn;
    }));
  };
  fill("views", [
    { name: "Tree", on: view === "tree", pick: () => setView("tree", false) },
    { name: "Columns", on: view === "columns", pick: () => setView("columns", false) },
  ]);
  fill("groups", ["Topic", "Repository"].map((name) => ({
    name,
    on: group === name,
    pick: () => {
      group = name;
      flipped = new Map();
      shown = new Map();
      selectedTopic = null;
    },
  })));
  fill("filters", filters.map((f, i) => ({
    name: f.name,
    size: facts.filter(f.test).length,
    mark: f.dot,
    on: filter === i,
    pick: () => {
      filter = i;
      flipped = new Map();
      shown = new Map();
    },
  })).filter((c) => c.size || c.on));
}

function draw(moving = false) {
  const empty = total === 0 && !facts.length;
  $("bar").hidden = $("view").hidden = !org || empty;
  $("status").textContent = "";
  if (!org) {
    $("legend").hidden = true;
    $("mobile-crumb").hidden = true;
    return;
  }
  if (empty) {
    $("legend").hidden = true;
    $("mobile-crumb").hidden = true;
    $("status").textContent = "No facts are stored yet. Agents store them as they work.";
    return;
  }

  drawChoices();
  const query = $("find").value.trim();
  const list = facts.filter(filters[filter].test);
  const isFiltered = Boolean(query || filter !== 0);
  $("match-pill").hidden = !isFiltered;
  if (isFiltered) $("match-pill").textContent = `Showing ${list.length.toLocaleString()} of ${(total ?? facts.length).toLocaleString()}`;

  const isTree = view === "tree";
  $("tree").hidden = !isTree;
  $("tree-actions").hidden = !isTree || PHONE.matches;
  $("legend").hidden = !isTree || PHONE.matches;
  $("columns").hidden = isTree;
  $("mobile-crumb").hidden = isTree || !PHONE.matches;
  $("fact").hidden = !isTree || !selected;
  $("resizer").hidden = !isTree || !selected || PHONE.matches;

  if (isTree) {
    drawTree(list, query, moving);
  } else {
    hideTip();
    drawColumns(list, query);
  }

  // Single owner for rendering or loading the active fact detail.
  if (selected && selectedFact?.id === selected) {
    if (isTree) showFactDrawer(selectedFact);
    else showFactReader(selectedFact);
  } else if (selected && selected === failedFactID) {
    showDetailError(selected, failedFactError);
  } else if (selected) {
    fetchFact(selected);
  } else if (!isTree) {
    $("reader-body").replaceChildren(el("div", { className: "reader-empty", textContent: "Select a fact to read." }));
  }
}

// ==================== TREE VIEW (Option 1) ====================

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

function topics(id, list) {
  const branches = group === "Topic"
    ? groupBy(list, (f) => f.tags?.[0], "No topic")
    : groupBy(list, (f) => f.repo, "No repository");
  return branches.map((b) => {
    const branch = { id: `${id}/${encodeURIComponent(b.id)}`, name: group === "Topic" ? b.name : lastPart(b.name), title: b.name, count: b.facts.length };
    const parts = group === "Topic" && b.facts.length > SPLIT ? groupBy(b.facts, (f) => f.tags?.[1], "No second tag") : [];
    if (parts.length < 2) return { ...branch, facts: b.facts };
    return { ...branch, branches: parts.map((p) => ({ id: `${branch.id}/${encodeURIComponent(p.id)}`, name: p.name, title: p.name, count: p.facts.length, facts: p.facts })) };
  });
}

function build(list) {
  const byScope = new Map();
  for (const f of list) {
    const id = scopeID(f.scope_type, f.scope_slug);
    if (!byScope.has(id)) byScope.set(id, []);
    byScope.get(id).push(f);
  }
  const scope = (type, item, inner = [], ownName = "") => {
    const id = scopeID(type, item.slug);
    const own = byScope.get(id) ?? [];
    const below = inner.filter(Boolean);
    const size = own.length + below.reduce((sum, b) => sum + b.count, 0);
    if (!size) return null;
    const ownTopics = topics(id, own);
    const branches = below.length && own.length
      ? [{ id: `${id}#own`, name: ownName, title: ownName, count: own.length, branches: ownTopics }, ...below]
      : [...below, ...ownTopics];
    return { id, name: item.name, title: `${item.name} (${type})`, note: type[0].toUpperCase() + type.slice(1), count: size, scope: true, branches };
  };
  return scope("company", org.company, [
    ...org.units.map((u) => scope("unit", u, org.teams.filter((t) => t.unit_slug === u.slug).map((t) => scope("team", t)), "Whole unit")),
    ...org.functions.map((f) => scope("function", f)),
  ], "Everyone");
}

function trim(root) {
  const above = [];
  let top = root;
  while (top.branches.length === 1 && top.branches[0].scope) {
    above.push(top.name);
    [top] = top.branches;
  }
  const names = above.join(" / ");
  return names ? { ...top, title: `${names} / ${top.title}`, note: names } : top;
}

const factsOf = (b) => b.facts ?? b.branches.flatMap(factsOf);

function collectBranches(b, acc = []) {
  acc.push(b);
  if (b.branches) b.branches.forEach((child) => collectBranches(child, acc));
  return acc;
}

$("expand-all").addEventListener("click", () => {
  if (!currentRoot) return;
  for (const b of collectBranches(currentRoot)) {
    flipped.set(b.id, true);
    if (b.facts) shown.set(b.id, Infinity);
  }
  draw(true);
});

$("collapse-all").addEventListener("click", () => {
  if (!currentRoot) return;
  for (const b of collectBranches(currentRoot)) {
    flipped.set(b.id, b === currentRoot);
  }
  draw(true);
});

function drawTree(list, query, moving) {
  const active = document.activeElement?.dataset?.id;
  const root = build(list);
  currentRoot = root ? trim(root) : null;
  visibleFactIDs = [];

  const before = moving && !STILL.matches && places();
  const canvas = el("div", { id: "canvas" });
  if (!currentRoot) {
    const all = el("button", { type: "button", className: "secondary", textContent: "Show all facts" });
    all.addEventListener("click", () => {
      filter = 0;
      $("find").value = "";
      load().catch(showError);
    });
    canvas.append(el("p", { className: "nothing", textContent: "No facts match. " }, all));
  } else {
    layOut(canvas, currentRoot, list.length <= SMALL || Boolean(query), query);
  }
  $("tree").replaceChildren(canvas);
  hideTip();
  if (before) move(before);
  if (active) $("tree").querySelector(`[data-id="${CSS.escape(active)}"]`)?.focus({ preventScroll: true });
  updatePrevNext();
}

const places = () => new Map([...$("tree").querySelectorAll("[data-id]")].map((node) => [node.dataset.id, node.offsetTop]));

function move(before) {
  const timing = { duration: 180, easing: "ease-out" };
  for (const node of $("tree").querySelectorAll("[data-id]")) {
    const old = before.get(node.dataset.id);
    if (old === undefined) node.animate([{ opacity: 0, transform: "translateX(-8px)" }, {}], timing);
    else if (old !== node.offsetTop) node.animate([{ transform: `translateY(${old - node.offsetTop}px)` }, {}], timing);
  }
  $("tree").querySelector("svg")?.animate([{ opacity: 0 }, {}], timing);
}

const BRANCH = 46;
const SCOPE = 62;
const FACT = 36;
const BUD = 21;

function layOut(canvas, root, small, query) {
  const phone = PHONE.matches;
  const page = small ? Infinity : PAGE;
  const isOpen = (b) => flipped.get(b.id) ?? (small || (b.scope && b.branches.length === 1) || b === root || (!phone && b.facts?.length === 1));
  const onPath = new Set();
  (function mark(b) {
    const found = b.branches ? b.branches.map(mark).some(Boolean) : b.facts.some((f) => f.id === selected);
    if (found) onPath.add(b);
    return found;
  })(root);

  const space = Math.max(480, $("tree").clientWidth - 24);
  const size = NARROW.matches ? 152 : 182;
  const gap = NARROW.matches ? 28 : 40;
  const left = (depth) => 24 + depth * (size + gap);
  const lines = [];
  const nodes = [];
  let y = 44;
  let right = 0;

  const put = (node, depth, width, height, middle) => {
    if (phone) node.style.paddingLeft = `${16 + depth * 18}px`;
    else Object.assign(node.style, { left: `${left(depth)}px`, top: `${middle - height / 2}px`, width: `${width}px`, height: `${height}px` });
    right = Math.max(right, left(depth) + width);
    nodes.push(node);
  };

  const placeNode = (b, depth) => {
    const open = isOpen(b);
    const lit = onPath.has(b);
    const allFacts = factsOf(b);
    const verifiedCount = allFacts.filter((f) => f.verified).length;
    const pct = allFacts.length ? Math.round((verifiedCount / allFacts.length) * 100) : 0;

    const fill = el("span", { className: "ratio-fill" });
    fill.style.width = `${pct}%`;
    const ratio = el("span", { className: "ratio-bar", ariaHidden: "true" }, fill);

    const button = el("button", {
      type: "button",
      className: `branch${b.scope ? " scope" : ""}${lit ? " lit" : ""}`,
      title: `${b.title} — ${verifiedCount} of ${allFacts.length} verified`,
      ariaExpanded: String(open),
    },
    el("span", { className: "chev", ariaHidden: "true" }),
    el("span", { className: "label-wrap" }, el("b", { textContent: b.name }), ...(b.note ? [el("small", { textContent: b.note })] : [])),
    el("i", { textContent: b.count.toLocaleString() }),
    ...(phone ? [] : [ratio]));
    button.setAttribute("aria-label", `${b.title}, ${count(b.count)}, ${verifiedCount} verified`);
    button.dataset.id = b.id;
    const flip = () => { flipped.set(b.id, !open); draw(true); };
    button.addEventListener("click", flip);

    const middle = y;
    put(button, depth, size, b.scope ? 52 : 38, middle);
    const join = (end, on) => lines.push({ x: left(depth) + size, y: middle, end, lit: on });

    if (!open) {
      const room = Math.floor((space - left(depth + 1) - 16) / BUD);
      if (!phone && room > 3) {
        const dots = buds(allFacts, room, flip);
        dots.style.left = `${left(depth + 1) + 8}px`;
        dots.style.top = `${middle - 18}px`;
        nodes.push(dots);
        right = Math.max(right, left(depth + 1) + Math.min(allFacts.length, room) * BUD + 40);
        join(middle, false);
      }
      allFacts.forEach((f) => visibleFactIDs.push(f.id));
    } else if (b.branches) {
      b.branches.forEach((inner, i) => {
        if (i && inner.scope) y += 8;
        join(y, onPath.has(inner));
        placeNode(inner, depth + 1);
      });
    } else {
      const width = Math.max(240, space - left(depth + 1));
      const limit = shown.get(b.id) ?? page;
      const listed = b.facts.filter((f, i) => i < limit || f.id === selected);
      b.facts.forEach((f) => visibleFactIDs.push(f.id));
      const row = (node, on) => {
        put(node, depth + 1, width, FACT - 2, y);
        join(y, on);
        y += FACT;
      };
      for (const f of listed) row(factButton(f, query), f.id === selected);
      const rest = b.facts.length - listed.length;
      if (rest > 0) {
        const more = el("button", { type: "button", className: "more", textContent: `Show ${Math.min(rest, 3 * PAGE)} more of ${b.facts.length.toLocaleString()}` });
        more.dataset.id = `${b.id}#more`;
        more.addEventListener("click", () => {
          const next = b.facts.find((f) => !listed.includes(f));
          shown.set(b.id, limit + 3 * PAGE);
          draw(true);
          if (rest <= 3 * PAGE && next) $("tree").querySelector(`[data-id="${CSS.escape(next.id)}"]`)?.focus({ preventScroll: true });
        });
        row(more, false);
      }
      y += BRANCH - FACT;
    }
    y = Math.max(y, middle + (b.scope ? SCOPE : BRANCH));
  };
  placeNode(root, 0);

  canvas.className = phone ? "rows" : "drawn";
  if (!phone) {
    canvas.style.width = `${right}px`;
    canvas.style.height = `${y + 20}px`;
    canvas.append(drawLines(lines, gap, right, y + 20));
  }
  canvas.append(...nodes);
}

function buds(list, room, expand) {
  const most = Math.min(room, 32);
  const listed = list.length > most ? list.slice(0, most - 2) : list;
  const rest = list.length - listed.length;
  const row = el("div", { className: "buds" });
  for (const f of listed) {
    const st = stateOf(f);
    const title = f.summary || headline(f.content, f.content_truncated);
    const b = el("button", {
      type: "button",
      className: `bud-btn${f.id === selected ? " active" : ""}`,
      ariaLabel: `${st.text}: ${title}`,
    }, dot(st.dot));
    b.addEventListener("mouseenter", () => showTip(b, st, title));
    b.addEventListener("focus", () => showTip(b, st, title));
    b.addEventListener("mouseleave", hideTip);
    b.addEventListener("blur", hideTip);
    b.addEventListener("click", (e) => { e.stopPropagation(); openFact(f.id); });
    row.append(b);
  }
  if (rest > 0) {
    const more = el("button", { type: "button", className: "bud-more", textContent: `+${rest.toLocaleString()}`, title: `Expand to see all ${list.length.toLocaleString()} facts` });
    more.addEventListener("click", (e) => { e.stopPropagation(); expand(); });
    row.append(more);
  }
  return row;
}

function showTip(anchor, state, title) {
  const tip = $("bud-tip");
  tip.replaceChildren(
    el("div", { className: "tip-state" }, dot(state.dot), state.text),
    el("div", { className: "tip-title", textContent: title }),
  );
  tip.hidden = false;
  const r = anchor.getBoundingClientRect();
  const tw = tip.offsetWidth;
  const left = Math.min(window.innerWidth - tw - 12, Math.max(12, r.left + r.width / 2 - tw / 2));
  const top = r.top > 76 ? r.top - tip.offsetHeight - 8 : r.bottom + 8;
  tip.style.left = `${left}px`;
  tip.style.top = `${top}px`;
}

function hideTip() { $("bud-tip").hidden = true; }

function factButton(f, query) {
  const state = stateOf(f);
  const text = f.summary || headline(f.content, f.content_truncated);
  const btn = el("button", { type: "button", className: "fact", ariaPressed: String(f.id === selected) },
    dot(state.dot),
    el("span", { className: "name" }, ...highlighted(text, query)),
    ...(expiring(f) ? [el("span", { className: "exp-tag", textContent: "Expiring" })] : []),
    el("code", { textContent: shortID(f.id) }));
  btn.title = text;
  btn.setAttribute("aria-label", `${state.text}: ${text}, ${shortID(f.id)}`);
  btn.dataset.id = f.id;
  btn.addEventListener("click", () => openFact(f.id));
  return btn;
}

function drawLines(lines, gap, width, height) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("width", width);
  svg.setAttribute("height", height);
  for (const { x, y, end, lit } of lines.sort((a, b) => a.lit - b.lit)) {
    const path = document.createElementNS(ns, "path");
    const turn = x + gap / 2;
    path.setAttribute("d", end === y ? `M${x} ${y}h${gap}` : `M${x} ${y}H${turn - 10}q10 0 10 10V${end - 10}q0 10 10 10H${x + gap}`);
    if (lit) path.setAttribute("class", "lit");
    svg.append(path);
  }
  return svg;
}

function stepFact(delta) {
  if (!visibleFactIDs.length) return;
  const idx = visibleFactIDs.indexOf(selected);
  const next = idx === -1 ? 0 : (idx + delta + visibleFactIDs.length) % visibleFactIDs.length;
  openFact(visibleFactIDs[next]);
}

function updatePrevNext() {
  const has = visibleFactIDs.length > 1 && selected !== null;
  if (prevBtn) prevBtn.disabled = !has;
  if (nextBtn) nextBtn.disabled = !has;
}

// Resizable drawer handle
const resizer = $("resizer");
let dragging = false;
resizer.addEventListener("pointerdown", (e) => {
  dragging = true;
  resizer.classList.add("dragging");
  resizer.setPointerCapture(e.pointerId);
});
resizer.addEventListener("pointermove", (e) => {
  if (!dragging) return;
  const w = Math.min(680, Math.max(300, window.innerWidth - e.clientX));
  document.documentElement.style.setProperty("--drawer-w", `${w}px`);
});
resizer.addEventListener("pointerup", () => { dragging = false; resizer.classList.remove("dragging"); });

// ==================== COLUMNS VIEW (Option 2) ====================

function buildScopes(list) {
  const byScope = new Map();
  for (const f of list) {
    const k = scopeKey(f.scope_type, f.scope_slug);
    if (!byScope.has(k)) byScope.set(k, []);
    byScope.get(k).push(f);
  }
  const out = [];
  const addScope = (type, slug, name, indent, note) => {
    const items = byScope.get(scopeKey(type, slug)) ?? [];
    if (items.length) out.push({ id: scopeKey(type, slug), type, slug, name, indent, note, facts: items });
  };
  addScope("company", org.company.slug, org.company.name, 0, "Company");
  for (const u of org.units) {
    const uTeams = org.teams.filter((t) => t.unit_slug === u.slug);
    const hasTeamFacts = uTeams.some((t) => byScope.has(scopeKey("team", t.slug)));
    const uFacts = byScope.get(scopeKey("unit", u.slug)) ?? [];
    if (uFacts.length || hasTeamFacts) {
      addScope("unit", u.slug, u.name, 0, "Unit");
      for (const t of uTeams) addScope("team", t.slug, t.name, uFacts.length ? 1 : 0, u.name);
    }
  }
  for (const fn of org.functions) addScope("function", fn.slug, fn.name, 0, "Function");
  return out;
}

function buildTopics(list) {
  const map = new Map();
  for (const f of list) {
    const raw = group === "Topic" ? (f.tags?.[0] ?? "") : (f.repo ?? "");
    const id = raw || "__none__";
    if (!map.has(id)) {
      map.set(id, {
        id,
        raw,
        name: raw ? (group === "Topic" ? raw : lastPart(raw)) : (group === "Topic" ? "No topic" : "No repository"),
        facts: [],
      });
    }
    map.get(id).facts.push(f);
  }
  return [...map.values()].sort((a, b) => b.facts.length - a.facts.length || a.name.localeCompare(b.name));
}

function setActiveCol(col) {
  activeCol = col;
  for (const name of ["scopes", "topics", "facts"]) {
    $(`col-${name}`).classList.toggle("focused", activeCol === name);
  }
}

for (const name of ["scopes", "topics", "facts"]) {
  $(`col-${name}`).addEventListener("focusin", () => setActiveCol(name));
}

function drawColumns(filtered, query) {
  const focusedColId = pendingColumnFocus ?? ($("columns").contains(document.activeElement) ? document.activeElement?.dataset?.colId : null);
  pendingColumnFocus = null;

  scopeList = buildScopes(filtered);
  const showScopes = scopeList.length > 1;
  $("col-scopes").hidden = !showScopes;

  const renderedScopes = showScopes
    ? [{ id: "__all__", name: "All scopes", indent: 0, note: org.company.name, facts: filtered }, ...scopeList]
    : scopeList;

  if (!renderedScopes.length) {
    topicList = [];
    factList = [];
    $("scopes-list").replaceChildren();
    $("topics-list").replaceChildren(el("p", { className: "reader-empty", textContent: "No matching facts." }));
    $("facts-list").replaceChildren();
    if (!selected) {
      $("reader-body").replaceChildren(el("div", { className: "reader-empty", textContent: "Try clearing the search or filter." }));
    }
    updateMobileCrumb(false, null, null);
    return;
  }

  if (!renderedScopes.some((s) => s.id === selectedScope)) {
    selectedScope = showScopes ? "__all__" : renderedScopes[0].id;
  }
  const activeScopeObj = renderedScopes.find((s) => s.id === selectedScope) ?? renderedScopes[0];
  $("scope-badge").hidden = showScopes;
  $("scope-badge").textContent = activeScopeObj.name;
  $("scopes-count").textContent = String(scopeList.length);
  $("topics-title").textContent = group === "Topic" ? "Topics" : "Repositories";

  topicList = buildTopics(activeScopeObj.facts);
  if (!topicList.some((t) => t.id === selectedTopic)) selectedTopic = topicList[0]?.id ?? null;
  const activeTopicObj = topicList.find((t) => t.id === selectedTopic) ?? topicList[0];
  factList = activeTopicObj?.facts ?? [];
  $("facts-title").textContent = activeTopicObj ? activeTopicObj.name : "Facts";
  $("facts-count").textContent = String(factList.length);

  // Only auto-select on desktop when nothing is currently selected or failed.
  // Never overwrite an open fact across view switches or filtering.
  if (!PHONE.matches && !selected && !failedFactID && factList.length) {
    selected = factList[0].id;
    selectedFact = null;
  }

  // Render Scopes column
  $("scopes-list").replaceChildren(...renderedScopes.map((s) => {
    const vCount = s.facts.filter((f) => f.verified).length;
    const pct = s.facts.length ? Math.round((vCount / s.facts.length) * 100) : 0;
    const fill = el("div", { className: "micro-fill" });
    fill.style.width = `${pct}%`;
    const btn = el("button", {
      type: "button",
      className: `item-btn indent-${s.indent ?? 0}`,
      role: "option",
      ariaSelected: String(s.id === selectedScope),
    },
    el("div", { className: "item-row" }, el("span", { className: "item-name", textContent: s.name }), el("span", { className: "item-count", textContent: s.facts.length.toLocaleString() })),
    ...(s.note ? [el("span", { className: "item-sub", textContent: s.note })] : []),
    el("div", { className: "micro-bar" }, fill));
    btn.dataset.colId = `scope:${s.id}`;
    btn.addEventListener("click", () => {
      selectedScope = s.id;
      failedFactID = null;
      failedFactError = null;
      if (!PHONE.matches) { selected = null; selectedFact = null; }
      setActiveCol("scopes");
      pendingColumnFocus = btn.dataset.colId;
      if (PHONE.matches) mobileStage = "topics";
      draw();
    });
    return btn;
  }));

  // Render Topics column
  $("topics-list").replaceChildren(...topicList.map((t) => {
    const vCount = t.facts.filter((f) => f.verified).length;
    const pct = t.facts.length ? Math.round((vCount / t.facts.length) * 100) : 0;
    const fill = el("div", { className: "micro-fill" });
    fill.style.width = `${pct}%`;
    const bar = el("div", { className: "micro-bar", title: `${vCount} of ${t.facts.length} verified` }, fill);
    const btn = el("button", {
      type: "button",
      className: "item-btn",
      role: "option",
      ariaSelected: String(t.id === selectedTopic),
    },
    el("div", { className: "item-row" }, el("span", { className: "item-name", textContent: t.name }), el("span", { className: "item-count", textContent: t.facts.length.toLocaleString() })),
    bar);
    btn.dataset.colId = `topic:${t.id}`;
    btn.addEventListener("click", () => {
      selectedTopic = t.id;
      failedFactID = null;
      failedFactError = null;
      if (!PHONE.matches) { selected = null; selectedFact = null; }
      setActiveCol("topics");
      pendingColumnFocus = btn.dataset.colId;
      if (PHONE.matches) mobileStage = "facts";
      draw();
    });
    return btn;
  }));

  // Render Facts column (sub-group by 2nd tag when > SPLIT in Topic mode)
  const factNodes = [];
  if (group === "Topic" && factList.length > SPLIT) {
    const subMap = new Map();
    for (const f of factList) {
      const k = f.tags?.[1] || "Other";
      if (!subMap.has(k)) subMap.set(k, []);
      subMap.get(k).push(f);
    }
    const groups = [...subMap].sort((a, b) => b[1].length - a[1].length);
    if (groups.length > 1) {
      for (const [sub, members] of groups) {
        factNodes.push(el("div", { className: "sub-header", textContent: `${sub} (${members.length})` }));
        members.forEach((f) => factNodes.push(renderColumnFactRow(f, query)));
      }
    } else {
      factList.forEach((f) => factNodes.push(renderColumnFactRow(f, query)));
    }
  } else {
    factList.forEach((f) => factNodes.push(renderColumnFactRow(f, query)));
  }
  $("facts-list").replaceChildren(...factNodes);

  setActiveCol(activeCol);

  if (focusedColId) {
    const target = $("columns").querySelector(`[data-col-id="${CSS.escape(focusedColId)}"]`);
    if (target) {
      target.focus({ preventScroll: true });
      target.scrollIntoView({ block: "nearest", inline: "nearest" });
    }
  }

  if (PHONE.matches && !showScopes && mobileStage === "scopes") mobileStage = "topics";
  updateMobileCrumb(showScopes, activeScopeObj, activeTopicObj);
}

function renderColumnFactRow(f, query) {
  const st = stateOf(f);
  const title = f.summary || headline(f.content, f.content_truncated);
  const secondary = f.tags?.slice(1, 3) ?? [];
  const btn = el("button", {
    type: "button",
    className: "fact-btn",
    role: "option",
    ariaSelected: String(f.id === selected),
  },
  dot(st.dot),
  el("div", { className: "fact-main" },
    el("span", { className: "fact-title" }, ...highlighted(title, query)),
    el("div", { className: "fact-meta" },
      ...secondary.map((t) => el("span", { className: "fact-chip", textContent: t })),
      ...(expiring(f) ? [el("span", { className: "fact-chip warn", textContent: "Expiring" })] : []),
      el("code", { className: "fact-id", textContent: shortID(f.id) }))));
  btn.setAttribute("aria-label", `${st.text}: ${title}, ${shortID(f.id)}`);
  btn.dataset.colId = `fact:${f.id}`;
  btn.addEventListener("click", () => {
    setActiveCol("facts");
    pendingColumnFocus = btn.dataset.colId;
    if (PHONE.matches) mobileStage = "reader";
    openFact(f.id);
  });
  return btn;
}

function updateMobileCrumb(showScopes, scopeObj, topicObj) {
  const phone = PHONE.matches && view === "columns";
  $("mobile-crumb").hidden = !phone;
  if (!phone) {
    for (const id of ["col-scopes", "col-topics", "col-facts", "col-reader"]) $(id).classList.remove("mobile-hidden");
    return;
  }
  $("col-scopes").classList.toggle("mobile-hidden", !showScopes || mobileStage !== "scopes");
  $("col-topics").classList.toggle("mobile-hidden", mobileStage !== "topics");
  $("col-facts").classList.toggle("mobile-hidden", mobileStage !== "facts");
  $("col-reader").classList.toggle("mobile-hidden", mobileStage !== "reader");

  const labelMap = {
    scopes: org.company.name,
    topics: scopeObj?.name ?? "Topics",
    facts: topicObj?.name ?? "Facts",
    reader: `${topicObj?.name ?? "Facts"} › Fact`,
  };
  $("crumb-label").textContent = labelMap[mobileStage];
  $("crumb-back").hidden = (mobileStage === "scopes") || (mobileStage === "topics" && !showScopes);
}

$("crumb-back").addEventListener("click", () => {
  const showScopes = scopeList.length > 1;
  if (mobileStage === "reader") mobileStage = "facts";
  else if (mobileStage === "facts") mobileStage = "topics";
  else if (mobileStage === "topics" && showScopes) mobileStage = "scopes";
  draw();
});

// ==================== FACT FETCHING & DETAIL RENDERING ====================

function showLoadingDetail() {
  if (view === "columns") {
    $("reader-body").replaceChildren(el("div", { className: "reader-empty", role: "status", textContent: "Loading fact…" }));
  } else {
    const closeBtn = el("button", { type: "button", className: "icon-btn", textContent: "Close", title: "Close (Esc)" });
    closeBtn.addEventListener("click", closeFact);
    $("fact").replaceChildren(
      el("div", { className: "drawer-head" },
        el("span", { className: "state", role: "status", textContent: "Loading fact…" }),
        el("div", { className: "head-actions" }, closeBtn)),
    );
    $("fact").hidden = false;
    $("resizer").hidden = PHONE.matches;
  }
}

function showDetailError(id, error) {
  const retry = el("button", { type: "button", className: "secondary", textContent: "Try again" });
  retry.addEventListener("click", () => {
    failedFactID = null;
    failedFactError = null;
    // This button is about to be replaced, which would drop the keyboard focus.
    if (view === "tree") $("fact").focus();
    fetchFact(id);
  });
  const message = error?.message || "Could not load this fact.";
  if (view === "columns") {
    $("reader-body").replaceChildren(
      el("div", { className: "reader-empty", role: "alert" },
        el("p", { textContent: message }),
        retry),
    );
  } else {
    const closeBtn = el("button", { type: "button", className: "icon-btn", textContent: "Close", title: "Close (Esc)" });
    closeBtn.addEventListener("click", closeFact);
    $("fact").replaceChildren(
      el("div", { className: "drawer-head" },
        el("span", { className: "state", role: "alert", textContent: "Could not load fact" }),
        el("div", { className: "head-actions" }, closeBtn)),
      el("div", { className: "reader-empty", role: "alert" },
        el("p", { textContent: message }),
        retry),
    );
    $("fact").hidden = false;
    $("resizer").hidden = PHONE.matches;
  }
}

let opens = 0;
async function fetchFact(id) {
  // Always reflect loading in the active view even when deduplicating an in-flight request.
  showLoadingDetail();
  if (inFlightFactID === id) return;
  const turn = ++opens;
  inFlightFactID = id;
  failedFactID = null;
  failedFactError = null;
  let fact;
  try {
    fact = await api(`facts/${id}?${new URLSearchParams({ company })}`);
  } catch (error) {
    if (turn !== opens) return;
    inFlightFactID = null;
    failedFactID = id;
    failedFactError = error;
    selectedFact = null;
    showDetailError(id, error);
    if (view === "tree" && PHONE.matches && $("tree").contains(document.activeElement)) {
      $("fact").focus();
    }
    showError(error);
    return;
  }
  if (turn !== opens) return;
  inFlightFactID = null;
  failedFactID = null;
  failedFactError = null;
  showError(null);
  selectedFact = fact;
  if (view === "tree") {
    showFactDrawer(fact);
    $("fact").hidden = false;
    $("resizer").hidden = PHONE.matches;
    if (PHONE.matches) $("fact").focus();
    else $("tree").querySelector("[aria-pressed=true]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  } else {
    showFactReader(fact);
  }
}

function openFact(id) {
  selected = id;
  failedFactID = null;
  failedFactError = null;
  if (selectedFact?.id !== id) selectedFact = null;
  draw();
  if (view === "tree" && selectedFact?.id === id && PHONE.matches) $("fact").focus();
}

function closeFact() {
  const id = selected;
  opens++;
  inFlightFactID = null;
  failedFactID = null;
  failedFactError = null;
  selected = null;
  selectedFact = null;
  $("fact").hidden = true;
  $("resizer").hidden = true;
  $("fact").replaceChildren();
  draw();
  if (view === "tree" && id && document.activeElement !== $("find")) {
    ($("tree").querySelector(`[data-id="${CSS.escape(id)}"]`) ?? $("tree").querySelector("button"))?.focus({ preventScroll: true });
  }
}

function showFactDrawer(f) {
  const st = stateOf({ ...f, verified: f.last_verified_at });
  prevBtn = el("button", { type: "button", className: "icon-btn", textContent: "↑", title: "Previous fact (↑)", ariaLabel: "Previous fact" });
  prevBtn.addEventListener("click", () => stepFact(-1));
  nextBtn = el("button", { type: "button", className: "icon-btn", textContent: "↓", title: "Next fact (↓)", ariaLabel: "Next fact" });
  nextBtn.addEventListener("click", () => stepFact(1));
  const closeBtn = el("button", { type: "button", className: "icon-btn", textContent: "Close", title: "Close (Esc)" });
  closeBtn.addEventListener("click", closeFact);

  const blocks = bodyBlocksFor(f);
  const contentNode = el("div", { className: "content" });
  if (f.content.length > 600 && blocks.length > 2) {
    contentNode.append(...blocks.slice(0, 2), el("details", {}, el("summary", { textContent: "Read more" }), ...blocks.slice(2)));
  } else {
    contentNode.append(...blocks);
  }

  const surfaced = [];
  if (f.tags?.length) {
    surfaced.push(el("h3", { textContent: "Tags" }), el("div", { className: "tags-row" }, ...f.tags.map(tagButton)));
  }
  if (f.sources?.length) {
    surfaced.push(el("h3", { textContent: "Sources" }), el("div", { className: "source-list" }, ...f.sources.map((s) => sourceLink(s, false))));
  }

  const rows = el("dl");
  const add = (name, ...vals) => rows.append(el("dt", { textContent: name }), el("dd", {}, ...vals));
  if (f.scope_wide) add("Applies to", "Everything in it, not one service");
  if (f.summary_added_at) add("Title added", day(f.summary_added_at) + (f.summary_added_by_key ? ` by ${f.summary_added_by_key}` : ""));
  if (f.last_verified_at) {
    const commits = Object.entries(f.last_verified_commits ?? {}).map(([repo, c]) => el("div", {}, `${lastPart(repo)} at `, el("code", { textContent: c.slice(0, 7) })));
    add("Verified", el("div", { textContent: day(f.last_verified_at) + (f.last_verified_by || f.last_verified_agent ? ` by ${f.last_verified_by || f.last_verified_agent}` : "") }), ...commits);
  }
  if (f.expires_at) add("Expires", day(f.expires_at));
  add("Confidence", `${Math.round(f.confidence * 100)}%`);

  const older = olderVersions(f);
  const historyNodes = older.length ? [
    el("h3", { textContent: "What it replaced" }),
    ...older.map((v) => el("p", { className: "version" }, ...inline(v.content + (v.content_truncated ? "…" : "")), el("br"), el("small", { textContent: `Stored ${by(day(v.created_at), v)}` }))),
    ...(f.history_omitted ? [el("p", { className: "version", textContent: `${f.history_omitted} more versions aren't shown.` })] : []),
  ] : [];

  $("fact").replaceChildren(
    el("div", { className: "drawer-head" },
      el("span", { className: `state ${st.dot}` }, dot(st.dot), st.text),
      el("code", { className: "head-id", textContent: shortID(f.id) }),
      el("div", { className: "head-actions" }, prevBtn, nextBtn, closeBtn)),
    el("div", { className: "drawer-tools" }, copyButton("Copy ID", f.id), copyButton("Copy text", f.content)),
    ...(f.summary ? [el("h2", { textContent: f.summary })] : []),
    contentNode,
    ...(surfaced.length ? [el("div", { className: "surfaced-meta" }, ...surfaced)] : []),
    el("p", { className: "about", textContent: `${place(f)}, stored ${by(day(f.created_at), f)}` }),
    el("details", {}, el("summary", { textContent: "Metadata & history" }), rows, copyable("ID", f.id), ...historyNodes),
  );
  $("fact").scrollTop = 0;
  updatePrevNext();
}

function showFactReader(f) {
  const st = stateOf({ ...f, verified: f.last_verified_at });
  const blocks = bodyBlocksFor(f);
  const cards = [];

  if (f.tags?.length) {
    cards.push(el("div", { className: "meta-card" },
      el("div", { className: "meta-label", textContent: "Tags" }),
      el("div", { className: "tags-row" }, ...f.tags.map(tagButton))));
  }
  cards.push(el("div", { className: "meta-card" },
    el("div", { className: "meta-label", textContent: "Sources" }),
    ...(f.sources?.length ? f.sources.map((s) => sourceLink(s, true)) : [el("span", { textContent: "None given" })])));

  if (f.last_verified_at) {
    const commits = Object.entries(f.last_verified_commits ?? {}).map(([repo, c]) => el("div", {}, `${lastPart(repo)}`, el("code", { className: "commit-pill", textContent: c.slice(0, 7) })));
    cards.push(el("div", { className: "meta-card" },
      el("div", { className: "meta-label", textContent: "Verification" }),
      el("div", { textContent: day(f.last_verified_at) + (f.last_verified_by || f.last_verified_agent ? ` by ${f.last_verified_by || f.last_verified_agent}` : "") }),
      ...commits));
  }

  cards.push(el("div", { className: "meta-card" },
    el("div", { className: "meta-label", textContent: "Details" }),
    ...(f.scope_wide ? [el("div", { textContent: "Applies to whole scope" })] : []),
    el("div", { textContent: `Confidence: ${Math.round(f.confidence * 100)}%` }),
    ...(f.expires_at ? [el("div", { textContent: `Expires: ${day(f.expires_at)}` })] : []),
    ...(f.summary_added_at ? [el("div", { textContent: `Title added: ${day(f.summary_added_at)}` })] : []),
    el("div", { textContent: `ID: ${shortID(f.id)}` })));

  const older = olderVersions(f);
  const historyNodes = older.length ? [
    el("div", { className: "history-box" },
      el("h3", { textContent: "What it replaced" }),
      ...older.map((v) => el("div", { className: "ver-item" },
        el("div", { className: "ver-text" }, ...inline(v.content + (v.content_truncated ? "…" : ""))),
        el("div", { className: "ver-date", textContent: `Stored ${by(day(v.created_at), v)}` }))),
      ...(f.history_omitted ? [el("div", { className: "ver-date", textContent: `${f.history_omitted} more versions aren't shown.` })] : [])),
  ] : [];

  $("reader-body").replaceChildren(
    el("div", { className: "reader-head" },
      el("span", { className: "state-pill" }, dot(st.dot), st.text),
      el("code", { className: "reader-id", textContent: shortID(f.id) }),
      el("div", { className: "reader-actions" }, copyButton("Copy ID", f.id), copyButton("Copy text", f.content))),
    ...(f.summary ? [el("h2", { textContent: f.summary })] : []),
    el("p", { className: "reader-scope", textContent: `${place(f)}, stored ${by(day(f.created_at), f)}` }),
    el("div", { className: "content" }, ...blocks),
    el("div", { className: "meta-grid" }, ...cards),
    ...historyNodes,
  );
  $("col-reader").scrollTop = 0;
}

// ==================== KEYBOARD SHORTCUTS ====================

document.addEventListener("keydown", (e) => {
  const inInput = ["INPUT", "TEXTAREA", "SELECT"].includes(e.target.tagName);
  if (e.key === "/" && !inInput && !$("tools").hidden) {
    e.preventDefault();
    $("find").focus();
    $("find").select();
    return;
  }
  if (e.key === "Escape") {
    if (e.target === $("find") && $("find").value) {
      $("find").value = "";
      load().catch(showError);
    } else if (view === "tree" && selected) {
      closeFact();
    } else if (view === "columns") {
      if (PHONE.matches && mobileStage === "reader") {
        mobileStage = "facts";
        draw();
      } else if ($("find").value) {
        $("find").value = "";
        load().catch(showError);
      } else if (filter !== 0) {
        filter = 0;
        draw();
      }
    }
    return;
  }
  if (inInput || !org) return;

  if (view === "tree") {
    if (selected && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
      e.preventDefault();
      stepFact(e.key === "ArrowDown" ? 1 : -1);
    }
    return;
  }

  // Sync activeCol to whichever column actually holds keyboard focus.
  const focused = document.activeElement;
  for (const name of ["scopes", "topics", "facts"]) {
    if ($(`col-${name}`).contains(focused)) {
      setActiveCol(name);
      break;
    }
  }

  // Columns keyboard navigation: ←/→ switch column, ↑/↓ step items.
  const cols = scopeList.length > 1 ? ["scopes", "topics", "facts"] : ["topics", "facts"];
  if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
    e.preventDefault();
    const step = e.key === "ArrowRight" ? 1 : -1;
    const nextCol = cols[Math.min(cols.length - 1, Math.max(0, cols.indexOf(activeCol) + step))];
    setActiveCol(nextCol);
    if (nextCol === "scopes" && selectedScope) pendingColumnFocus = `scope:${selectedScope}`;
    else if (nextCol === "topics" && selectedTopic) pendingColumnFocus = `topic:${selectedTopic}`;
    else if (nextCol === "facts") pendingColumnFocus = `fact:${selected ?? factList[0]?.id ?? ""}`;
    draw();
  } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
    e.preventDefault();
    const delta = e.key === "ArrowDown" ? 1 : -1;
    if (activeCol === "scopes" && scopeList.length > 1) {
      const ids = ["__all__", ...scopeList.map((s) => s.id)];
      const i = Math.max(0, ids.indexOf(selectedScope));
      selectedScope = ids[(i + delta + ids.length) % ids.length];
      failedFactID = null;
      failedFactError = null;
      if (!PHONE.matches) { selected = null; selectedFact = null; }
      pendingColumnFocus = `scope:${selectedScope}`;
      draw();
    } else if (activeCol === "topics" && topicList.length) {
      const i = Math.max(0, topicList.findIndex((t) => t.id === selectedTopic));
      selectedTopic = topicList[(i + delta + topicList.length) % topicList.length].id;
      failedFactID = null;
      failedFactError = null;
      if (!PHONE.matches) { selected = null; selectedFact = null; }
      pendingColumnFocus = `topic:${selectedTopic}`;
      draw();
    } else if (activeCol === "facts" && factList.length) {
      const i = Math.max(0, factList.findIndex((f) => f.id === selected));
      const nextID = factList[(i + delta + factList.length) % factList.length].id;
      pendingColumnFocus = `fact:${nextID}`;
      openFact(nextID);
    }
  }
});

// ==================== THEME ====================

const dark = matchMedia("(prefers-color-scheme: dark)");
const isDark = () => (document.documentElement.dataset.theme ?? (dark.matches ? "dark" : "light")) === "dark";
const nameTheme = () => { $("theme").textContent = isDark() ? "Light mode" : "Dark mode"; };
$("theme").addEventListener("click", () => {
  const next = isDark() ? "light" : "dark";
  document.documentElement.dataset.theme = next;
  nameTheme();
  if (parent !== window) parent.postMessage({ type: "preview-theme-changed", theme: next }, "*");
});
window.addEventListener("message", (e) => {
  if (e.data?.type === "preview-theme" && (e.data.theme === "light" || e.data.theme === "dark")) {
    document.documentElement.dataset.theme = e.data.theme;
    nameTheme();
  }
});
dark.addEventListener("change", nameTheme);
nameTheme();

PHONE.addEventListener("change", () => { if (org) draw(); });
new ResizeObserver(() => { if (org && view === "tree") draw(); }).observe($("tree"));

start().catch((error) => {
  if (error.status === 401) {
    $("open").hidden = false;
    $("key").focus();
  } else {
    showError(error);
  }
});

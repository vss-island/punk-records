import { $, busy, call, copyable, el, showError } from "./shared.js";
import { headline, inline, layOutText, link } from "./format.js";

let key = ""; // only here; the cookie of a session doesn't hold it
let session = {}; // expires_at is set if this browser stays signed in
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
const NARROW = matchMedia("(max-width: 1399px)");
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
  if (expiring(f)) return { dot: `expiring${f.verified ? " verified" : ""}`, text: `Expires soon, ${f.verified ? "verified" : "not verified yet"}` };
  return f.verified ? { dot: "verified", text: "Verified" } : { dot: "unverified", text: "Not verified yet" };
}

// shortID is enough of an ID to tell facts apart, and to find one.
const shortID = (id) => id.slice(0, 8);

const dot = (name) => el("span", { className: `dot ${name}`, ariaHidden: "true" });

// Opening the page. Without PUNK_API_KEY on punkd, no key is needed.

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
  await load(); // if it fails, the form for the key is still there to try again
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
    const branch = { id: `${id}/${encodeURIComponent(b.id)}`, name: group === "Topic" ? b.name : lastPart(b.name), title: b.name, count: b.facts.length };
    const parts = group === "Topic" && b.facts.length > SPLIT ? groupBy(b.facts, (f) => f.tags?.[1], "No second tag") : [];
    if (parts.length < 2) return { ...branch, facts: b.facts };
    return { ...branch, branches: parts.map((p) => ({ id: `${branch.id}/${encodeURIComponent(p.id)}`, name: p.name, title: p.name, count: p.facts.length, facts: p.facts })) };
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
  const scope = (type, item, inner = [], ownName = "") => {
    const id = scopeID(type, item.slug);
    const own = byScope.get(id) ?? [];
    const below = inner.filter(Boolean);
    const size = own.length + below.reduce((sum, b) => sum + b.count, 0);
    if (!size) return null;
    const ownTopics = topics(id, own);
    // Facts of the scope itself get a branch of their own beside the scopes below.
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

// trim drops the scopes at the start that have only one scope in them: they say
// nothing about where to look. The first branch then names them in small text.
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

function draw(moving = false) {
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
  const before = moving && !STILL.matches && places();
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
    layOut(canvas, trim(root), list.length <= SMALL);
  }
  $("tree").replaceChildren(canvas);
  if (before) move(before);
  if (active) $("tree").querySelector(`[data-id="${CSS.escape(active)}"]`)?.focus({ preventScroll: true });
}

// places is where each branch and fact is now, by its ID.
const places = () => new Map([...$("tree").querySelectorAll("[data-id]")].map((node) => [node.dataset.id, node.offsetTop]));

// move lets what was already there slide to its new place, and the rest appear.
function move(before) {
  const timing = { duration: 180, easing: "ease-out" };
  for (const node of $("tree").querySelectorAll("[data-id]")) {
    const old = before.get(node.dataset.id);
    if (old === undefined) node.animate([{ opacity: 0, transform: "translateX(-8px)" }, {}], timing);
    else if (old !== node.offsetTop) node.animate([{ transform: `translateY(${old - node.offsetTop}px)` }, {}], timing);
  }
  $("tree").querySelector("svg")?.animate([{ opacity: 0 }, {}], timing);
}

// Sizes in the drawing.
const BRANCH = 44; // from one branch to the next
const SCOPE = 60; // the same for a scope, which has two lines
const FACT = 36; // from one fact to the next
const BUD = 16; // from one dot to the next, beside a closed branch

// layOut fills canvas: what is in a branch starts beside it and goes down, so a
// branch stays where it is when it opens. A closed branch has a dot for each of
// its facts, and one with a single fact is open from the start. On a phone the
// same branches and facts are a list with steps.
function layOut(canvas, root, small) {
  const phone = PHONE.matches;
  const page = small ? Infinity : PAGE;
  const isOpen = (b) => flipped.get(b.id) ?? (small || b.scope && b.branches.length === 1 || b === root || !phone && b.facts?.length === 1);
  const onPath = new Set();
  (function mark(b) {
    const found = b.branches ? b.branches.map(mark).some(Boolean) : b.facts.some((f) => f.id === selected);
    if (found) onPath.add(b);
    return found;
  })(root);

  const space = $("tree").clientWidth - 24;
  const size = NARROW.matches ? 132 : 160; // the width of a branch
  const gap = NARROW.matches ? 28 : 40; // between a branch and what is in it
  const left = (depth) => 24 + depth * (size + gap);
  const lines = [];
  const nodes = [];
  let y = 50; // the middle of the next row
  let right = 0;

  // put adds a node, at its place in the drawing or at its step in the list.
  const put = (node, depth, width, height, middle) => {
    if (phone) node.style.paddingLeft = `${16 + depth * 20}px`;
    else Object.assign(node.style, { left: `${left(depth)}px`, top: `${middle - height / 2}px`, width: `${width}px`, height: `${height}px` });
    right = Math.max(right, left(depth) + width);
    nodes.push(node);
  };

  const place = (b, depth) => {
    const open = isOpen(b);
    const lit = onPath.has(b);
    const button = el("button", { type: "button", className: `branch${b.scope ? " scope" : ""}${lit ? " lit" : ""}`, title: b.title, ariaExpanded: String(open) },
      el("span", {}, el("b", { textContent: b.name }), ...(b.note ? [el("small", { textContent: b.note })] : [])), el("i", { textContent: b.count.toLocaleString() }));
    button.setAttribute("aria-label", `${b.title}, ${count(b.count)}`);
    button.dataset.id = b.id;
    const flip = () => {
      flipped.set(b.id, !open);
      draw(true);
    };
    button.addEventListener("click", flip);
    const middle = y;
    put(button, depth, size, b.scope ? 50 : 36, middle);
    const join = (end, on) => lines.push({ x: left(depth) + size, y: middle, end, lit: on });

    if (!open) {
      const room = Math.floor((space - left(depth + 1) - 12) / BUD);
      if (!phone && room > 3) {
        const dots = buds(factsOf(b), room);
        dots.addEventListener("click", flip);
        dots.style.left = `${left(depth + 1) + 12}px`;
        dots.style.top = `${middle - 18}px`;
        nodes.push(dots);
        right = Math.max(right, left(depth + 1));
        join(middle, false);
      }
    } else if (b.branches) {
      b.branches.forEach((inner, i) => {
        if (i && inner.scope) y += 8;
        join(y, onPath.has(inner));
        place(inner, depth + 1);
      });
    } else {
      const width = Math.max(240, space - left(depth + 1));
      const limit = shown.get(b.id) ?? page;
      const listed = b.facts.filter((f, i) => i < limit || f.id === selected);
      const row = (node, on) => {
        put(node, depth + 1, width, FACT - 2, y);
        join(y, on);
        y += FACT;
      };
      for (const f of listed) row(factButton(f), f.id === selected);
      const rest = b.facts.length - listed.length;
      if (rest > 0) {
        const more = el("button", { type: "button", className: "more", textContent: `Show ${Math.min(rest, 3 * PAGE)} more of ${b.facts.length.toLocaleString()}` });
        more.dataset.id = `${b.id}#more`;
        more.addEventListener("click", () => {
          const next = b.facts.find((f) => !listed.includes(f));
          shown.set(b.id, limit + 3 * PAGE);
          draw(true);
          // The last click removes this button, so the keyboard goes on at the first new fact.
          if (rest <= 3 * PAGE) $("tree").querySelector(`[data-id="${CSS.escape(next.id)}"]`)?.focus({ preventScroll: true });
        });
        row(more, false);
      }
      y += BRANCH - FACT;
    }
    y = Math.max(y, middle + (b.scope ? SCOPE : BRANCH));
  };
  place(root, 0);

  canvas.className = phone ? "rows" : "drawn";
  if (!phone) {
    canvas.style.width = `${right}px`;
    canvas.style.height = `${y}px`;
    canvas.append(drawLines(lines, gap, right, y));
  }
  canvas.append(...nodes);
}

const factsOf = (b) => b.facts ?? b.branches.flatMap(factsOf);

// buds are the dots beside a closed branch, one for each fact in it, up to 40.
function buds(list, room) {
  const most = Math.min(room, 40);
  const listed = list.length > most ? list.slice(0, most - 3) : list;
  const rest = list.length - listed.length;
  const row = el("div", { className: "buds", ariaHidden: "true" }, ...listed.map((f) => dot(stateOf(f).dot)));
  if (rest) row.append(`+${rest.toLocaleString()}`);
  return row;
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

// drawLines joins the branches to what is in them, the way to the open fact on top.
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
  else $("tree").querySelector("[aria-pressed=true]")?.scrollIntoView({ block: "nearest", inline: "nearest" });
}

function close() {
  const id = selected;
  opens++;
  selected = null;
  $("fact").hidden = true;
  $("fact").replaceChildren();
  draw();
  // The fact may not be in the tree any more, for example after a filter. If its
  // request failed while someone types a search, they keep typing.
  if (id && document.activeElement !== $("find")) ($("tree").querySelector(`[data-id="${CSS.escape(id)}"]`) ?? $("tree").querySelector("button"))?.focus({ preventScroll: true });
}

document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && selected && event.target !== $("find")) close();
});

function showFact(f) {
  const state = stateOf({ ...f, verified: f.last_verified_at });
  const closeButton = el("button", { type: "button", textContent: "Close" });
  closeButton.addEventListener("click", close);
  const rows = el("dl");
  const add = (name, ...values) => rows.append(el("dt", { textContent: name }), el("dd", {}, ...values));
  if (f.scope_wide) add("Applies to", "Everything in it, not one service");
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
    el("div", { className: "title" }, el("span", { className: `state ${state.dot}` }, dot(state.dot), state.text), el("code", { textContent: shortID(f.id) }), closeButton),
    ...(f.summary ? [el("h2", { textContent: f.summary })] : []),
    el("div", { className: "content" }, start ?? "", ...(rest.length ? [fold("Show more", ...rest)] : [])),
    el("p", { className: "about", textContent: `${place(f)}, stored ${by(day(f.created_at), f)}` }),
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

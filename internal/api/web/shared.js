// What the pages for keys and invites have in common. Text from punkd only ever
// goes into textContent, never into HTML.

export const $ = (id) => document.getElementById(id);

export function el(tag, props = {}, ...children) {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children);
  return node;
}

// call sends a request to punkd's API, with a key if there is one yet. Only with
// session does the browser send or keep the cookie that /facts signs in with.
export async function call(method, path, { key, body, session } = {}) {
  const headers = {};
  if (key) headers.Authorization = `Bearer ${key}`;
  if (body) headers["Content-Type"] = "application/json";
  let response;
  try {
    response = await fetch(`api/v1/${path}`, {
      method, headers, body: body && JSON.stringify(body), credentials: session ? "same-origin" : "omit", cache: "no-store",
    });
  } catch {
    throw new Error("Punk Records can't be reached. Check your connection and try again.");
  }
  const answer = await response.json().catch(() => ({}));
  if (!response.ok) {
    const error = new Error(sentence(answer.error || `Punk Records answered with status ${response.status}.`));
    error.status = response.status;
    throw error;
  }
  return answer;
}

// sentence makes one of punkd's error messages readable on a page.
function sentence(message) {
  const text = message.replace(/: (invalid input|conflict|not found|forbidden|unauthorized)$/, "");
  return text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? "" : ".");
}

export function showError(error) {
  $("error").textContent = error ? error.message : "";
  $("error").hidden = !error;
}

// busy keeps a form or button from being used twice while work runs.
export async function busy(buttons, work) {
  showError(null);
  for (const b of buttons) b.disabled = true;
  try {
    await work();
  } catch (error) {
    showError(error);
  } finally {
    for (const b of buttons) b.disabled = false;
  }
}

// copyable is a labeled value with a button that copies it.
export function copyable(label, value) {
  const text = el("code", { textContent: value });
  const button = el("button", { type: "button", className: "secondary", textContent: "Copy" });
  button.setAttribute("aria-label", `Copy: ${label}`);
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(value);
      button.textContent = "Copied";
    } catch { // no permission, or no https
      getSelection().selectAllChildren(text);
      button.textContent = "Press Ctrl+C or ⌘C";
    }
    setTimeout(() => { button.textContent = "Copy"; }, 2000);
  });
  return el("div", { className: "copyable" }, el("span", { className: "label", textContent: label }), el("div", {}, text, button));
}

export function showResult(title, ...children) {
  $("result").replaceChildren(el("h2", { textContent: title }), ...children);
  $("result").hidden = false;
  $("result").focus();
}

// showKey shows a new key and how to connect Claude with it.
export function showKey({ key, secret }) {
  const url = new URL("mcp", location.href).href;
  const header = `Bearer ${secret}`;
  showResult(
    `Key ${key.name} is ready`,
    el("p", { className: "warning", textContent: "Save it now. It can't be shown again. Anyone who has it can use it, so treat it like a password." }),
    copyable("API key", secret),
    el("h3", { textContent: "Claude Code" }),
    el("p", { textContent: "Run this once in a terminal:" }),
    copyable("Command", `claude mcp add --transport http --scope user punk-records "${url}" --header "Authorization: ${header}"`),
    el("h3", { textContent: "Claude app" }),
    el("p", { textContent: "Add a custom connector with this URL. Choose No sign-in, and add a request header named authorization with this value:" }),
    copyable("Server URL", url),
    copyable("Header value", header),
    el("p", { className: "hint", textContent: "Request headers are a beta that not every account has. On a Team or Enterprise plan, only an Owner can add the connector, and everyone then shares its key." }),
  );
}

// A page restored by the back button could still show a key.
addEventListener("pageshow", (event) => { if (event.persisted) location.reload(); });

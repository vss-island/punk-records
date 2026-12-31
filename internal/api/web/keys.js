import { $, busy, call, copyable, el, showError, showKey, showResult } from "./shared.js";

let adminKey = ""; // only here, never in a cookie or in browser storage

const api = (method, path, body) => call(method, path, { key: adminKey, body });
const day = (time) => new Date(time).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

$("insecure").hidden = isSecureContext;

$("open").addEventListener("submit", (event) => {
  event.preventDefault();
  busy([event.submitter], async () => {
    adminKey = $("admin-key").value.trim();
    try {
      await refresh();
    } catch (error) {
      adminKey = "";
      if (error.status === 401) error.message = "Punk Records doesn't know this key, or it was revoked.";
      if (error.status === 403) error.message = "This isn't an admin key. Member and maintainer keys can't create keys.";
      throw error;
    }
    await loadTeams();
    $("admin-key").value = "";
    $("open").hidden = true;
    $("manage").hidden = false;
    $("name").focus();
  });
});

async function loadTeams() {
  const { companies } = await api("GET", "companies");
  const lists = await Promise.all(companies.map(async (company) => {
    const { teams } = await api("GET", `companies/${encodeURIComponent(company.slug)}/teams`);
    return teams.map((team) => {
      const label = companies.length > 1 ? `${company.slug} / ${team.slug}` : team.slug;
      return el("option", { textContent: label, value: JSON.stringify({ company: company.slug, team: team.slug }) });
    });
  }));
  $("team").replaceChildren(...lists.flat());
  $("no-teams").hidden = lists.flat().length > 0;
  $("create").hidden = lists.flat().length === 0;
}

async function refresh() {
  const [{ keys }, { invites }] = await Promise.all([api("GET", "keys"), api("GET", "invites")]);
  const revoked = keys.filter((k) => k.revoked_at);
  fill("invites", "No open invites.", invites.map((i) => entry(i.name, `${where(i)}, until ${day(i.expires_at)}`,
    "Cancel", () => api("POST", `invites/${i.id}/cancel`))));
  fill("keys", "No keys yet, apart from the server's own.", keys.filter((k) => !k.revoked_at).map((k) => entry(k.name, `${where(k)}, since ${day(k.created_at)}`,
    "Revoke", () => api("POST", `keys/${encodeURIComponent(k.name)}/revoke`))));
  fill("revoked", "", revoked.map((k) => entry(k.name, `${where(k)}, revoked ${day(k.revoked_at)}`)));
  $("revoked-section").hidden = revoked.length === 0;
}

const where = (k) => `${k.role}, ${k.team ? `${k.company} / ${k.team}` : "every company"}`;

function fill(id, empty, entries) {
  $(id).replaceChildren(...(entries.length ? entries : [el("li", { className: "hint", textContent: empty })]));
}

// entry is a row of a list, with a button that has to be pressed twice.
function entry(name, details, action, run) {
  const row = el("li", {}, el("div", {}, el("strong", { textContent: name }), el("span", { className: "hint", textContent: details })));
  if (action) {
    const button = el("button", { type: "button", className: "secondary", textContent: action });
    button.setAttribute("aria-label", `${action} ${name}`);
    button.addEventListener("click", () => {
      if (!button.classList.contains("danger")) {
        button.classList.add("danger");
        button.textContent = `${action} for good?`;
        button.setAttribute("aria-label", `${action} ${name} for good?`);
        return;
      }
      busy([button], async () => {
        await run();
        await refresh();
      });
    });
    button.addEventListener("blur", () => {
      button.classList.remove("danger");
      button.textContent = action;
      button.setAttribute("aria-label", `${action} ${name}`);
    });
    row.append(button);
  }
  return row;
}

$("create").addEventListener("submit", (event) => {
  event.preventDefault();
  const kind = event.submitter?.value ?? "invite";
  busy($("create").querySelectorAll("button"), async () => {
    const body = { name: $("name").value.trim(), role: $("role").value, ...JSON.parse($("team").value) };
    if (kind === "key") {
      showKey(await api("POST", "keys", body));
    } else {
      showInvite(await api("POST", "invites", body));
    }
    $("name").value = "";
    await refresh();
  });
});

function showInvite({ invite, code }) {
  const link = new URL("join", location.href);
  link.hash = code;
  showResult(
    `Invite for ${invite.name} is ready`,
    el("p", { textContent: `Send this link to the person privately. It works once, until ${day(invite.expires_at)}, and can't be shown again.` }),
    copyable("Invite link", link.href),
    el("p", { className: "hint", textContent: "If they say it was already used, someone else has the key: revoke it below, and invite them again with another name." }),
  );
}

showError(null);

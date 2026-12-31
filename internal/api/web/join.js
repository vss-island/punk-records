import { $, busy, call, showError, showKey } from "./shared.js";

let code = "";

// start takes the invite code from the link. Browsers don't send the part of a
// URL after # to any server, and it is removed here so that it doesn't stay in
// the address bar.
async function start() {
  code = location.hash.slice(1);
  history.replaceState(null, "", location.pathname);
  $("invite").hidden = true;
  showError(null);
  try {
    if (!code) throw new Error("Open the whole invite link again. If you reloaded this page, the link is still in the message you got.");
    $("status").hidden = false;
    const invite = await call("POST", "invites/look-up", { body: { code } });
    $("team").textContent = invite.team;
    $("company").textContent = invite.company;
    $("name").textContent = invite.name;
    $("role").textContent = invite.role;
    $("invite").hidden = false;
  } catch (error) {
    explain(error);
    showError(error);
  } finally {
    $("status").hidden = true;
  }
}

// explain says what to do about an invite that doesn't work.
function explain(error) {
  if (!error.status || error.status >= 500) return;
  error.message += /invite has already been used/.test(error.message)
    ? " If that wasn't you, tell the person who sent it, because someone else has the key."
    : " Ask the person who sent it for a new one.";
}

$("generate").addEventListener("click", () => busy([$("generate")], async () => {
  let created;
  try {
    created = await call("POST", "invites/use", { body: { code } });
  } catch (error) {
    explain(error);
    throw error;
  }
  code = "";
  $("invite").hidden = true;
  showKey(created);
}));

// Opening another invite in this tab changes only the part after #.
addEventListener("hashchange", () => {
  if (location.hash.length > 1) location.reload();
});

start();

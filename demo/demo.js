// Answers the requests of the /facts page from facts.json, so that the demo needs
// no server. It loads before facts.js, and nothing reaches the network but that file.

const load = globalThis.fetch.bind(globalThis);
let file;
const snapshot = () => file ??= load("facts.json").then((response) => {
  if (!response.ok) throw new Error(`facts.json: status ${response.status}`);
  return response.json();
}).then(({ org, facts }) => ({
  org,
  // So that the example of a fact that expires soon never gets old.
  facts: facts.map(({ expires_in_days: days, ...f }) => days ? { ...f, expires_at: new Date(Date.now() + days * 86400000).toISOString() } : f),
})).catch((error) => {
  file = undefined; // the next request tries again
  throw error;
});

// outline is what GET /api/v1/facts/tree returns of a fact (Fact.Outline in internal/domain/tree.go).
function outline(f) {
  const text = [...f.content];
  return {
    id: f.id, scope_type: f.scope_type, scope_slug: f.scope_slug, summary: f.summary, tags: f.tags, expires_at: f.expires_at,
    content: text.slice(0, 200).join(""),
    content_truncated: text.length > 200,
    repo: f.sources?.find((s) => s.repo)?.repo,
    verified: Boolean(f.last_verified_at),
    replaced: (f.history ?? []).findIndex((v) => v.id === f.id) > 0,
  };
}

// hasWords is Fact.HasWords in internal/domain/tree.go.
function hasWords(f, words) {
  const text = [f.summary ?? "", f.content, ...(f.tags ?? [])].join("\n").toLowerCase();
  return words.every((w) => text.includes(w) || w.length >= 4 && f.id.startsWith(w));
}

globalThis.fetch = async (address) => {
  const url = new URL(address, location.href);
  const path = url.pathname.split("/api/v1/")[1];
  const { org, facts } = await snapshot();
  if (path === "session") return Response.json({});
  if (path === "companies") return Response.json({ companies: [org.company] });
  if (path === "facts/tree") {
    const words = (url.searchParams.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean);
    return Response.json({ org, facts: facts.filter((f) => hasWords(f, words)).map(outline) });
  }
  const fact = facts.find((f) => path === `facts/${f.id}`);
  return fact ? Response.json(fact) : Response.json({ error: "not found" }, { status: 404 });
};

#!/usr/bin/env bash
# Writes the public demo of the /facts page to the directory $1: punkd's own page
# with the facts in demo/facts.json, as plain files that never ask a server.
set -euo pipefail

out=${1:?usage: scripts/build-demo.sh <directory>}
cd "$(dirname "$0")/.."
web=internal/api/web

mkdir -p "$out/pages"
cp "$web"/{facts.js,format.js,shared.js,style.css,facts.css,anybody.woff2,geist.woff2,fonts-LICENSE.txt} demo/demo.js demo/demo.css "$out/pages/"
cp demo/facts.json "$out/"

# The same policy as punkd's contentSecurityPolicy, without frame-ancestors, which a page can't set itself.
policy="default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'"
note='<p id="demo">Demo: real facts that our agents stored, copied on 1 January 2027, and one example that expires. <a href="../">What is Punk Records?</a></p>'
awk -v policy="$policy" -v note="$note" '
  /<meta charset=/ { print; print "<meta http-equiv=\"Content-Security-Policy\" content=\"" policy "\">"; csp++; next }
  /<title>/ { print "<title>Demo - Punk Records</title>"; title++; next }
  /<script type="module" src="pages\/facts.js">/ { print "<link rel=\"stylesheet\" href=\"pages/demo.css\">"; print "<script type=\"module\" src=\"pages/demo.js\"></script>"; script++ }
  /<header>/ { print note; header++ }
  { print }
  END { if (csp != 1 || title != 1 || script != 1 || header != 1) { print "facts.html changed; update scripts/build-demo.sh" > "/dev/stderr"; exit 1 } }
' "$web/facts.html" > "$out/index.html"

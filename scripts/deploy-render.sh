#!/usr/bin/env bash
# Deploys a released image to a Render service, and waits until it is live:
#
#   RENDER_API_KEY=... RENDER_SERVICE_ID=srv-... scripts/deploy-render.sh v0.7.0 ghcr.io/vss-island/punk-records
#
# Without both variables it does nothing, so that forks can release without Render.
set -euo pipefail

tag="${1:?usage: $0 <tag> <image>}"
image="${2:?usage: $0 <tag> <image>}"
api="${RENDER_API_URL:-https://api.render.com/v1}"
interval="${RENDER_POLL_SECONDS:-10}"

fail() {
  echo "::error::$*"
  exit 1
}

if [[ -z "${RENDER_API_KEY:-}" && -z "${RENDER_SERVICE_ID:-}" ]]; then
  echo "::notice::RENDER_API_KEY and RENDER_SERVICE_ID aren't set, so nothing is deployed to Render"
  exit 0
fi
[[ -n "${RENDER_API_KEY:-}" ]] || fail "RENDER_SERVICE_ID is set, but the secret RENDER_API_KEY isn't"
[[ "${RENDER_SERVICE_ID:-}" =~ ^srv-[a-z0-9]+$ ]] || fail "RENDER_SERVICE_ID has to be the service's ID, which starts with srv-"
[[ "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "${tag} is not a stable release"

# A fix for an older version, or a re-run of an old release, must not downgrade the service.
tags="$(git ls-remote --tags --refs origin 'v*')"
newest="$(sed -nE 's|.*refs/tags/(v[0-9]+\.[0-9]+\.[0-9]+)$|\1|p' <<<"${tags}" | sort -V | tail -n1)"
if [[ "${newest}" != "${tag}" ]]; then
  echo "::notice::${newest} is newer than ${tag}, so ${tag} is not deployed to Render"
  exit 0
fi

body="$(mktemp)"
trap 'rm -f "${body}"' EXIT

# Prints the HTTP status, and leaves the response in $body. The key goes in through
# a file descriptor, so that it isn't in the process list.
call() {
  curl -sS --max-time 60 -o "${body}" -w '%{http_code}' \
    -H @<(printf 'Authorization: Bearer %s\n' "${RENDER_API_KEY}") -H 'Accept: application/json' "$@"
}
field() { jq -r "$1 // empty" "${body}" 2>/dev/null || true; }

deploys="${api}/services/${RENDER_SERVICE_ID}/deploys"
request="$(jq -nc --arg image "${image}:${tag#v}" '{imageUrl: $image}')"
# The registry can take a while to show an image that was just pushed, and Render
# then answers 400. Keep trying for 3 minutes.
for attempt in {1..19}; do
  code="$(call --retry 3 -X POST -H 'Content-Type: application/json' -d "${request}" "${deploys}")" ||
    fail "Could not reach Render, so ${tag} may not be deployed"
  [[ "${code}" == 400 && "$(field .message)" == *"unable to fetch image"* && "${attempt}" -lt 19 ]] || break
  echo "Render can't fetch the image yet; trying again"
  sleep "${interval}"
done
case "${code}" in
  201) ;;
  # Render gives no ID to follow in this case.
  202) fail "Render queued ${tag} behind another deploy. Check in its dashboard that it goes live" ;;
  *) fail "Render refused to deploy ${tag}: HTTP ${code} $(field .message)" ;;
esac
id="$(field .id)"
[[ "${id}" =~ ^dep-[a-z0-9]+$ ]] || fail "Render accepted ${tag} but returned no deploy ID. Check in its dashboard that it goes live"
echo "Render is deploying ${image}:${tag#v} as ${id}"

# Render fails a deploy whose start command takes more than 15 minutes, so wait longer.
deadline=$((SECONDS + ${RENDER_TIMEOUT_SECONDS:-1200}))
last=""
while ((SECONDS < deadline)); do
  # One failed request is no reason to stop looking.
  status=""
  if code="$(call "${deploys}/${id}")" && [[ "${code}" == 200 ]]; then
    status="$(field .status)"
  fi
  if [[ -n "${status}" && "${status}" != "${last}" ]]; then
    echo "Status: ${status}"
    last="${status}"
  fi
  case "${status}" in
    live)
      echo "::notice::${tag} is live on Render"
      exit 0
      ;;
    *failed | canceled | deactivated)
      fail "The deploy of ${tag} ended as ${status}. See the service's logs on Render"
      ;;
  esac
  sleep "${interval}"
done
fail "${tag} was not live on Render in time (last status: ${last:-unknown}). Check its dashboard"

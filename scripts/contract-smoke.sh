#!/usr/bin/env bash
# The legacy scripts/smoke.sh assertions on the kit image, beside the kit's scripts/smoke.sh: the public contract end to
# end, run hardened as the edge runs it with the legacy 192m memory limit. The legacy static MCP key is gone (spec 4.3.2):
# a personal access token, accepted only with MCP_ACCEPT_ACCESS_TOKENS, stands in for it, and the edge's mode (OAuth
# only, WM-08) is checked as the legacy oauth-only container was. Needs Linux, bash, curl and a Docker daemon.
set -euo pipefail

IMAGE="${1:?usage: contract-smoke.sh <api-image>}"
API_PORT="${CONTRACT_SMOKE_PORT:-19080}"
MCP_PORT="${CONTRACT_SMOKE_MCP_PORT:-19100}"
INGEST_PORT="${CONTRACT_SMOKE_INGEST_PORT:-19101}"
API="http://127.0.0.1:${API_PORT}"
MCP="http://127.0.0.1:${MCP_PORT}"
INGEST="http://127.0.0.1:${INGEST_PORT}"
SUFFIX="$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')"
NAME="wm-contract-smoke-${SUFFIX}"
EDGE_NAME="${NAME}-edge"
CURRENT="$NAME"
VOLUME="wm-contract-smoke-${SUFFIX}"
TOKEN="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
# Never fetched here: OAuth tokens are not used, and the API only compares the issuer a sign-in names with OIDC_ISSUER.
ISSUER="https://sso-${SUFFIX}.invalid"
RESOURCE="https://webhooks-mcp-${SUFFIX}.invalid/mcp"
META_URL="https://webhooks-mcp-${SUFFIX}.invalid/.well-known/oauth-protected-resource/mcp"
ACCEPT='application/json, text/event-stream'
HARDENED=(--read-only --cap-drop ALL --security-opt no-new-privileges --memory 192m)
OUT="$(mktemp)"

cleanup() {
  docker rm -f "$NAME" "$EDGE_NAME" >/dev/null 2>&1 || true
  docker volume rm "$VOLUME" >/dev/null 2>&1 || true
  rm -f "$OUT"
}
trap cleanup EXIT

pass() { echo "PASS $1"; }

fail() {
  echo "FAIL $1${2:+: $2}" >&2
  docker logs "$CURRENT" >&2 || true
  exit 1
}

# start runs serve on the volume, hardened; extra arguments (-e ...) go before the image.
start() {
  CURRENT="$1"
  shift
  docker run -d --name "$CURRENT" "${HARDENED[@]}" -v "$VOLUME":/data \
    -p "127.0.0.1:${API_PORT}:8080" -p "127.0.0.1:${MCP_PORT}:9100" -p "127.0.0.1:${INGEST_PORT}:9101" \
    -e INTERNAL_API_TOKEN="$TOKEN" -e OIDC_ISSUER="$ISSUER" -e MCP_OAUTH_ISSUER="$ISSUER" -e MCP_OAUTH_RESOURCE="$RESOURCE" \
    -e INGEST_BASE_URLS="{\"default\":\"${INGEST}\"}" "$@" "$IMAGE" >/dev/null
}

wait_healthy() {
  local _
  for _ in $(seq 1 30); do
    if curl -fsS "$API/healthz" >/dev/null 2>&1 && curl -fsS "$MCP/healthz" >/dev/null 2>&1 &&
      curl -fsS "$INGEST/healthz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  fail "$1" "the listeners did not become healthy within 30 s"
}

status() { curl -s -o /dev/null -w '%{http_code}' "$@"; }

# call POSTs stdin as JSON to an RPC on the internal listener, as the UI server does, with a session if given.
call() {
  local headers=(-H "Content-Type: application/json" -H "Authorization: Bearer ${TOKEN}")
  [ -z "${2:-}" ] || headers+=(-H "X-Session-Token: $2")
  curl -fsS -X POST "${headers[@]}" --data-binary @- "$API/$1"
}

# mcp_call POSTs the JSON-RPC request $1 to /mcp with the access token and prints the body.
mcp_call() {
  curl -sS -X POST "$MCP/mcp" -H "Authorization: Bearer ${ACCESS}" -H 'Content-Type: application/json' \
    -H "Accept: $ACCEPT" --data-binary "$1"
}

list_events() {
  mcp_call "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"list_events\",\"arguments\":{\"event_name\":\"$1\"}}}"
}

# check_oauth_wiring needs no live issuer: the protected-resource metadata and the 401 challenge.
check_oauth_wiring() {
  local mode="$1" body code resp challenge
  body="$(curl -sS -w '\n%{http_code}' "$MCP/.well-known/oauth-protected-resource/mcp")"
  code="${body##*$'\n'}"
  [ "$code" = 200 ] || fail "oauth wiring ($mode)" "metadata answered ${code}, want 200"
  grep -Fq "\"resource\":\"$RESOURCE\"" <<<"$body" || fail "oauth wiring ($mode)" "the metadata lacks the configured resource"
  grep -Fq '"scopes_supported":["webhooks-mcp","groups","openid","profile"]' <<<"$body" ||
    fail "oauth wiring ($mode)" "the metadata lacks the four advertised scopes"
  resp="$(curl -sS -D - -o /dev/null -w '%{http_code}' -X POST "$MCP/mcp" | tr -d '\r')"
  code="${resp##*$'\n'}"
  [ "$code" = 401 ] || fail "oauth wiring ($mode)" "POST /mcp without credentials answered ${code}, want 401"
  challenge="$(printf '%s\n' "$resp" | sed -n 's/^[Ww][Ww][Ww]-[Aa][Uu][Tt][Hh][Ee][Nn][Tt][Ii][Cc][Aa][Tt][Ee]: //p')"
  [ "$challenge" = "Bearer resource_metadata=\"$META_URL\"" ] ||
    fail "oauth wiring ($mode)" "the 401 challenge is ${challenge}"
  pass "metadata and the 401 challenge name the resource ($mode)"
}

docker volume create "$VOLUME" >/dev/null
start "$NAME" -e MCP_ACCEPT_ACCESS_TOKENS=true
wait_healthy "start"
pass "the API, MCP and ingest listeners answer /healthz under --memory 192m"

code="$(status -X POST "$MCP/mcp")"
[ "$code" = 401 ] || fail "mcp" "POST /mcp without a token answered ${code}, want 401"
pass "POST /mcp without a token is refused with 401"

body="$(curl -sS -w '\n%{http_code}' -X POST "$INGEST/hooks" -H 'Content-Type: application/json' \
  -d '{"event_name":"smoke.test","payload":{"ok":true}}')"
code="${body##*$'\n'}"
[ "$code" = 201 ] || fail "ingest" "POST /hooks answered ${code}, want 201"
grep -Fq '"duplicate":false' <<<"$body" || fail "ingest" "POST /hooks: the body lacks \"duplicate\":false"
pass "a typed ingest is stored: 201, duplicate false"

code="$(status -X POST "$MCP/hooks" -H 'Content-Type: application/json' -d '{}')"
[ "$code" = 404 ] || fail "routes" "POST /hooks on the MCP listener answered ${code}, want 404"
code="$(status -X POST "$INGEST/mcp" -H 'Content-Type: application/json' -d '{}')"
[ "$code" = 404 ] || fail "routes" "POST /mcp on the ingest listener answered ${code}, want 404"
pass "each listener serves only its own routes"

user="$(docker inspect --format '{{.Config.User}}' "$IMAGE")"
[ "$user" = "10001:10001" ] || fail "uid" "the image's user is ${user}, want 10001:10001"
uids="$(docker top "$NAME" -o pid,uid | awk 'NR > 1 { print $2 }' | sort -u)"
[ "$uids" = 10001 ] || fail "uid" "the container's processes run as ${uids}, want 10001"
pass "the container runs as 10001"

# A reader signs in once through the provider (as the UI server reports it), then makes an access token for MCP.
answer="$(printf '{"issuer":"%s","subject":"sub-%s","username":"smoke-%s","groups":["webhooks-mcp-reader"]}' \
  "$ISSUER" "$SUFFIX" "$SUFFIX" | call tenantkit.identity.v1.SessionService/CreateOIDCSession)" || fail "sign in" "exit $?"
session="$(sed -n 's/.*"sessionToken": *"\([^"]*\)".*/\1/p' <<<"$answer")"
[ -n "$session" ] || fail "sign in" "no session token in the answer"
answer="$(printf '{"name":"contract-smoke","scopes":["webhooks-mcp"],"ttl":"3600s"}' |
  call tenantkit.identity.v1.AccessTokenService/CreateToken "$session")" || fail "access token" "exit $?"
ACCESS="$(sed -n 's/.*"token": *"\([^"]*\)".*/\1/p' <<<"$answer")"
[ -n "$ACCESS" ] || fail "access token" "no token in the answer"

init="$(mcp_call '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}')"
grep -Fq '"serverInfo"' <<<"$init" || fail "mcp" "initialize returned no serverInfo"
pass "MCP initialize answers with serverInfo"

stored_pattern='"ok": ?true'
listed="$(list_events smoke.test)"
grep -Eq "$stored_pattern" <<<"$listed" || fail "list_events" "the stored payload is missing: ${listed}"
pass "list_events returns the stored payload"

mint_reply="$(mcp_call '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mint_webhook_url","arguments":{"label":"smoke"}}}')" ||
  fail "mint_webhook_url" "the call failed"
minted_re='"urls": ?\{"default": ?"https?://[^/"]+(/hooks/(minted\.smoke-[a-z2-7]+))"'
[[ $mint_reply =~ $minted_re ]] || fail "mint_webhook_url" "no default URL for a minted name: ${mint_reply}"
minted_path="${BASH_REMATCH[1]}"
minted="${BASH_REMATCH[2]}"
code="$(status -X POST "$INGEST$minted_path" -H 'Content-Type: application/json' -d '{"minted":true}')"
[ "$code" = 201 ] || fail "minted ingest" "POST ${minted_path} answered ${code}, want 201"
listed="$(list_events "$minted")"
grep -Eq '"minted": ?true' <<<"$listed" || fail "list_events" "the minted payload is missing: ${listed}"
pass "a minted URL accepts a POST and list_events returns it"

check_oauth_wiring "access tokens on"

docker restart "$NAME" >/dev/null
wait_healthy "restart"
listed="$(list_events smoke.test)"
grep -Eq "$stored_pattern" <<<"$listed" || fail "restart" "the event was lost across the restart"
pass "events survive a container restart"

start_s="$(date +%s)"
docker stop --time 10 "$NAME" >/dev/null
rc="$(docker inspect --format '{{.State.ExitCode}}' "$NAME")"
elapsed="$(($(date +%s) - start_s))"
[ "$rc" = 0 ] || fail "stop" "exit code ${rc}, want 0"
[ "$elapsed" -lt 10 ] || fail "stop" "docker stop took ${elapsed} s (limit 10 s)"
pass "docker stop exits 0 within 10 s"

# The edge's mode (WM-08): OAuth only, so the access token that served above is refused.
docker rm -f "$NAME" >/dev/null
start "$EDGE_NAME"
wait_healthy "edge mode"
check_oauth_wiring "edge"
code="$(curl -sS -o "$OUT" -w '%{http_code}' -X POST "$MCP/mcp" -H "Authorization: Bearer ${ACCESS}" \
  -H 'Content-Type: application/json' -H "Accept: $ACCEPT" \
  --data-binary '{"jsonrpc":"2.0","id":1,"method":"tools/list"}')"
[ "$code" = 401 ] || fail "edge mode" "an access token answered ${code}, want 401: $(cat "$OUT")"
pass "the edge's mode refuses an access token"

echo "contract-smoke: ok"

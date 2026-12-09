#!/usr/bin/env bash
# Runs the image the way the edge does and asserts the public contract end to end.
set -euo pipefail

IMAGE="${1:?usage: smoke.sh <image-ref>}"
SUFFIX="$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')"
NAME="wm-smoke-${SUFFIX}"
OAUTH_NAME="${NAME}-oauth"
OAUTH_ONLY_NAME="${NAME}-oauth-only"
CURRENT="$NAME"
VOLUME="wm-smoke-${SUFFIX}"
MCP="http://127.0.0.1:9100"
INGEST="http://127.0.0.1:9101"
KEY="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
ACCEPT='application/json, text/event-stream'
RESOURCE="https://webhooks-mcp.smoke.invalid/mcp"
META_URL="https://webhooks-mcp.smoke.invalid/.well-known/oauth-protected-resource/mcp"

cleanup() {
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  docker rm -f "$OAUTH_NAME" >/dev/null 2>&1 || true
  docker rm -f "$OAUTH_ONLY_NAME" >/dev/null 2>&1 || true
  docker volume rm "$VOLUME" >/dev/null 2>&1 || true
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  docker logs "$CURRENT" >&2 || true
  exit 1
}

wait_healthy() {
  local _
  for _ in $(seq 1 30); do
    if curl -fsS "$MCP/healthz" >/dev/null 2>&1 && curl -fsS "$INGEST/healthz" >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  fail "listeners did not become healthy within 30 s"
}

status() {
  curl -s -o /dev/null -w '%{http_code}' "$@"
}

mcp_call() {
  curl -sS -X POST "$MCP/mcp" \
    -H "Authorization: Bearer $KEY" \
    -H 'Content-Type: application/json' \
    -H "Accept: $ACCEPT" \
    -d "$1"
}

list_events() {
  mcp_call "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"list_events\",\"arguments\":{\"event_name\":\"$1\"}}}"
}

# Extra arguments (e.g. -e AUTH_MODE=...) go before the image.
start_container() {
  CURRENT="$1"
  shift
  docker run -d --name "$CURRENT" \
    --read-only --cap-drop ALL --security-opt no-new-privileges --memory 192m \
    -v "$VOLUME":/data \
    -p 127.0.0.1:9100:9100 -p 127.0.0.1:9101:9101 \
    -e INGEST_BASE_URLS='{"default":"http://127.0.0.1:9101"}' \
    "$@" "$IMAGE" >/dev/null
}

# Needs no live issuer: the protected resource metadata and the 401 challenge.
check_oauth_wiring() {
  local mode="$1" body code resp challenge
  body="$(curl -sS -w '\n%{http_code}' "$MCP/.well-known/oauth-protected-resource/mcp")"
  code="${body##*$'\n'}"
  [ "$code" = "200" ] || fail "GET protected resource metadata ($mode): expected 200, got $code"
  grep -Fq "\"resource\":\"$RESOURCE\"" <<<"$body" || fail "metadata lacks the configured resource ($mode)"
  grep -Fq '"scopes_supported":["webhooks-mcp","groups","openid","profile"]' <<<"$body" \
    || fail "metadata lacks the four advertised scopes ($mode)"
  resp="$(curl -sS -D - -o /dev/null -w '%{http_code}' -X POST "$MCP/mcp" | tr -d '\r')"
  code="${resp##*$'\n'}"
  [ "$code" = "401" ] || fail "POST /mcp without credentials ($mode): expected 401, got $code"
  challenge="$(printf '%s\n' "$resp" | sed -n 's/^[Ww][Ww][Ww]-[Aa][Uu][Tt][Hh][Ee][Nn][Tt][Ii][Cc][Aa][Tt][Ee]: //p')"
  [ "$challenge" = "Bearer resource_metadata=\"$META_URL\"" ] \
    || fail "401 lacks WWW-Authenticate with resource_metadata ($mode)"
}

docker volume create "$VOLUME" >/dev/null
start_container "$NAME" -e MCP_AUTH_KEY="$KEY"

wait_healthy

code="$(status -X POST "$MCP/mcp")"
[ "$code" = "401" ] || fail "POST /mcp without key: expected 401, got $code"

body="$(curl -sS -w '\n%{http_code}' -X POST "$INGEST/hooks" \
  -H 'Content-Type: application/json' \
  -d '{"event_name":"smoke.test","payload":{"ok":true}}')"
code="${body##*$'\n'}"
[ "$code" = "201" ] || fail "POST ingest /hooks: expected 201, got $code"
case "$body" in
  *'"duplicate":false'*) ;;
  *) fail "POST ingest /hooks: body lacks \"duplicate\":false" ;;
esac

code="$(status -X POST "$MCP/hooks" -H 'Content-Type: application/json' -d '{}')"
[ "$code" = "404" ] || fail "POST mcp /hooks: expected 404, got $code"
code="$(status -X POST "$INGEST/mcp" -H 'Content-Type: application/json' -d '{}')"
[ "$code" = "404" ] || fail "POST ingest /mcp: expected 404, got $code"

uid="$(docker exec "$NAME" id -u)"
[ "$uid" = "10001" ] || fail "container uid: expected 10001, got $uid"

init="$(mcp_call '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}')"
case "$init" in
  *'"serverInfo"'*) ;;
  *) fail "MCP initialize returned no serverInfo" ;;
esac

stored_pattern='"ok": ?true'
listed="$(list_events smoke.test)"
grep -Eq "$stored_pattern" <<<"$listed" || fail "list_events lacks the stored payload"

mint_reply="$(mcp_call '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mint_webhook_url","arguments":{"label":"smoke"}}}')" \
  || fail "mint_webhook_url call failed"
minted_re='"urls": ?\{"default": ?"https?://[^/"]+(/hooks/(minted\.smoke-[a-z2-7]+))"'
[[ $mint_reply =~ $minted_re ]] || fail "mint_webhook_url returned no default URL for a minted name"
minted_path="${BASH_REMATCH[1]}"
minted="${BASH_REMATCH[2]}"
code="$(status -X POST "$INGEST$minted_path" -H 'Content-Type: application/json' -d '{"minted":true}')"
[ "$code" = "201" ] || fail "POST ingest /hooks/{name}: expected 201, got $code"
listed="$(list_events "$minted")"
grep -Eq '"minted": ?true' <<<"$listed" || fail "list_events lacks the minted payload"

docker restart "$NAME" >/dev/null
wait_healthy
listed="$(list_events smoke.test)"
grep -Eq "$stored_pattern" <<<"$listed" || fail "event lost across container restart"

start="$(date +%s)"
rc="$(docker stop --time 10 "$NAME" >/dev/null && docker inspect --format '{{.State.ExitCode}}' "$NAME")"
elapsed="$(($(date +%s) - start))"
[ "$rc" = "0" ] || fail "docker stop: expected exit code 0, got $rc"
[ "$elapsed" -lt 10 ] || fail "docker stop took ${elapsed}s (limit 10 s)"

# OAuth wiring needs no live issuer: metadata, the 401 challenge and the static key.
start_container "$OAUTH_NAME" -e MCP_AUTH_KEY="$KEY" -e AUTH_MODE=static+oauth \
  -e OAUTH_ISSUER=https://issuer.smoke.invalid -e OAUTH_RESOURCE="$RESOURCE"
wait_healthy

check_oauth_wiring static+oauth

init="$(mcp_call '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}')"
case "$init" in
  *'"serverInfo"'*) ;;
  *) fail "static key in static+oauth: MCP initialize returned no serverInfo" ;;
esac

docker stop --time 10 "$OAUTH_NAME" >/dev/null
# The edge's mode (WM-08): oauth with no static key.
start_container "$OAUTH_ONLY_NAME" -e AUTH_MODE=oauth \
  -e OAUTH_ISSUER=https://issuer.smoke.invalid -e OAUTH_RESOURCE="$RESOURCE"
wait_healthy
check_oauth_wiring oauth

echo "smoke: ok"

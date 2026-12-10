#!/usr/bin/env bash
# The import rehearsal and rollback (runbook, Phase 3 Task 13) as CI runs them: the same commands, in the same order,
# against Docker volumes made from testdata/legacy fixtures. Needs Linux, bash, curl and a Docker daemon.
#   1. a legacy volume from the fixture, owned by 10001, cloned with SQLite's online backup as uid 10001 (the backup
#      script's method) in a one-off container of the legacy image, since CI has no sqlite3; the clone is then grown
#      with synthetic events to the legacy store's byte budget (IMPORT_SMOKE_BUDGET, default 1 GiB), schema unchanged,
#      so that step 8 measures an import of the largest store the legacy service keeps;
#   2. migrate --import-check, --import and --import-status in hardened one-off containers;
#   3. serve importing on its own, and nothing re-imported on a restart;
#   4. serve with the source gone and the marker present: ignored, ingest serves;
#   5. the refusals source_missing, source_unknown, low_disk and source_changed, each staying up on /healthz only;
#   6. --import-status on a fresh volume prints no marker and creates nothing;
#   7. the rollback's sequence raise, then the legacy image on the clone continues past the kit's sequence;
#   8. the import's peak memory (anon + swap) under 75% of 192m.
set -euo pipefail

IMAGE="${1:?usage: import-smoke.sh <api-image>}"
# The preparatory release (testdata/goldens/SOURCE): the image a rollback returns to.
LEGACY_IMAGE="${IMPORT_SMOKE_LEGACY_IMAGE:-ghcr.io/davcs86/webhooks-mcp@sha256:05b52f6dd222f1505b5c7b6e2b7393faef5a31e05d7ebefb8437ff30caeafe0d}"
FIXTURE_DIR="$(cd "$(dirname "$0")/../testdata/legacy" && pwd)"
FIXTURE="events-4e2830748efd.db"
SCHEMA="4e2830748efd6d71114439af52b52d505f20a5ddf8b572ae690519b928f02dc7"
MCP_PORT="${IMPORT_SMOKE_MCP_PORT:-19300}"
INGEST_PORT="${IMPORT_SMOKE_INGEST_PORT:-19301}"
SUFFIX="$(head -c 6 /dev/urandom | od -An -tx1 | tr -d ' \n')"
P="wm-import-smoke-${SUFFIX}"
TOKEN="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
LIMIT=$((192 * 1024 * 1024))
# The legacy store's cap (wm.MaxStoreBytes): payload bytes plus 1024 per row.
BUDGET="${IMPORT_SMOKE_BUDGET:-1073741824}"
HARDENED=(--memory 192m --cpus 1 --read-only --cap-drop ALL --security-opt no-new-privileges --user 10001:10001)
IMPORT_ENV=(-e IMPORT_FROM=/legacy -e IMPORT_FILE=events.db)
SERVE_ENV=(-e "INTERNAL_API_TOKEN=${TOKEN}" -e OIDC_ISSUER=https://sso.import-smoke.invalid
  -e MCP_OAUTH_ISSUER=https://sso.import-smoke.invalid -e MCP_OAUTH_RESOURCE=https://wm.import-smoke.invalid/mcp
  -e "INGEST_BASE_URLS={\"default\":\"http://127.0.0.1:${INGEST_PORT}\"}")
CURRENT=""
BODYFILE="$(mktemp)"

cleanup() {
  # By prefix: volume() runs in command substitutions, so no list it kept would reach this shell.
  docker ps -aq --filter "name=^${P}" | xargs -r docker rm -f >/dev/null 2>&1 || true
  docker volume ls -q --filter "name=^${P}-" | xargs -r docker volume rm >/dev/null 2>&1 || true
  rm -f "$BODYFILE"
}
trap cleanup EXIT

pass() { echo "PASS $1"; }

fail() {
  echo "FAIL $1${2:+: $2}" >&2
  [ -z "$CURRENT" ] || docker logs "$CURRENT" >&2 || true
  exit 1
}

# volume creates a volume owned by 10001 and prints its name.
volume() {
  local v="${P}-$1"
  docker volume create "$v" >/dev/null
  docker run --rm --network none --user 0 --entrypoint chown -v "$v":/v "$LEGACY_IMAGE" 10001:10001 /v
  echo "$v"
}

# py runs Python in the legacy image as 10001, without network, with the given mounts; the script is $1.
py() {
  local script="$1"
  shift
  docker run --rm --network none --user 10001:10001 --entrypoint python "$@" "$LEGACY_IMAGE" -I -c "$script"
}

# clone copies events.db from volume $1 into volume $2 with SQLite's online backup API, as uid 10001, and checks it.
clone() {
  py 'import sqlite3
s = sqlite3.connect("/src/events.db"); d = sqlite3.connect("/dst/events.db")
s.backup(d); d.close(); s.close()
assert sqlite3.connect("/dst/events.db").execute("PRAGMA integrity_check").fetchone()[0] == "ok"' \
    -v "$1":/src -v "$2":/dst
}

# kit runs the kit image's command in a hardened one-off container without network over data volume $1 and legacy
# volume $2 (read-only), and prints its stdout.
kit() {
  local data="$1" legacy="$2"
  shift 2
  docker run --rm --network none "${HARDENED[@]}" -v "$data":/data -v "$legacy":/legacy:ro "${IMPORT_ENV[@]}" \
    "$IMAGE" "$@" 2>/dev/null
}

# serve starts serve detached over data volume $1 and legacy volume $2 (read-only), extra docker arguments after.
serve() {
  local data="$1" legacy="$2"
  shift 2
  docker rm -f "${P}-serve" >/dev/null 2>&1 || true
  CURRENT="${P}-serve"
  docker run -d --name "$CURRENT" "${HARDENED[@]}" -v "$data":/data -v "$legacy":/legacy:ro "${IMPORT_ENV[@]}" \
    "${SERVE_ENV[@]}" -p "127.0.0.1:${MCP_PORT}:9100" -p "127.0.0.1:${INGEST_PORT}:9101" "$@" "$IMAGE" >/dev/null
}

# until_status waits up to ${4:-30} s for GET $1 to answer status $2, leaving the body in BODY; $3 names the step.
until_status() {
  local _ code
  for _ in $(seq 1 $((${4:-30} * 2))); do
    code="$(curl -s -o "$BODYFILE" -w '%{http_code}' "$1" 2>/dev/null)" || code=000
    if [ "$code" = "$2" ]; then
      BODY="$(cat "$BODYFILE")"
      return 0
    fi
    sleep 0.5
  done
  fail "$3" "GET $1 never answered $2 within ${4:-30} s (last ${code})"
}

log_count() { docker logs "$CURRENT" 2>&1 | grep -c "$1" || true; }

# --- 1. The legacy volume and its clone -------------------------------------------------------------------------
legacy="$(volume legacy)"
docker run --rm --network none --user 10001:10001 --entrypoint cp -v "$FIXTURE_DIR":/f:ro -v "$legacy":/v \
  "$LEGACY_IMAGE" "/f/${FIXTURE}" /v/events.db
src="$(volume clone)"
clone "$legacy" "$src"
pass "the legacy volume is cloned with SQLite's online backup as uid 10001"
# Synthetic events (never real data) up to the budget: 24 KiB JSON payloads, the fixture's column formats.
total="$(py "import datetime, json, sqlite3, uuid
c = sqlite3.connect('/v/events.db')
budget = ${BUDGET}
total = c.execute('SELECT COALESCE(SUM(payload_bytes), 0) + 1024 * COUNT(*) FROM events').fetchone()[0]
payload = json.dumps({'pad': 'x' * 24560}, separators=(',', ':'))
size = len(payload.encode()) + 1024
at = datetime.datetime(2026, 12, 9, tzinfo=datetime.timezone.utc)
while total + size <= budget:
    rows = []
    while total + size <= budget and len(rows) < 1000:
        received = (at + datetime.timedelta(microseconds=total % 86400000000)).isoformat(timespec='microseconds')
        rows.append((str(uuid.uuid4()), 'smoke.budget', payload, size - 1024, received))
        total += size
    c.executemany('INSERT INTO events (event_id, event_name, payload, payload_bytes, received_at) VALUES (?, ?, ?, ?, ?)', rows)
    c.commit()
print(total)" -v "$src":/v)"
pass "the clone is grown to ${total} of ${BUDGET} budget bytes"

# --- 2 and 8. The one-off import, its peak memory ----------------------------------------------------------------
data="$(volume data)"
out="$(kit "$data" "$src" migrate --import-check)" || fail "import-check" "exit $?"
grep -qx "source sqlite_master_sha256 ${SCHEMA}" <<<"$out" || fail "import-check" "the source is not identified: ${out}"
grep -qx "problems: 0" <<<"$out" || fail "import-check" "problems found: ${out}"
pass "migrate --import-check identifies the source with no problem"

id="$(docker run -d --network none "${HARDENED[@]}" -v "$data":/data -v "$src":/legacy:ro "${IMPORT_ENV[@]}" \
  "$IMAGE" migrate --import)"
CURRENT="$id"
pid="$(docker inspect --format '{{.State.Pid}}' "$id")"
if cg="$(sed -n 's/^0:://p' "/proc/${pid}/cgroup" 2>/dev/null)" && [ -f "/sys/fs/cgroup${cg}/memory.stat" ]; then
  stat="/sys/fs/cgroup${cg}/memory.stat" anon=anon swapfile="/sys/fs/cgroup${cg}/memory.swap.current"
else
  cg="$(sed -n 's/^[0-9]*:memory://p' "/proc/${pid}/cgroup")"
  stat="/sys/fs/cgroup/memory${cg}/memory.stat" anon=rss swapfile=""
fi
peak=0
samples=0
while [ "$(docker inspect --format '{{.State.Running}}' "$id")" = true ]; do
  a="$(awk -v k="$anon" '$1 == k { print $2 }' "$stat" 2>/dev/null || echo 0)"
  if [ -n "$swapfile" ]; then s="$(cat "$swapfile" 2>/dev/null || echo 0)"; else
    s="$(awk '$1 == "swap" { print $2 }' "$stat" 2>/dev/null || echo 0)"
  fi
  now=$((${a:-0} + ${s:-0}))
  [ "$now" -le "$peak" ] || peak="$now"
  [ "${a:-0}" = 0 ] || samples=$((samples + 1))
  sleep 0.05
done
rc="$(docker wait "$id")"
[ "$rc" = 0 ] || fail "import" "migrate --import exited ${rc}"
docker rm "$id" >/dev/null
CURRENT=""
echo "import peak memory (anon + swap): $((peak / 1024)) KiB of $((LIMIT / 1024)) KiB, ${samples} samples"
# Fail closed: an import over before the first sample measured nothing.
[ "$samples" -ge 3 ] || fail "memory" "only ${samples} samples of the import's memory; nothing was measured"
[ "$((peak * 4))" -le "$((LIMIT * 3))" ] || fail "memory" "the import peaked at ${peak} bytes, over 75% of 192m"
pass "migrate --import stays under 75% of 192m"
out="$(kit "$data" "$src" migrate --import-status)" || fail "import-status" "exit $?"
[ "$(head -n 1 <<<"$out")" = "marker present" ] || fail "import-status" "printed ${out}"
pass "migrate --import writes the marker"

# --- 3. serve imports on its own, once ---------------------------------------------------------------------------
fresh="$(volume serve)"
serve "$fresh" "$src"
until_status "http://127.0.0.1:${INGEST_PORT}/healthz" 200 "serve import" 600 # serve imports the whole budget first
[ "$(log_count '"msg":"import complete: marker written"')" = 1 ] || fail "serve import" "no line: import complete: marker written"
docker restart "$CURRENT" >/dev/null
until_status "http://127.0.0.1:${INGEST_PORT}/healthz" 200 "restart"
[ "$(log_count '"msg":"import complete: marker written"')" = 1 ] || fail "restart" "the restart imported again"
pass "serve imports once and a restart imports nothing"

# --- 4. The source gone, the marker present ----------------------------------------------------------------------
empty="$(volume empty)"
serve "$fresh" "$empty"
until_status "http://127.0.0.1:${INGEST_PORT}/healthz" 200 "source gone"
[ "$(log_count 'import source is missing; the marker is present, so it is ignored')" = 1 ] ||
  fail "source gone" "no line saying the missing source is ignored"
pass "with the marker present a missing source is ignored and ingest serves"

# --- 5. Refusals ---------------------------------------------------------------------------------------------------
refused() {
  local code="$1"
  until_status "http://127.0.0.1:${MCP_PORT}/healthz" 503 "$code"
  [ "$BODY" = "{\"status\":\"unavailable\",\"reason\":\"${code}\"}" ] || fail "$code" "/healthz answered ${BODY}"
  [ "$(docker inspect --format '{{.State.Running}}' "$CURRENT")" = true ] || fail "$code" "serve exited"
  status="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:${INGEST_PORT}/healthz" 2>/dev/null)" || true
  [ "$status" = 000 ] || fail "$code" "ingest answered ${status}"
  [ "$(log_count "\"msg\":\"import refused\".*\"reason\":\"${code}\"")" = 1 ] || fail "$code" "not one import refused line"
  pass "${code}: serve stays up on /healthz only, ingest refuses, one log line"
}
serve "$(volume missing)" "$empty"
refused source_missing

tampered="$(volume tampered)"
clone "$legacy" "$tampered"
py 'import sqlite3; sqlite3.connect("/v/events.db").execute("ALTER TABLE minted_urls ADD COLUMN x TEXT")' -v "$tampered":/v
serve "$(volume unknown)" "$tampered"
refused source_unknown

docker rm -f "${P}-serve" >/dev/null 2>&1 || true
CURRENT="${P}-serve"
docker run -d --name "$CURRENT" "${HARDENED[@]}" --tmpfs /data:size=16m,uid=10001,gid=10001,mode=0700 \
  -v "$src":/legacy:ro "${IMPORT_ENV[@]}" "${SERVE_ENV[@]}" \
  -p "127.0.0.1:${MCP_PORT}:9100" -p "127.0.0.1:${INGEST_PORT}:9101" "$IMAGE" >/dev/null
refused low_disk

changed="$(volume changed)"
clone "$legacy" "$changed"
py 'import sqlite3
c = sqlite3.connect("/v/events.db")
c.execute("INSERT INTO minted_urls VALUES (?, ?, ?, ?)", ("minted.changed-abcdefghijkl", "changed",
          "2026-12-09T00:00:00.000000+00:00", "2026-12-16T00:00:00.000000+00:00"))
c.commit()' -v "$changed":/v
serve "$data" "$changed"
refused source_changed
docker rm -f "$CURRENT" >/dev/null
CURRENT=""

# --- 6. --import-status on a fresh volume --------------------------------------------------------------------------
blank="$(volume blank)"
out="$(kit "$blank" "$empty" migrate --import-status)" || fail "import-status" "exit $?"
[ "$(head -n 1 <<<"$out")" = "no marker" ] || fail "import-status" "printed ${out} on a fresh volume"
left="$(docker run --rm --network none --user 10001:10001 --entrypoint ls -v "$blank":/v "$LEGACY_IMAGE" -A /v)"
[ -z "$left" ] || fail "import-status" "it created ${left}"
pass "migrate --import-status on a fresh volume prints no marker and creates nothing"

# --- 7. Rollback: the sequence raise -------------------------------------------------------------------------------
k="$(py 'import sqlite3
c = sqlite3.connect("file:/data/webhooks-mcp.db?mode=ro", uri=True)
print(c.execute("SELECT seq FROM sqlite_sequence WHERE name = ?", ("events",)).fetchone()[0])' -v "$data":/data)"
[[ $k =~ ^[0-9]+$ ]] || fail "rollback" "the kit's sequence is ${k}"
back="$(volume rollback)"
clone "$legacy" "$back"
# The runbook's raise (§9 step 7): at least K + 1000, inserting the row if it is absent, then read back.
raised="$(py "import sqlite3
c = sqlite3.connect('/v/events.db', isolation_level=None)
c.executescript(\"\"\"BEGIN IMMEDIATE;
UPDATE sqlite_sequence SET seq = MAX(seq, ${k} + 1000) WHERE name = 'events';
INSERT INTO sqlite_sequence (name, seq) SELECT 'events', ${k} + 1000
  WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'events');
COMMIT;\"\"\")
print(c.execute(\"SELECT seq FROM sqlite_sequence WHERE name = 'events'\").fetchone()[0])" -v "$back":/v)"
[ "$raised" -ge $((k + 1000)) ] || fail "rollback" "the raised sequence reads ${raised}, under ${k} + 1000"
CURRENT="${P}-legacy"
docker run -d --name "$CURRENT" "${HARDENED[@]}" -v "$back":/data -e MCP_AUTH_KEY="$TOKEN" \
  -e "INGEST_BASE_URLS={\"default\":\"http://127.0.0.1:${INGEST_PORT}\"}" \
  -p "127.0.0.1:${MCP_PORT}:9100" -p "127.0.0.1:${INGEST_PORT}:9101" "$LEGACY_IMAGE" >/dev/null
until_status "http://127.0.0.1:${INGEST_PORT}/healthz" 200 "rollback"
code="$(curl -s -o /dev/null -w '%{http_code}' -X POST "http://127.0.0.1:${INGEST_PORT}/hooks" \
  -H 'Content-Type: application/json' -d '{"event_name":"rollback.check","payload":{"ok":true}}')"
[ "$code" = 201 ] || fail "rollback" "the legacy ingest answered ${code}"
docker stop --time 10 "$CURRENT" >/dev/null
seq="$(py 'import sqlite3
c = sqlite3.connect("/v/events.db")
print(c.execute("SELECT seq FROM events WHERE event_name = ?", ("rollback.check",)).fetchone()[0])' -v "$back":/v)"
[ "$seq" -gt "$k" ] || fail "rollback" "the legacy image stored seq ${seq}, not past the kit's ${k}"
CURRENT=""
pass "after the sequence raise the legacy image continues at seq ${seq}, past the kit's ${k}"

echo "import-smoke: ok"

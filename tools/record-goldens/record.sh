#!/usr/bin/env bash
# Records the goldens and the legacy fixture from one webhooks-mcp image, named by digest (README.md).
# Hand-run, needing Docker, openssl, python3 (3.13) and network access to PyPI; CI never runs it.
# usage: record.sh [--self-test] <image>@sha256:<digest>
set -euo pipefail

self_test=false
if [ "${1:-}" = "--self-test" ]; then
  self_test=true
  shift
fi
image="${1:?usage: record.sh [--self-test] <image>@sha256:<digest>}"
[[ $image == *@sha256:* ]] || { echo "record.sh: name the image by digest" >&2; exit 2; }

here=$(cd "$(dirname "$0")" && pwd)
testdata=$(cd "$here/../.." && pwd)/testdata
# A fixed subnet keeps the peer address (the gateway) the same in every run; the issuer listens on it.
prefix=10.213.77
issuer=https://auth.example:8443
resource=https://wm.example/mcp
bases='{"default":"https://hooks.example/","staging":"http://hooks.staging.example:9101"}'
run_id=wm-goldens-$$
work=$(mktemp -d)
issuer_pid=

cleanup() {
  [ -z "$issuer_pid" ] || kill "$issuer_pid" 2>/dev/null || true
  docker rm -f "$run_id-main" "$run_id-full" "$run_id-down" >/dev/null 2>&1 || true
  docker volume rm "$run_id" >/dev/null 2>&1 || true
  docker network rm "$run_id" >/dev/null 2>&1 || true
}
trap 'cleanup; rm -rf "$work"' EXIT

python3 -m venv "$work/venv"
"$work/venv/bin/pip" install --quiet --require-hashes --no-deps -r "$here/requirements.txt"
docker pull --quiet "$image" >/dev/null
revision=$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")
mapfile -t versions < <(docker run --rm --entrypoint python "$image" -I -c \
  'from mcp_types.version import HANDSHAKE_PROTOCOL_VERSIONS as H, MODERN_PROTOCOL_VERSIONS as M
print(" ".join((*H, *M))); print(" ".join(M))')

# A throwaway CA and issuer certificate; the image trusts the CA through SSL_CERT_FILE.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=golden-ca -keyout "$work/ca.key" \
  -out "$work/ca.pem" -addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign 2>/dev/null
openssl req -newkey rsa:2048 -nodes -subj /CN=auth.example -keyout "$work/issuer.key" \
  -out "$work/issuer.csr" 2>/dev/null
printf 'subjectAltName=DNS:auth.example\nextendedKeyUsage=serverAuth\n' >"$work/issuer.ext"
openssl x509 -req -in "$work/issuer.csr" -CA "$work/ca.pem" -CAkey "$work/ca.key" -CAcreateserial -days 1 \
  -extfile "$work/issuer.ext" -out "$work/issuer.pem" 2>/dev/null
chmod 0644 "$work/ca.pem"

# record_once <dir>: one recording into <dir>/goldens and <dir>/legacy, on fresh containers and a fresh key.
record_once() {
  local dir="$1" common
  docker network create --subnet "$prefix.0/24" "$run_id" >/dev/null
  docker volume create "$run_id" >/dev/null
  rm -f "$work/tokens.json"
  python3 -I "$here/issuer.py" "$prefix.1" 8443 "$issuer" "$resource" "$work/issuer.pem" "$work/issuer.key" \
    "$work/tokens.json" &
  issuer_pid=$!
  common=(--network "$run_id" --read-only --cap-drop ALL --security-opt no-new-privileges --memory 192m
    -v "$work/ca.pem:/etc/golden-ca.pem:ro" -e SSL_CERT_FILE=/etc/golden-ca.pem -e AUTH_MODE=oauth
    -e OAUTH_ISSUER="$issuer" -e OAUTH_RESOURCE="$resource" -e INGEST_BASE_URLS="$bases")
  docker run -d --name "$run_id-main" --ip "$prefix.10" --add-host "auth.example:$prefix.1" \
    -v "$run_id:/data" "${common[@]}" "$image" >/dev/null
  docker run -d --name "$run_id-full" --ip "$prefix.11" --add-host "auth.example:$prefix.1" \
    --tmpfs /data:size=1m,uid=10001,gid=10001,mode=0700 "${common[@]}" "$image" >/dev/null
  # Nothing listens on the issuer port inside this container: every JWKS fetch fails.
  docker run -d --name "$run_id-down" --ip "$prefix.12" --add-host "auth.example:127.0.0.1" \
    --tmpfs /data:uid=10001,gid=10001,mode=0700 "${common[@]}" "$image" >/dev/null
  mkdir -p "$dir/goldens" "$dir/legacy"
  "$work/venv/bin/python" -I "$here/record.py" --goldens "$dir/goldens" --legacy "$dir/legacy" --work "$work" \
    --tokens "$work/tokens.json" --image "$image" --revision "$revision" \
    --versions "${versions[0]}" --modern "${versions[1]}" \
    --main "$run_id-main" --main-ip "$prefix.10" --full "$run_id-full" --full-ip "$prefix.11" \
    --down "$run_id-down" --down-ip "$prefix.12"
  kill "$issuer_pid"
  wait "$issuer_pid" 2>/dev/null || true
  issuer_pid=
  cleanup
}

if $self_test; then
  record_once "$work/a"
  record_once "$work/b"
  diff -r "$work/a/goldens" "$work/b/goldens"
  diff <(ls "$work/a/legacy") <(ls "$work/b/legacy")
  echo "self-test: two recordings match"
else
  rm -rf "$testdata/goldens"
  record_once "$testdata"
fi

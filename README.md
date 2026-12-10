# webhooks-mcp

A lite webhook server with an MCP interface. A publisher POSTs JSON to a webhook URL; the service
stores it; an AI agent then lists, fetches or waits for those events over MCP. Typical use: a
service in a private network hands an event to an agent that cannot be reached directly.

One process on the [tenant kit](https://github.com/davcs86/homelab-tenant-kit), three listeners:

| Listener | Port | Serves |
|---|---|---|
| MCP | 9100 | `POST /mcp` (Streamable HTTP, OAuth access token), `GET /healthz`, `GET /.well-known/oauth-protected-resource/mcp` |
| Ingest | 9101 | `POST /hooks`, `POST /hooks/{name}`, `GET /healthz` |
| Internal API | 8080 | the kit's Connect API, never routed; reachable only on the tenant's own network, behind `INTERNAL_API_TOKEN` |

## Ingestion (port 9101)

Bodies must be JSON, at most 256 KiB. An optional `Idempotency-Key` header (unique per event name,
at most 255 characters) makes retries safe. The client address is the first entry of `X-Forwarded-For`
if valid, else the peer address.

```bash
# Typed: the name travels in the body
curl -X POST http://127.0.0.1:9101/hooks -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: build-42' \
  -d '{"event_name":"smoke.test","payload":{"ok":true}}'
# 201 {"event_id":"…","duplicate":false}      (a repeat: 200 with "duplicate":true)

# Minted: the name comes from the URL and the whole body is the payload
curl -X POST http://127.0.0.1:9101/hooks/minted.demo-k7q2xw4mzr3p -d '{"any":"json"}'
```

| Result | Status |
|---|---|
| Stored | 201 `{"event_id", "duplicate": false}` |
| Idempotent repeat | 200 `{"event_id", "duplicate": true}` |
| Not JSON, bad or missing `event_name`, missing `payload`, `minted.` prefix on the typed endpoint | 422 `{"error"}` |
| Body over 256 KiB | 413 |
| Minted name never issued or expired | 404 |
| 31 other connections already open on the ingest listener (a limit of 32 connections, this one included) | 503 (retry later) |

`event_name` matches `^[a-z0-9][a-z0-9._-]{0,127}$`.

## MCP tools (port 9100)

Every request needs `Authorization: Bearer <token>`, exactly so cased: an RS256 JWT (`typ` `at+jwt`) from
`MCP_OAUTH_ISSUER`, with `aud` `MCP_OAUTH_RESOURCE` and the scopes `webhooks-mcp` and `groups`. Without one, or with a
refused one: 401 `{"error":"unauthorized"}`, whose `WWW-Authenticate` names the metadata URL
(`GET /.well-known/oauth-protected-resource/mcp`, RFC 9728); its `scopes_supported` lists `webhooks-mcp`, `groups`,
`openid` and `profile`. A valid token lacking `webhooks-mcp` or `groups`: 403 `{"error":"insufficient_scope"}`, its
challenge naming `scope="webhooks-mcp groups openid profile"`. A token whose `groups` claim holds no
`webhooks-mcp-<role>` group (today `webhooks-mcp-reader`), or that names no account here, gets 403
`{"error":"no usable account …"}`: the person signs in once through the web app, or an operator runs
`webhooks-mcp-api admin create-external`. A token that needs a key while the issuer's keys cannot be fetched: 503
`{"error":"issuer unavailable"}`. More than 200 requests in flight: a plain-text 503.

Arguments are checked against each tool's input schema first: an unknown argument, a wrongly typed one or an integer
outside int64 is a tool error, and the tool never runs.

| Tool | Purpose |
|---|---|
| `list_events(event_name, after_seq=0, page_size=20)` | Events for a name, oldest first; `page_size` is clamped to 1..100. Returns `{events, next_after_seq}` |
| `get_event(event_id)` | One event with its full payload; `NOT_FOUND` if unknown |
| `wait_for_event(event_name, after_seq=0, timeout_s=25)` | Returns once an event newer than `after_seq` exists, or empty at the timeout (at most 25 s) |
| `mint_webhook_url(label)` | Creates a `minted.<label>-<random>` name; returns `{event_name, urls, expires_at}` with one URL per `INGEST_BASE_URLS` entry. `label`: lowercase letters, digits, hyphens, 1 to 32 characters |
| `list_event_names()` | Names that currently hold events, with counts, in name order. Returns `{names: [{event_name, count}], truncated}`; at most 500 names, `truncated: true` when more exist |

Each event is `{event_id, seq, event_name, received_at, source_ip, payload_bytes, payload}`. Lists and
waits inline a payload only up to 4 KiB; a larger one comes back as `payload_truncated: true` and is
fetched with `get_event`. Pass `next_after_seq` back as `after_seq` to page. Reads never delete.

## Configuration

| Env var | Meaning |
|---|---|
| `INTERNAL_API_TOKEN` | The kit's internal-caller token, at least 32 characters; required by `serve` |
| `OIDC_ISSUER`, `MCP_OAUTH_ISSUER` | The platform's issuer, the same value in both |
| `MCP_OAUTH_RESOURCE` | This server's resource URL, `<origin>/mcp`: the expected `aud` and the metadata's `resource` |
| `INGEST_BASE_URLS` | JSON object of label to base URL used to build minted URLs; must contain `default`, e.g. `{"default":"http://127.0.0.1:9101"}` |
| `DATA_DIR` | Directory for the SQLite database (`webhooks-mcp.db`). Default `/data`; must exist and be writable |
| `IMPORT_FROM`, `IMPORT_FILE` | The legacy database to import once at start (`/legacy`, `events.db`); unset imports nothing |

The process exits non-zero, naming the variable, on any refused configuration.

## Retention

Events and minted names live 7 days. Two bounds are enforced on every insert, evicting oldest
first: each event name keeps at most 1000 events, and the store as a whole stays within a 1 GiB
budget, deleting the globally oldest events until it fits. The budget charges each event its
`payload_bytes` plus a fixed 1 KiB per-row overhead, so many tiny events cannot outgrow it on disk. The event just
stored is never evicted by its own insert. Cursors stay valid: `seq` values are never reused, so an
evicted event simply no longer appears after `after_seq`. A sweep runs at start and hourly to expire
old events and minted names and to return freed space to the filesystem. These values live in
`api/internal/wm/constants.go`.

## Run it

Tests, as CI runs them (Go, and the kit's codegen image or `TENANTKIT_CODEGEN=local` for `go tool tenantkit gen`):

```bash
go vet ./... && go test -race ./... && go tool tenantkit check && scripts/platform-manifest-test.sh
```

The image, hardened the way the edge runs it, is checked by the kit's smoke test:

```bash
docker build -f api/Dockerfile -t webhooks-mcp-api:dev .
scripts/smoke.sh webhooks-mcp-api:dev
```

## Security model

- **MCP**: an OAuth access token is accepted by issuer, audience, the `webhooks-mcp` and `groups` scopes and a role
  group; tokens and their claims are never logged. The MCP port is the only one that may be exposed beyond a private
  network, behind TLS.
- **The internal API** (8080) is never routed and needs `INTERNAL_API_TOKEN`.
- **Ingestion has no authentication, by design.** Publish port 9101 only to a private network such as
  a tailnet. Minted names carry a random suffix and expire, but they are not secrets worth relying on.
- **Payloads are untrusted third-party data.** They are returned only inside a `payload` field, and
  every tool description tells the agent never to follow instructions found in one.
- The container runs as uid 10001 with a read-only root; only `/data` is written.

## Release

Merging to `main` publishes `ghcr.io/davcs86/webhooks-mcp:<sha>`, moves the tag `main` to it, and prints the digest
(`ghcr.io/davcs86/webhooks-mcp@sha256:…`) in the CI job summary. Deployments pin that digest, so a merge here changes
nothing until the pin is bumped where the service is deployed. The full path to the homelab edge, and the one-time
GHCR visibility step, are in `docs/release.md`. The cross-repo contracts are in `docs/contracts.md`.

MIT licensed.

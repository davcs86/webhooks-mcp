# record-goldens

Records what the preparatory image answers (spec 6.4, "Golden files decide") and the database its code writes.
The rewrite tests against these: Task 10 replays the goldens and Task 11 imports the fixture. The recorder is
hand-run only: CI never runs it, and nothing here is in the image (`.dockerignore`).

```bash
tools/record-goldens/record.sh ghcr.io/davcs86/webhooks-mcp@sha256:<digest>              # rewrites testdata/goldens
tools/record-goldens/record.sh --self-test ghcr.io/davcs86/webhooks-mcp@sha256:<digest>  # records twice, diffs
```

It needs Docker, `openssl`, Python 3.13 and PyPI access for `requirements.txt`, which pins `httpx` with hashes. The
image must be named by digest. It writes:
- `testdata/goldens/` (with `SOURCE`: the digest and the image's revision label);
- `testdata/legacy/events-<hash12>.db`.

`testdata/legacy/schema-history.md` explains the fixture names.

## What runs

Nothing real is used. Every run makes these throwaway pieces, and none of them is written to `testdata/`:
- a CA, the issuer's TLS key and the RSA signing key;
- the tokens.

The corpus is synthetic.

- A Docker network on the fixed subnet `10.213.77.0/24`. A fixed subnet keeps the peer address the same in every
  run: the gateway, `10.213.77.1`, is the `source_ip` fallback.
- `issuer.py`, a host process on the gateway at `https://auth.example:8443`:
  - discovery and JWKS over HTTPS;
  - the image's containers resolve `auth.example` there through `--add-host`.

  As a host process it needs no base image, so Docker Hub's rate limit cannot stop a run.
- Three containers of the image, each `--read-only --cap-drop ALL --security-opt no-new-privileges --memory 192m`,
  with:
  - `AUTH_MODE=oauth`;
  - `OAUTH_RESOURCE=https://wm.example/mcp`;
  - `INGEST_BASE_URLS={"default":"https://hooks.example/","staging":"http://hooks.staging.example:9101"}`;
  - the CA mounted read-only and named by `SSL_CERT_FILE`.

  | Container | Address | `/data` | Used for |
  |---|---|---|---|
  | main | `.10` | a volume | everything else; its `events.db` becomes the fixture |
  | full | `.11` | a 1 MiB tmpfs, filled after start | `call_unexpected_error` |
  | down | `.12` | a tmpfs | `refused_down`: `auth.example` resolves to `127.0.0.1`, where nothing listens |
- `record.py` sends every request. It then:
  1. stops main (a clean stop checkpoints the WAL);
  2. copies `events.db` out with `docker cp`;
  3. adds the stored rows to the ingest goldens;
  4. normalises the goldens;
  5. writes the goldens and the fixture.

  It refuses to write a golden that holds a UUID, an unnormalised timestamp or any minted token.

**CA trust (OQ-16).** The image's HTTP client honours `SSL_CERT_FILE`. `httpx2` calls `httpcore2.default_ssl_context`,
which loads that file. So every token case is recorded from the image itself, and the process fallback is not used.
`record.py` stops if the first `initialize` is not 200.

**Unexpected error.** The plan asks for a read-only volume after start, so that a write fails. The kernel refuses to
remount `/data` read-only while SQLite holds `events.db` open for writing (`mount point is busy`, tried with `nsenter`
on a tmpfs). So the full container's tmpfs is filled after start instead, and `mint_webhook_url`'s insert fails.
The SDK masks the exception, so the answer does not depend on how the write fails:
`Error executing tool mint_webhook_url`.

## Golden format

`<protocol-version>/` and `http/` use the kit's format (`go/mcp/testdata/compat`), with these additions:
- `request.auth` names a kind (table below), never a token;
- recorded response headers are the kit's, plus `allow` and `location`;
- `request.held_connections` is the number of idle connections held open while the request is sent;
- `request.raw: true` means the request went over a plain socket, because h11 will not send it (a header value
  ending in whitespace, a non-digit `Content-Length`). On the wire h11 strips such whitespace before the app sees
  it.

`ingest/` adds:
- request headers as `[name, value]` pairs, in order: duplicates matter, and values are latin-1;
- `body`, or `body_base64` for bodies that are not UTF-8;
- `chunked: true` when the body was sent chunked, in 64 KiB chunks;
- `stored`: the row's `payload`, `payload_bytes`, `source_ip` and `idempotency_key`, read from the volume after the
  run, or `null`.

| Auth kind | Sent |
|---|---|
| `none`, `basic`, `invalid`, `empty_bearer`, `double_space`, `two_words`, `non_ascii` | the literal in `record.py#LITERAL_AUTH` |
| `ok` | a token with `scp` `webhooks-mcp groups openid profile` and `groups` `webhooks-mcp webhooks-mcp-reader` |
| `lowercase`, `repeated` | the ok token after `bearer `; the ok token in two `Authorization` headers |
| `down` | the ok token, to the down container |
| `noscope`, `no_groups_scope`, `no_openid`, `no_profile` | the ok token with `scp` lacking the named scopes |
| `scope_string`, `no_reader_group`, `no_groups_claim` | `scope` as a string instead of `scp`; `groups` without the reader group; no `groups` |
| `wrong_audience`, `expired`, `unknown_kid` | another `aud`; `exp` an hour ago; a `kid` not in the JWKS |

`issuer.py#KINDS` holds the claims. Every token is RS256 with `typ` `at+jwt`, `iss` and `aud` as configured, and
`sub` `golden`.

Some cases need more than their request:
- `call_unexpected_error` runs against a volume that cannot be written;
- `refused_down` runs against an issuer that cannot be reached;
- `connection_cap` and `connections_<n>_open` hold `held_connections` connections open while sending.

The MCP calls read events seq 1 to 3, which the ingest goldens `typed_object_xff`, `typed_large_payload` and
`typed_array_payload` store first.

## Normalisation

Only values that differ by nature between runs are replaced, everywhere in a golden, by rule:

| Value | Becomes |
|---|---|
| an event's `event_id` (uuid4) | `{{event_id:<seq>}}` |
| an event's `received_at` | `{{received_at:<seq>}}` |
| a minted name `minted.<label>-<12 of a-z2-7>` | `minted.<label>-{{suffix}}` |
| a minted URL's `expires_at` | `{{expires_at}}` |
| the `Allow` header | its methods sorted. Starlette builds it from a set, so the order differs per process |

`Date`, `Server`, `Content-Length` and `Host` are not recorded (plan Assumption 4). The peer address `10.213.77.1`
and the main container's address `10.213.77.10` (in `trailing_slash`'s `Location`) are fixed by the subnet.

`--self-test` records twice, on fresh containers and keys, and runs `diff -r` on the two `goldens/` trees. It passes
only if they are identical. The fixture's bytes differ between runs, because they hold the raw ids, timestamps and
minted suffixes. Its name, from the schema hash, must match.

## Measured, not assumed (OQ-5)

- **Nesting depth.** Found by bisection. Probes share one Idempotency-Key, so only one probe row is stored per
  endpoint.
  - `/hooks/{name}` stores a payload nested 9,994 deep and refuses 9,995 with 422.
  - `/hooks` stores a payload nested 9,993 deep inside its envelope (9,994 for the body) and refuses one level more.
  - Both refuse at the same body depth.
- **Integer digits.** 4,300 digits are stored; 4,301 give 422.
- **Content-Length.** A non-digit `Content-Length` gets h11's 400 `Invalid HTTP request received.`, with a
  close-delimited body.
- **Connection limits.** uvicorn's `limit_concurrency` counts open connections, the request's own included.
  - Ingest (32) answers a request 201 with 30 other connections open, and 503 with 31.
  - MCP (200) answers 503 with 199 open.

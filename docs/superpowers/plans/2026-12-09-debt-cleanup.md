# Debt cleanup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the debt-radar findings the spec selects (JWKS diagnosability and narrowing, OAuth smoke, one inline threshold, four structural fixes) with a test each, changing nothing a client, publisher or the edge can observe.

**Architecture:** Seven surgical tasks on the existing modules. A neutral `clock.py` frees the auth modules from `store`; `jwks.py` wraps every fetch failure in `_FetchFailed(cause)` and logs the cause; `Event` carries a `truncated` flag set from the SQL `CASE` result; `build_mcp_app` picks its auth path once; `main.run` folds a startup-sweep `sqlite3.Error` into `StoreOpenError`; a consumer test pins `constants.py`; `smoke.sh` gains the minted route and a `static+oauth` run.

**Tech Stack:** Python 3.13, Starlette, `mcp` SDK, PyJWT, httpx2, SQLite, pytest (+ pytest-asyncio auto mode), bash + curl + docker for smoke.

**Spec:** `docs/superpowers/specs/2026-12-09-debt-cleanup-design.md`

## Global Constraints

- No contract change (`docs/contracts.md` C1–C9): no new tool, error code, env var, port, path or status code. No schema change (WM-02); `Minted.label` stays.
- Duplicate `Authorization` header rule stays: last header wins in static mode, 401 in the OAuth modes.
- Out of scope: waiters wake-up redesign, `NOT_FOUND` echo, `httpx2` redirect defaults, list-minted tool, mint cap, `seq` in ingest response, `/mcp` GET/DELETE.
- CLAUDE.md rule 2: no literal TTL, cap or limit outside `src/webhooks_mcp/constants.py`. Rule 5: never log a URL, token, key or payload text. Rule 6: comments state constraints only, at most 2 lines.
- WM-04: caps are read from `webhooks_mcp.constants` at call time; tests monkeypatch the name in the consuming module.
- WM-01..WM-09 and the CLAUDE.md "Invariants an edit can silently break" hold; `store.py` reads time only through `self._clock`.
- Existing tests for contract behaviour pass without edits to their expected values. Do not edit any existing test.
- Do not edit `CLAUDE.md`, `docs/contracts.md` values, or the constitution's rule text.
- Every task ends green on: `uv run pytest -W error`, `uv run ruff check .`, `uv run ruff format --check .`.
- Commit messages end with the two trailer lines the controller supplies; no model identifiers.

## Review Focus

1. A JWKS fetch exception whose `str()` contains the issuer URL (every `httpx2` transport error does): the warning must carry only the class name, never the URL. Pinned in Task 2 (`test_fetch_failure_log_names_no_url`).
2. A client disconnect (task cancellation) during a JWKS fetch: `CancelledError` must propagate, not become `_FetchFailed`, a warning or a 503. Pinned in Task 2 (`test_cancelled_fetch_is_not_a_failed_fetch`).
3. A payload exactly at the inline threshold is inlined; one byte over is flagged; a stored JSON `null` is never flagged. Pinned in Task 3 (`test_payload_truncated_follows_the_threshold_the_store_used`, `test_store_marks_rows_it_did_not_inline`).
4. Two `Authorization` headers in static mode after the `build_mcp_app` restructure: still last-wins. Pinned in Task 4 (`test_static_mode_duplicate_authorization_last_wins`).
5. A startup sweep failing with `sqlite3.Error`: exit 2 with one `error:` stderr line, no traceback. Pinned in Task 5 (`test_cli_exits_2_when_the_startup_sweep_fails`).

---

### Task 1: Neutral clock module

**Files:**
- Create: `src/webhooks_mcp/clock.py`
- Modify: `src/webhooks_mcp/store.py:60-61` (remove `utcnow` definition, import it from `clock`), `src/webhooks_mcp/jwks.py:17`, `src/webhooks_mcp/token_verifier.py:11`
- Test: `tests/test_token_verifier.py`

**Interfaces:**
- Produces: `webhooks_mcp.clock.utcnow() -> datetime` (aware, UTC). `store.py` imports it for `EventStore`'s default `clock`.

- [ ] **Step 1: Write the failing test** (append to `tests/test_token_verifier.py`)

```python
def test_auth_modules_do_not_import_the_store():
    code = (
        "import sys, webhooks_mcp.jwks, webhooks_mcp.token_verifier; "
        "sys.exit('webhooks_mcp.store' in sys.modules)"
    )
    assert subprocess.run([sys.executable, "-c", code]).returncode == 0
```

- [ ] **Step 2: Run it and see it fail**

Run: `uv run pytest -W error tests/test_token_verifier.py::test_auth_modules_do_not_import_the_store -v`
Expected: FAIL (returncode 1).

- [ ] **Step 3: Implement** — `clock.py` holds `utcnow` (body moved verbatim from `store.py`); `store.py`, `jwks.py`, `token_verifier.py` import `utcnow` from `webhooks_mcp.clock`. No other change to `store.py`.

- [ ] **Step 4: Run the full suite and linters** — `uv run pytest -W error`, `uv run ruff check .`, `uv run ruff format --check .`. Expected: all pass (baseline 299 passed, 2 skipped, plus the new test).

- [ ] **Step 5: Commit** — `refactor: move utcnow to a neutral clock module`

---

### Task 2: JWKS fetch failures are wrapped and logged

**Files:**
- Modify: `src/webhooks_mcp/jwks.py`
- Test: `tests/test_jwks.py`, `tests/test_mcp_auth.py` (new tests only)

**Interfaces:**
- Consumes: Task 1's `webhooks_mcp.clock.utcnow`.
- Produces: `class _FetchFailed(Exception)` with `__init__(self, cause: str)` and attribute `cause: str`. `JwksCache._fetch()` raises only `_FetchFailed` for any `Exception` raised inside it (a `_FetchFailed` passes through with its own cause; any other `Exception` becomes `_FetchFailed(type(exc).__name__)`; `BaseException` such as `CancelledError` is not caught). `JwksCache.key()` catches only `_FetchFailed`. Logger: `logging.getLogger(__name__)` (`"webhooks_mcp.jwks"`).

Fixed causes at the existing `raise _FetchFailed` sites (exact strings):
- `_get_json` non-200 → `"http_status"`; body over `JWKS_MAX_RESPONSE_BYTES` → `"too_large"`
- discovery not a dict → `"bad_discovery"`; `issuer` mismatch → `"issuer_mismatch"`; `jwks_uri` not a str → `"bad_discovery"`
- `jwks_uri` not https or other origin → `"jwks_uri_origin"`
- JWKS doc not a dict → `"bad_jwks"`; no usable keys → `"no_keys"`

Log line, once per failed attempt (the 60 s floor already rate-limits it), at WARNING: `log.warning("jwks fetch failed: cause=%s", exc.cause)`. Never `str(exc)`, never a URL.

- [ ] **Step 1: Write the failing tests** (append to `tests/test_jwks.py`; add `import logging`, `import jwt`)

```python
JWKS_LOGGER = "webhooks_mcp.jwks"

def _jwks_lines(caplog) -> list[str]:
    return [r.getMessage() for r in caplog.records if r.name == JWKS_LOGGER]

@pytest.mark.parametrize(
    ("break_issuer", "cause"),
    [
        (lambda i: setattr(i, "down", True), "ConnectError"),
        (lambda i: i.override.update({DISCOVERY: httpx2.Response(500)}), "http_status"),
        (lambda i: i.discovery.update(issuer=ISSUER + "/"), "issuer_mismatch"),
        (lambda i: i.discovery.update(jwks_uri="https://other.example/jwks"), "jwks_uri_origin"),
        (lambda i: i.override.update({DISCOVERY: httpx2.Response(200, content=b"{x")}), "JSONDecodeError"),
        (lambda i: i.override.update({"/jwks": httpx2.Response(200, json={"keys": []})}), "no_keys"),
    ],
)
async def test_failed_fetch_logs_one_enumerated_cause(jwks_cache, issuer, caplog, break_issuer, cause):
    caplog.set_level(logging.WARNING, logger=JWKS_LOGGER)
    break_issuer(issuer)
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    with pytest.raises(IssuerUnavailable):  # within the refetch floor: no attempt, no line
        await jwks_cache.key("k1")
    assert _jwks_lines(caplog) == [f"jwks fetch failed: cause={cause}"]

async def test_fetch_timeout_logs_its_class(jwks_cache, issuer, caplog, monkeypatch):
    # JWKS_FETCH_TIMEOUT_SECONDS patched to 0.05, issuer.delay = 1
    ...  # expect ["jwks fetch failed: cause=TimeoutError"]

async def test_fetch_failure_log_names_no_url(jwks_cache, issuer, caplog, monkeypatch):
    # monkeypatch jwt.PyJWKSet.from_dict to raise RuntimeError(f"cannot load {ISSUER}/jwks")
    ...  # pytest.raises(IssuerUnavailable); lines == ["jwks fetch failed: cause=RuntimeError"];
    # "auth.example" not in caplog.text (an unexpected library error is wrapped, and its text is never logged)

async def test_cancelled_fetch_is_not_a_failed_fetch(jwks_cache, issuer, caplog):
    # issuer.gate = asyncio.Event(); task = create_task(jwks_cache.key("k1")); sleep(0.01); task.cancel()
    ...  # pytest.raises(asyncio.CancelledError): await task; _jwks_lines(caplog) == []
```

And in `tests/test_mcp_auth.py` (C1 at the HTTP layer):

```python
async def test_unexpected_library_error_in_fetch_is_503(oauth_http, issuer, monkeypatch):
    # monkeypatch jwt.PyJWKSet.from_dict to raise RuntimeError("boom")
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert (r.status_code, r.json()) == (503, {"error": "issuer unavailable"})
```

The `...` bodies follow the comment beside them; assertions are as stated.

- [ ] **Step 2: Run them and see them fail**

Run: `uv run pytest -W error tests/test_jwks.py tests/test_mcp_auth.py -v -k "cause or log or unexpected or cancelled"`
Expected: FAIL — no log lines; the `RuntimeError` cases raise `RuntimeError` / return 500.

- [ ] **Step 3: Implement** per the Interfaces block. Split the current `_fetch` body into a private helper and make `_fetch` the wrapper, or wrap in place — either way the `except` order is `_FetchFailed` (re-raise) then `Exception` (wrap with the class name, `from None`). `key()`'s `except` becomes `except _FetchFailed as exc:` plus the log line; the rest of `key()` is unchanged.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass, every existing `test_jwks.py` / `test_mcp_auth.py` test unchanged and green.

- [ ] **Step 5: Commit** — `fix(jwks): wrap fetch failures and log their cause`

---

### Task 3: One inline-payload threshold

**Files:**
- Modify: `src/webhooks_mcp/store.py` (`Event`, `_event`), `src/webhooks_mcp/mcp_app.py` (`_event`, `_page`, `get_event`)
- Test: `tests/test_mcp_app.py` (new tests only)

**Interfaces:**
- Produces: `Event.truncated: bool = False`, a new last field of the frozen dataclass. `store._event(row)` sets it to `True` exactly when the raw `payload` column value is SQL `NULL`, which only the `_INLINE_COLUMNS` `CASE` can produce (the column is `NOT NULL`); a stored JSON `null` reads as text `"null"`, so it stays `False`. `mcp_app._event(e: Event) -> dict[str, Any]` (the `inline_only` keyword is removed) emits `payload_truncated: True` and no `payload` when `e.truncated`, else `payload`. The threshold appears once per call: `list_events` / `wait_for_event` pass `INLINE_PAYLOAD_BYTES` to the store and nothing in `mcp_app` compares against it again.

- [ ] **Step 1: Write the failing tests** (append to `tests/test_mcp_app.py`)

```python
async def test_store_marks_rows_it_did_not_inline(store):
    await store.insert("a.b", '{"s":1}', None, None)
    await store.insert("a.b", '"' + "x" * 20 + '"', None, None)
    await store.insert("a.b", "null", None, None)
    small, large, null = await store.list("a.b", 0, 10, inline_max_bytes=7)
    assert (small.truncated, large.truncated, null.truncated) == (False, True, False)
    assert (large.payload, null.payload) == (None, None)
    assert not any(e.truncated for e in await store.list("a.b", 0, 10))
    assert (await store.get(large.event_id)).truncated is False

async def test_payload_truncated_follows_the_threshold_the_store_used(store, monkeypatch):
    monkeypatch.setattr("webhooks_mcp.mcp_app.INLINE_PAYLOAD_BYTES", 9)
    await store.insert("a.b", '"1234567"', None, None)   # 9 bytes: inlined
    await store.insert("a.b", '"12345678"', None, None)  # 10 bytes: flagged
    for r in (await list_events(store, "a.b"), await wait_for_event(store, "a.b", timeout_s=0)):
        at, over = r["events"]
        assert at["payload"] == "1234567" and "payload_truncated" not in at
        assert over["payload_truncated"] is True and "payload" not in over
```

- [ ] **Step 2: Run them and see the first fail**

Run: `uv run pytest -W error tests/test_mcp_app.py -v -k "did_not_inline or threshold_the_store"`
Expected: `test_store_marks_rows_it_did_not_inline` FAILS (`Event` has no `truncated`); the second may already pass (it is the regression guard).

- [ ] **Step 3: Implement** per the Interfaces block. The two `Event(...)` constructions in `insert` keep the default.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass, including the existing `test_stored_null_payload_is_returned_not_truncated` and `test_get_event_returns_full_large_payload` (its exact key set must not gain `truncated`).

- [ ] **Step 5: Commit** — `refactor: derive payload_truncated from the store's inline result`

---

### Task 4: `build_mcp_app` picks its auth path once

**Files:**
- Modify: `src/webhooks_mcp/mcp_app.py:184-276`
- Test: `tests/test_mcp_auth.py` (new tests only)

**Interfaces:**
- Produces: inside `build_mcp_app`, exactly one `mode in OAUTH_MODES` test. That branch binds `meta`, the metadata routes, the default verifier and an OAuth refusal function; the `else` branch binds the static refusal. `McpEndpoint.__call__` calls the one selected refusal and does not test the mode. Behaviour is byte-identical: static mode compares `dict(scope["headers"]).get(b"authorization", b"")` with `hmac.compare_digest`, answers 401 `{"error": "unauthorized"}` with `WWW-Authenticate: Bearer`, and logs nothing; OAuth modes keep every status, body, challenge and the log line `"mcp auth refused: mode=%s reason=%s"`.

- [ ] **Step 1: Write the tests** (append to `tests/test_mcp_auth.py`; add `import inspect`, and import `build_mcp_app` is already there)

```python
def test_build_mcp_app_tests_the_auth_mode_once():
    assert inspect.getsource(build_mcp_app).count("in OAUTH_MODES") == 1

async def test_static_mode_duplicate_authorization_last_wins(mcp_http):
    good, bad = ("Authorization", f"Bearer {KEY}"), ("Authorization", "Bearer nope")
    ok = await mcp_http.post("/mcp", json=INIT, headers=[*MCP_HEADERS.items(), bad, good])
    refused = await mcp_http.post("/mcp", json=INIT, headers=[*MCP_HEADERS.items(), good, bad])
    assert (ok.status_code, refused.status_code) == (200, 401)
    assert refused.headers["www-authenticate"] == "Bearer"
```

- [ ] **Step 2: Run them.** Expected: the source pin FAILS (count is 2); the last-wins test PASSES (it pins current behaviour before the change).

- [ ] **Step 3: Implement** per the Interfaces block.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass; `tests/test_mcp_auth.py` and `tests/test_mcp_app.py` existing tests unchanged.

- [ ] **Step 5: Commit** — `refactor(mcp_app): choose the auth path in one branch`

---

### Task 5: Startup sweep failure exits cleanly

**Files:**
- Modify: `src/webhooks_mcp/main.py:119-120`
- Test: `tests/test_main.py` (new tests only)

**Interfaces:**
- Produces: in `run`, a `sqlite3.Error` from the startup `await store.sweep()` is re-raised as `StoreOpenError(f"DATA_DIR {settings.data_dir} is not usable: {exc}")` `from None`, inside the existing `try`, so the `finally` still closes the store. The periodic `_sweep_forever` is unchanged. `cli()` already maps `StoreOpenError` to `error: …` on stderr and exit 2.

- [ ] **Step 1: Write the failing tests** (append to `tests/test_main.py`; add `import sqlite3`, import `cli` from `webhooks_mcp.main`)

```python
async def _full_disk(self):
    raise sqlite3.OperationalError("database or disk is full")

async def test_run_reports_a_failed_startup_sweep_as_store_error(settings, ports, monkeypatch):
    monkeypatch.setattr("webhooks_mcp.store.EventStore.sweep", _full_disk)
    with pytest.raises(StoreOpenError, match="DATA_DIR"):
        await run(settings, mcp_port=ports[0], ingest_port=ports[1], host="127.0.0.1")

def test_cli_exits_2_when_the_startup_sweep_fails(tmp_path, monkeypatch, capsys):
    for k, v in {**GOOD, "DATA_DIR": str(tmp_path)}.items():
        monkeypatch.setenv(k, v)
    monkeypatch.delenv("AUTH_MODE", raising=False)
    monkeypatch.setattr("webhooks_mcp.store.EventStore.sweep", _full_disk)
    monkeypatch.setattr("webhooks_mcp.main._setup_logging", lambda: None)
    with pytest.raises(SystemExit) as exit_:
        cli()
    err = capsys.readouterr().err.strip().splitlines()
    assert exit_.value.code == 2 and len(err) == 1 and err[0].startswith("error: DATA_DIR")
```

- [ ] **Step 2: Run them and see them fail**

Run: `uv run pytest -W error tests/test_main.py -v -k "startup_sweep"`
Expected: FAIL — `OperationalError` escapes.

- [ ] **Step 3: Implement** per the Interfaces block.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass, including `test_sweep_runs_at_start_and_periodically`.

- [ ] **Step 5: Commit** — `fix(main): exit 2 cleanly when the startup sweep fails`

---

### Task 6: Every constant has a consumer; findings log count corrected

**Files:**
- Create: `tests/test_constants.py`
- Modify: `docs/context-constitution-findings.md:22`

**Interfaces:**
- Consumes: the final `src/webhooks_mcp/constants.py` (no task above adds a constant).

- [ ] **Step 1: Write the test**

```python
def test_every_constant_has_a_consumer():
    # ast-parse constants.py; names = top-level Assign targets that are UPPER_CASE
    # sources = text of every src/webhooks_mcp/*.py except constants.py
    # assert unused == [] where unused = names with no r"\bNAME\b" match in sources
    # assert len(names) == 29
```

Paths resolve from `Path(__file__).resolve().parents[1] / "src" / "webhooks_mcp"`.

- [ ] **Step 2: Run it.** Expected: PASS (it pins the measured state: 29 constants, each consumed). If it fails, stop and report the unused name — do not delete a constant.

- [ ] **Step 3: Edit the findings log line 22** to: `_None._ All 29 constants in \`constants.py\` and all six documented env vars have a consumer (re-counted 2026-12-09; pinned by \`tests/test_constants.py\`).` The six are `AUTH_MODE`, `MCP_AUTH_KEY`, `OAUTH_ISSUER`, `OAUTH_RESOURCE`, `INGEST_BASE_URLS`, `DATA_DIR` (README Configuration table; each read in `config.py#Settings.from_env`). Touch no other line.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass.

- [ ] **Step 5: Commit** — `docs(findings): correct the constant count and pin it with a test`

---

### Task 7: Smoke covers the minted route and `static+oauth`

**Files:**
- Modify: `scripts/smoke.sh`

**Interfaces:**
- Consumes: the image's existing contract (C1, C2, C4). No code change.
- Produces, in the existing static run, after the `list_events` check and before the restart:
  - `mint_webhook_url` with `{"label":"smoke"}` via `mcp_call`; extract the name with `grep -Eo '"event_name": ?"minted\.smoke-[a-z2-7]+"'` and strip to the bare name; fail if empty.
  - `POST $INGEST/hooks/<name>` with body `{"minted":true}` → 201.
  - `list_events` for `<name>` (generalise the helper to take the event name) contains `"minted": ?true`.
- Produces, after the static run's `docker stop` check, a second container `${NAME}-oauth` on the same volume and ports with `-e AUTH_MODE=static+oauth -e OAUTH_ISSUER=https://issuer.smoke.invalid -e OAUTH_RESOURCE=https://webhooks-mcp.smoke.invalid/mcp` plus the same `MCP_AUTH_KEY`, `INGEST_BASE_URLS` and hardening flags. Reuse one `start_container <name> [extra docker args…]` helper for both runs; `cleanup` and `fail` cover both containers (`fail` dumps the logs of whichever is current). Checks:
  - `GET $MCP/.well-known/oauth-protected-resource/mcp` → 200, body contains `"resource": ?"https://webhooks-mcp.smoke.invalid/mcp"`.
  - `POST $MCP/mcp` with no credentials → 401 and a header line matching `^www-authenticate: Bearer resource_metadata="https://webhooks-mcp.smoke.invalid/.well-known/oauth-protected-resource/mcp"` (case-insensitive name, `curl -sS -D - -o /dev/null`).
  - `initialize` with the static key returns `"serverInfo"`.
  - Stop the container (`docker rm -f` via cleanup is enough). The final line stays `smoke: ok`.

- [ ] **Step 1: Edit `scripts/smoke.sh`** per the Interfaces block. Keep `set -euo pipefail`; comments at most 2 lines.

- [ ] **Step 2: Syntax check** — `bash -n scripts/smoke.sh`. Expected: no output, exit 0.

- [ ] **Step 3: Run smoke** — `docker build -t webhooks-mcp:dev . && scripts/smoke.sh webhooks-mcp:dev`. Expected: `smoke: ok`. If the Docker daemon is unavailable, rehearse instead: start `uv run python -m webhooks_mcp.main` locally (scratch `DATA_DIR`, same env as each container run, ports 9100/9101), run the new curl checks verbatim against it for each mode, and record both outputs; say plainly that the image-level smoke did not run.

- [ ] **Step 4: Run the full suite and linters.** Expected: all pass.

- [ ] **Step 5: Commit** — `test(smoke): cover the minted route and static+oauth mode`

---

## Release note (for the final report)

Image content changes: `src/webhooks_mcp/` (Tasks 1–5). `scripts/smoke.sh`, tests and docs are not in the image (`.dockerignore` admits only `pyproject.toml`, `uv.lock`, `README.md`, `LICENSE`, `src/`). No doc that `README.md`, `docs/contracts.md` or `docs/release.md` describes changes behaviour. The edge still needs the bump PR merged and a deploy (`docs/release.md`).

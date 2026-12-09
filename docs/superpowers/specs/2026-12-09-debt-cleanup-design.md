# Debt cleanup — design

> Status: approved for execution. The owner asked for this spec to run in parallel with the other two repos.
> The scope is the controller's ruling. · 2026-12-09
> Source: `docs/repo-surveyor/debt-radar-findings.md` (survey at `cd98307`).

## Intent

The owner wants a cleaner codebase, ready for new work. This spec fixes the debt-radar findings that can be
fixed without changing a contract (`docs/contracts.md` C1–C9) or the stored schema. Each fix comes with a
test, so the next feature (for example the "list minted URLs" tool the feature-gap report proposes) starts
from a clean base.

**Success:** every finding under Goals is closed and has a test that would catch its return. Nothing a
client, publisher or the edge can observe has changed.

## Goals

1. **JWKS fetch failures are diagnosable** (`src/webhooks_mcp/jwks.py:60-71`).
   - The swallowed `except (…): pass` logs one warning line on each failed refetch. The line carries an
     enumerated cause: the exception class name, or a fixed reason for `_FetchFailed`. It never carries a
     URL, a token or a key (CLAUDE.md rule 5).
   - The 60 s refetch floor already rate-limits it.
2. **Narrow fetch-failure handling** (`jwks.py:62-70`).
   - `_fetch` wraps its own expected failures (HTTP, timeout, invalid URL, decode, JWT, recursion) in
     `_FetchFailed`, carrying the cause class. `key()` catches only `_FetchFailed`.
   - A test shows that an unexpected library exception raised inside the fetch still maps to the contracted
     503 (C1), not a 500. If narrowing would turn any such case into a 500, keep that case inside the
     wrapper.
3. **Smoke covers the OAuth wiring** (`scripts/smoke.sh:54-60`). A second container run in
   `AUTH_MODE=static+oauth` checks three things, with no live issuer needed:
   - `GET /.well-known/oauth-protected-resource/mcp` answers 200 with the configured resource.
   - A request with no credentials gets 401 with `WWW-Authenticate: Bearer resource_metadata="…"`.
   - The static key still works.

   The existing static-mode run also exercises `POST /hooks/{name}`: mint, post, then read.
4. **Inline-payload threshold in one place.** `store.py:31-34` (the SQL `CASE`) and `mcp_app.py:53` (the
   Python flag) must agree.
   - `payload_truncated` derives from the value the store actually used, so the two cannot diverge.
   - A test proves an over-threshold payload always comes back with `payload_truncated: true` and no
     `payload`.
   - WM-04 is respected: caps are read at call time.
5. **Small structural fixes:**
   - **The auth modules no longer import their clock from `store`.** `jwks.py:17` and
     `token_verifier.py:11` read `utcnow` from `store`; move it to a neutral module. `store.py` keeps
     reading time only through `self._clock`.
   - **`build_mcp_app` no longer depends on two `mode in OAUTH_MODES` checks agreeing**
     (`mcp_app.py:184-276`). `oauth_refusal` must not read a name bound only inside one branch (`meta`).
     The C1 behaviour stays byte-identical, and the existing auth tests pass unchanged.
   - **Startup `store.sweep()` failure exits cleanly** (`main.py:120`). A `sqlite3.Error` there takes the
     same clean `error:` / exit 2 path as `StoreOpenError`.
   - **Doc drift.** `docs/context-constitution-findings.md:22` says "19 constants", and 29 is the measured
     count. Correct the count, and make sure every constant added since the OAuth work has a consumer. This
     edits the findings log, not the constitution's rules.

## Non-goals

- **No contract change.** No new tool, no new error code, no new env var, port, path or status code. That
  excludes:
  - the "list minted URLs" tool
  - a mint cap
  - adding `seq` to the ingest response
  - documenting or narrowing `/mcp` GET/DELETE
- **No schema change** (WM-02). `Minted.label` stays: the planned list-minted tool will read it.
- **The duplicate `Authorization` header rule stays as it is** (last header wins in static mode, rejected in
  OAuth mode). It is a C1 question for the owner.
- **The waiters wake-up redesign** (`store.py:231-235,282-286`) is out of scope. It touches WM-01 locking
  and is already an open question in the findings log, so it gets its own design if pursued.
- **The `NOT_FOUND` echo and `httpx2` redirect defaults** stay out until confirmed. They are listed under
  Needs confirmation in the report.

## Anti-goals

- Any change a client, the edge or the xstockstrat publisher can observe.
- Logging a URL, a token, a key or payload text.
- Weakening a WM-* invariant (`docs/context-constitution.md`) or the CLAUDE.md "invariants an edit can
  silently break".

## Constraints

- **CLAUDE.md rules 1–6:** constants only in `constants.py`, `NOTICE` on tools, the bearer key never
  logged, comments at most 2 lines.
- **WM-01 to WM-09.**
- **Teardown.** If behaviour that `README.md` / `docs/contracts.md` / `docs/release.md` describe changes,
  update that doc. None is expected.
- **The image changes** (`src/`, `scripts/`). The edge needs the bump PR merged and a deploy
  (`docs/release.md`).

## Left to the builder

- The neutral module's name for `utcnow`.
- The log line's exact wording within rule 5.
- How smoke reuses its helpers for the second run.
- The task order, with the test suite green after every task.

## Verification

1. `uv lock --check`, `uv run pytest -W error`, `uv run ruff check .`, and `uv run ruff format --check .` all
   pass.
2. `docker build -t webhooks-mcp:dev .` succeeds, and `scripts/smoke.sh webhooks-mcp:dev` passes including
   the new OAuth-mode run. If Docker is unavailable, the PR says so and CI's `image` job stands in for it.
3. The existing tests for contract behaviour pass without edits to their expected values.

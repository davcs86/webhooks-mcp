# Debt cleanup review-fix round Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close review-1's FIX items F1–F6 on the merged debt cleanup (#24) without any change that a client, publisher or the edge can observe.

**Architecture:** Five small tasks and one verification task, all on the existing files. There are two one-line source edits: `jwks.py` splits one log cause, and `main.py` rewords one startup error. Two test files get stronger, and `scripts/smoke.sh` gets the three smoke fixes. Every code fix has a negative check: an edit that must turn a test or smoke red.

**Tech Stack:** Python 3.13, pytest (pytest-asyncio auto mode), `ast`, httpx2 `MockTransport`, bash + curl + docker for smoke.

**Spec:** `docs/superpowers/specs/2026-12-09-debt-cleanup-design.md` (the debt-cleanup design). **Authority for this round:** the triage `/tmp/claude-0/s/572822288849/scratchpad/review/wm/triage-1.md` of review `/tmp/claude-0/s/572822288849/scratchpad/review/wm/review-1.md` (independent review of `f876181..eb7b2b0`). Implement exactly its FIX items, which are restated below because the scratchpad is not durable. Implement nothing from its ACCEPT/DEFER list (M2 catch-all 503, M4 httpx2 URL logging, M9 `insert()` Event payload). Base: branch `ccr-e44f237b-t1bku0`, HEAD `eb7b2b0` (= `main` after #24).

| Item | Finding | Fix (triage) | Task |
|---|---|---|---|
| F1 | M1 | `tests/test_constants.py` stops pinning a literal `29`. It reads the count stated in `docs/context-constitution-findings.md` and asserts that it equals the number of constants actually defined. Count only real definitions and usages (`ast`), not comments or docstrings. | 1 |
| F2 | M3 | Add log tests for `too_large`, `bad_discovery` and `bad_jwks`, each asserting the cause and that no URL or exception text appears. Split `bad_discovery` (jwks.py:102,107) into two causes, each with a test. Adding values is allowed; renaming existing ones is not. | 2 |
| F3 | M8 | A startup-sweep SQLite failure gets its own message naming the sweep, not "DATA_DIR … not usable". Keep exit 2 and the one-line `error:` format, with no secret. Update the pinning test. | 3 |
| F4 | M5 | `smoke.sh:113`: capture the curl output into a variable before grepping, as line 117 does. | 4 |
| F5 | M6 | `smoke.sh:139`: match the header name case-insensitively and the challenge value exactly. | 4 |
| F6 | M7 | The minted-URL POST uses the path from the URL `mint_webhook_url` returned. Add a smoke run in `AUTH_MODE=oauth` with no static key, checking metadata 200 and an unauthenticated 401 with `WWW-Authenticate`. Reuse the start/stop/cleanup helpers. A failure leaves no containers or volumes. | 5 |

## Global Constraints

- **No contract change** (`docs/contracts.md` C1–C9): no port, path, env var name, response code, tool name or wire field changes. No schema change (WM-02). No new runtime dependency (`pyproject.toml` and `uv.lock` stay untouched).
- **CLAUDE.md rules.**
  - Rule 2: no literal cap outside `src/webhooks_mcp/constants.py`. The new cause string is an enumerated reason, not a limit.
  - Rule 5: the log line and the error string carry no URL, token, key or payload text.
  - Rule 6: comments state constraints only, at most 2 lines.
  - WM-01..WM-09 and the CLAUDE.md "Invariants an edit can silently break" hold.
- **Existing JWKS causes keep their spelling:** `http_status`, `too_large`, `bad_discovery`, `issuer_mismatch`, `jwks_uri_origin`, `bad_jwks`, `no_keys`. There is one new value, `bad_jwks_uri`.
- **Tests and docs.**
  - Edit existing tests only where a task names them: `tests/test_constants.py`, `tests/test_jwks.py#test_failed_fetch_logs_one_enumerated_cause`, and the two `startup_sweep` tests in `tests/test_main.py`.
  - Contract tests keep their expected values.
  - No doc edit. Nothing that `README.md`, `docs/contracts.md` or `docs/release.md` describes changes, and the findings log line already states 29, which F1 now reads.
- **Every task ends green on** `uv run pytest -W error`, `uv run ruff check .` and `uv run ruff format --check .`. Baseline at `eb7b2b0` is `317 passed, 2 skipped`, `All checks passed!` and `26 files already formatted`.
- **Negative checks are temporary edits.** Revert each one and confirm `git status --short` shows only the task's intended files before committing.
- **Commits** are local only: never push. Every commit message ends with the two trailer lines the controller supplies, and carries no other model identifier.
- **Image build in this sandbox.** The committed `Dockerfile` fails TLS through the agent proxy in the builder stage (`pip install uv`). Build from a scratch copy that adds only the proxy CA to the builder stage. The runtime stage stays byte-identical. CI's `image` job checks the committed Dockerfile unmodified. This recipe was validated in this session:

```bash
P=/tmp/claude-0/s/572822288849/scratchpad/wm-image   # any scratch dir outside the repo
mkdir -p "$P/ca" && cp /root/.ccr/ca-bundle.crt "$P/ca/"
sed -e 's|^    PIP_DISABLE_PIP_VERSION_CHECK=1$|    PIP_DISABLE_PIP_VERSION_CHECK=1 \\\n    PIP_CERT=/tmp/ca.crt \\\n    SSL_CERT_FILE=/tmp/ca.crt|' \
    -e 's|^RUN pip install uv|COPY --from=ca ca-bundle.crt /tmp/ca.crt\nRUN pip install uv|' \
    Dockerfile > "$P/Dockerfile.local"
diff Dockerfile "$P/Dockerfile.local"
docker build -t webhooks-mcp:dev -f "$P/Dockerfile.local" --build-context ca="$P/ca" \
  --network host --build-arg HTTPS_PROXY="$HTTPS_PROXY" --build-arg https_proxy="$HTTPS_PROXY" .
```

Expected `diff` output (nothing else):

```
8c8,11
<     PIP_DISABLE_PIP_VERSION_CHECK=1
---
>     PIP_DISABLE_PIP_VERSION_CHECK=1 \
>     PIP_CERT=/tmp/ca.crt \
>     SSL_CERT_FILE=/tmp/ca.crt
> COPY --from=ca ca-bundle.crt /tmp/ca.crt
```

## Rulings

Each judgment call is recorded here instead of asked.

1. **Split cause name.**
   - Ruling: the second `bad_discovery` (jwks.py:107, `jwks_uri` missing or not a string) becomes `bad_jwks_uri`. The non-object discovery document (jwks.py:102) keeps `bad_discovery`.
   - Why: the triage forbids renaming an existing value, and "bad discovery" names the non-object document. The review's suggested `no_jwks_uri` would misname a present but non-string value.
   - Cost if wrong: an operator filter keyed on `bad_discovery` stops matching a missing `jwks_uri`. The fix is a one-word rename.
2. **What counts as a consumer.**
   - Ruling: a consumer is an `ast.Name` in Load context in another `src/webhooks_mcp/*.py` module. An `import` line alone and `constants.X` attribute access do not count.
   - Why: every current consumer imports the name and uses it bare, and an import alone is not a use (ruff F401 would flag it).
   - Cost if wrong: a future `constants.X`-style consumer reads as unused and the test fails loudly until it also counts `ast.Attribute`.
3. **Constant count only.**
   - Ruling: F1 checks only the constant count ("All N constants in `constants.py`"), not "six documented env vars".
   - Why: triage F1 names only the constant count.
   - Cost if wrong: the env-var count can still drift unnoticed (review M1 side note).
4. **Sweep error wording.**
   - Ruling: F3 keeps the `StoreOpenError` class and the message becomes `startup sweep failed: <sqlite message>`, without the `DATA_DIR` path.
   - Why: `cli()` already maps that class to `error:` and exit 2. Renaming the class is outside F3, and the path is not needed to name the sweep.
   - Cost if wrong: wording only.
5. **F4 and F5 in one task, and how F5 compares.**
   - Ruling: F4 and F5 share Task 4. F5 extracts the `WWW-Authenticate` value with `sed -n`, matching the header name case-insensitively, then compares the value with `[ = ]`, not the review's `grep -Fxq` sketch.
   - Why: `sed -n` reads all of its input, so it cannot hit the F4 SIGPIPE hazard. The exact compare also rejects a duplicated challenge.
   - Cost if wrong: a server that puts other than exactly one space after the colon would fail smoke. Uvicorn emits exactly one.
6. **Shared OAuth checks and the static key.**
   - Ruling: F6 moves the metadata and 401 checks into `check_oauth_wiring <mode>`, used by both OAuth runs. It also moves `-e MCP_AUTH_KEY="$KEY"` out of `start_container` into its two static-key callers.
   - Why: config refuses `MCP_AUTH_KEY` when `AUTH_MODE=oauth` (C4), and the triage says to reuse the helpers.
   - Cost if wrong: the diff is slightly larger than copy-pasting the checks.
7. **Which part of the minted URL is checked.**
   - Ruling: F6 takes the POST path from `structuredContent.urls.default` with a bash regex that requires `/hooks/minted.smoke-<base32>`. It ignores the URL's origin, which is the smoke's own `INGEST_BASE_URLS` value.
   - Why: the triage says "the path taken from the URL", and `tests/test_mcp_app.py:98` already pins the full `urls` map.
   - Cost if wrong: a wrong origin in the image's reply would pass smoke. The unit test still catches it.
8. **Port handover before the oauth run.**
   - Ruling: before the oauth run, the `static+oauth` container is stopped with `docker stop --time 10`, and the oauth run reuses the same volume.
   - Why: the runs share host ports 9100/9101, and the `static+oauth` run already follows the static run the same way.
   - Cost if wrong: none observable.
9. **Local image build.**
   - Ruling: images are built here with the scratch Dockerfile recipe above.
   - Why: the committed Dockerfile fails TLS through the sandbox proxy.
   - Cost if wrong: the committed Dockerfile's build is unverified locally. CI's `image` job builds it as-is.

## Review Focus

1. **A constant mentioned only in a comment or docstring.** It must read as unused, and the old regex check treated it as a consumer. Pinned in Task 1, Step 3a.
2. **A malformed `jwks_uri` that is itself URL-bearing** (a list holding the issuer URL). The log line must carry the cause only, never the URL, and never `exc_info`. Pinned in Task 2, case `bad_jwks_uri` (list value) and the two added asserts.
3. **A startup sweep failing on a non-storage SQLite error.** stderr must get exactly one line, naming the sweep and carrying no path or secret. Pinned in Task 3 (`err == [...]` equality).
4. **A `WWW-Authenticate` challenge whose scheme or URL changed letter case.** Smoke must fail, while a header name in any letter case passes. Pinned in Task 4, Step 3.
5. **A smoke failure during the third (oauth) run.** No `wm-smoke-*` container or volume may remain. Pinned in Task 5, Step 4b (leftover counts after a forced failure).

---

### Task 1: The constant-count guard reads the findings log (F1)

**Files:**
- Modify (rewrite): `tests/test_constants.py`
- Read only: `docs/context-constitution-findings.md:22` (`All 29 constants in \`constants.py\` …`), `src/webhooks_mcp/constants.py`

**Interfaces:**
- Produces: in `tests/test_constants.py`:
  - `_constants() -> list[str]`: upper-case `ast.Name` targets of top-level `ast.Assign` **and** `ast.AnnAssign` in `constants.py`.
  - `_loaded_names() -> set[str]`: every `ast.Name` with `ast.Load` ctx in `src/webhooks_mcp/*.py` except `constants.py`.

- [ ] **Step 1: Replace `tests/test_constants.py` with**

```python
import ast
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SRC = ROOT / "src" / "webhooks_mcp"
FINDINGS = ROOT / "docs" / "context-constitution-findings.md"


def _constants() -> list[str]:
    names = []
    for node in ast.parse((SRC / "constants.py").read_text()).body:
        if isinstance(node, ast.Assign):
            targets = node.targets
        elif isinstance(node, ast.AnnAssign):
            targets = [node.target]
        else:
            continue
        names += [t.id for t in targets if isinstance(t, ast.Name) and t.id.isupper()]
    return names


def _loaded_names() -> set[str]:
    return {
        node.id
        for path in SRC.glob("*.py")
        if path.name != "constants.py"
        for node in ast.walk(ast.parse(path.read_text()))
        if isinstance(node, ast.Name) and isinstance(node.ctx, ast.Load)
    }


def test_every_constant_has_a_consumer():
    used = _loaded_names()
    assert [n for n in _constants() if n not in used] == []


def test_findings_log_states_the_constant_count():
    stated = re.findall(r"All (\d+) constants in `constants\.py`", FINDINGS.read_text())
    assert stated == [str(len(_constants()))]
```

- [ ] **Step 2: Run it**

Run: `uv run pytest -W error tests/test_constants.py -v`
Expected: `2 passed`. The doc states 29 and 29 constants are defined.

- [ ] **Step 3: Negative checks.** Revert each edit before the next one.
  - **a. Mention-only consumer.** Append `ONLY_IN_A_COMMENT = 1` to `src/webhooks_mcp/constants.py`, and add `# ONLY_IN_A_COMMENT` as line 1 of `src/webhooks_mcp/store.py`. Expected: `test_every_constant_has_a_consumer` FAILS with `assert ['ONLY_IN_A_COMMENT'] == []`. The count test fails too (`['29'] == ['30']`). The old `\bNAME\b` regex would have passed the consumer check.
  - **b. Annotated constant.** Append `ANNOTATED_CAP: int = 1` to `constants.py`. Expected: FAIL `assert ['ANNOTATED_CAP'] == []`. The old version skipped `AnnAssign`.
  - **c. Doc drift.** Change `All 29 constants` to `All 30 constants` in `docs/context-constitution-findings.md`. Expected: `test_findings_log_states_the_constant_count` FAILS `assert ['30'] == ['29']`.
  - After reverting all three, `git status --short` shows only `M tests/test_constants.py`.

- [ ] **Step 4: Full suite and linters.** Run `uv run pytest -W error`, `uv run ruff check .` and `uv run ruff format --check .`. Expected: `318 passed, 2 skipped`, `All checks passed!` and `26 files already formatted`.

- [ ] **Step 5: Commit** `tests/test_constants.py` with the message `test(constants): read the constant count from the findings log` (plus trailers).

---

### Task 2: Every JWKS failure cause has a log test; `bad_discovery` is split (F2)

**Files:**
- Modify: `src/webhooks_mcp/jwks.py:107` (only that line)
- Test: `tests/test_jwks.py#test_failed_fetch_logs_one_enumerated_cause` (parametrize list plus two asserts)

**Interfaces:**
- Produces: `_fetch_keys` raises `_FetchFailed("bad_jwks_uri")` when `discovery.get("jwks_uri")` is not a `str`, which covers both missing and non-string. Line 102 (`discovery` not a dict) still raises `_FetchFailed("bad_discovery")`. No other line of `jwks.py` changes.

- [ ] **Step 1: Extend the test.** In `tests/test_jwks.py`, append these five cases to the `("break_issuer", "cause")` list, after the `PyJWKSetError` case. `JWKS_MAX_RESPONSE_BYTES` and `ISSUER` are already imported.

```python
        (
            lambda i: i.override.update(
                {DISCOVERY: httpx2.Response(200, content=b" " * (JWKS_MAX_RESPONSE_BYTES + 1))}
            ),
            "too_large",
        ),
        (
            lambda i: i.override.update(
                {DISCOVERY: httpx2.Response(200, json=["not", "an", "obj"])}
            ),
            "bad_discovery",
        ),
        (lambda i: i.discovery.pop("jwks_uri"), "bad_jwks_uri"),
        (lambda i: i.discovery.update(jwks_uri=[ISSUER + "/jwks"]), "bad_jwks_uri"),
        (
            lambda i: i.override.update({"/jwks": httpx2.Response(200, json=["not", "an", "obj"])}),
            "bad_jwks",
        ),
```

Then add these two lines after the existing final `assert` of `test_failed_fetch_logs_one_enumerated_cause`. They apply to all twelve cases.

```python
    assert not any("auth.example" in line or "://" in line for line in _jwks_lines(caplog))
    assert all(r.exc_info is None for r in caplog.records if r.name == JWKS_LOGGER)
```

Run `uv run ruff format tests/test_jwks.py` so that the layout matches the formatter.

- [ ] **Step 2: Run and see the split cases fail**

Run: `uv run pytest -W error tests/test_jwks.py -q`
Expected: `2 failed, 39 passed`. Both `[<lambda>-bad_jwks_uri0]` and `[<lambda>-bad_jwks_uri1]` fail with `'jwks fetch failed: cause=bad_discovery' != 'jwks fetch failed: cause=bad_jwks_uri'`. The `too_large`, `bad_discovery` and `bad_jwks` cases already pass: they pin values that are untested today.

- [ ] **Step 3: Implement.** At `src/webhooks_mcp/jwks.py:107`, change `raise _FetchFailed("bad_discovery")` to `raise _FetchFailed("bad_jwks_uri")`.

- [ ] **Step 4: Run.** Run `uv run pytest -W error tests/test_jwks.py -q`. Expected: `41 passed`.

- [ ] **Step 5: Negative checks.** Revert each edit before the next one.
  - **a. Traceback attached.** In `key()`, change the log call to `log.warning("jwks fetch failed: cause=%s", exc.cause, exc_info=True)`. Expected: `12 failed, 29 passed`. Every case fails the `exc_info is None` assert.
  - **b. Renamed value.** Change `"too_large"` to `"oversize"` in `_get_json`. Expected: `1 failed, 40 passed`.
  - **c. Merged causes.** Revert Step 3. This reproduces Step 2: `2 failed, 39 passed`.
  - After reverting, `git status --short` shows only `M src/webhooks_mcp/jwks.py` and `M tests/test_jwks.py`.

- [ ] **Step 6: Full suite and linters.** Expected: `323 passed, 2 skipped`, `All checks passed!` and `26 files already formatted`.

- [ ] **Step 7: Commit** `src/webhooks_mcp/jwks.py` and `tests/test_jwks.py` with the message `fix(jwks): give a missing jwks_uri its own cause and test every cause's log line` (plus trailers).

---

### Task 3: A failed startup sweep names the sweep (F3)

**Files:**
- Modify: `src/webhooks_mcp/main.py:123` (only that line)
- Test: `tests/test_main.py#test_run_reports_a_failed_startup_sweep_as_store_error` and `#test_cli_exits_2_when_the_startup_sweep_fails`

**Interfaces:**
- Produces: in `run`, the startup `sqlite3.Error` is re-raised as `StoreOpenError(f"startup sweep failed: {exc}") from None`, in the same place. The `store.open()` path at line 111 keeps `DATA_DIR {…} is not usable: {exc}`, so `test_run_refuses_to_start_when_store_cannot_open` is unchanged. `cli()` is unchanged: it prints one `error: …` line and exits 2.

- [ ] **Step 1: Update the two tests.**
  - In `test_run_reports_a_failed_startup_sweep_as_store_error`, change `match="DATA_DIR"` to `match="^startup sweep failed: database or disk is full$"`.
  - In `test_cli_exits_2_when_the_startup_sweep_fails`, replace the last line with:

```python
    assert exit_.value.code == 2
    assert err == ["error: startup sweep failed: database or disk is full"]
```

- [ ] **Step 2: Run and see them fail**

Run: `uv run pytest -W error tests/test_main.py -q -k startup_sweep`
Expected: `2 failed`. The actual text is `DATA_DIR /tmp/pytest-of-…/… is not usable: database or disk is full`. This red run is the negative check, because restoring the old message makes both tests fail.

- [ ] **Step 3: Implement.** At `src/webhooks_mcp/main.py:123`, change the message to `f"startup sweep failed: {exc}"`. Keep `StoreOpenError` and `from None`.

- [ ] **Step 4: Run.** Run `uv run pytest -W error tests/test_main.py -q`. Expected: `15 passed, 1 skipped`.

- [ ] **Step 5: Full suite and linters.** Expected: `323 passed, 2 skipped`, `All checks passed!` and `26 files already formatted`.

- [ ] **Step 6: Commit** `src/webhooks_mcp/main.py` and `tests/test_main.py` with the message `fix(main): name the startup sweep in its exit-2 error` (plus trailers).

---

### Task 4: Smoke assertions that cannot misfire (F4, F5)

**Files:**
- Modify: `scripts/smoke.sh:113` (F4) and `scripts/smoke.sh:139-140` (F5)

**Interfaces:**
- Consumes: the image built from HEAD after Task 3 (`webhooks-mcp:dev`, using the recipe in Global Constraints).
- Produces: the same checks, with no pipe into `grep -q` from `curl`, and an exact, case-sensitive challenge value. The behaviour and messages are otherwise unchanged.

- [ ] **Step 1: F4.** Replace line 113 with:

```bash
listed="$(list_events "$minted")"
echo "$listed" | grep -Eq '"minted": ?true' || fail "list_events lacks the minted payload"
```

- [ ] **Step 2: F5.** Replace the two lines `echo "$resp" | grep -Fixq … \` and `  || fail "401 lacks WWW-Authenticate with resource_metadata"` with:

```bash
challenge="$(printf '%s\n' "$resp" | sed -n 's/^[Ww][Ww][Ww]-[Aa][Uu][Tt][Hh][Ee][Nn][Tt][Ii][Cc][Aa][Tt][Ee]: //p')"
[ "$challenge" = "Bearer resource_metadata=\"$META_URL\"" ] \
  || fail "401 lacks WWW-Authenticate with resource_metadata"
```

- [ ] **Step 3: Negative checks** (no Docker needed).
  - **F4, static.** `grep -c 'list_events "$minted" |' scripts/smoke.sh` prints `0`.
  - **F4, the hazard.** Run this in bash:

```bash
set -o pipefail; { echo '"minted": true'; sleep 0.2; echo more; } | grep -Eq '"minted": ?true'; echo "pipe rc=$?"
x="$({ echo '"minted": true'; sleep 0.2; echo more; })"; echo "$x" | grep -Eq '"minted": ?true'; echo "captured rc=$?"
```

    Expected: `pipe rc=141` and `captured rc=0`.
  - **F5.** Feed the new matcher and the old one the same four headers:

```bash
META_URL="https://webhooks-mcp.smoke.invalid/.well-known/oauth-protected-resource/mcp"
for hdr in "www-authenticate: Bearer resource_metadata=\"$META_URL\"" \
           "WWW-Authenticate: Bearer resource_metadata=\"$META_URL\"" \
           "www-authenticate: bearer resource_metadata=\"$META_URL\"" \
           "www-authenticate: Bearer resource_metadata=\"${META_URL^^}\""; do
  resp="$(printf 'HTTP/1.1 401 Unauthorized\n%s\ncontent-type: application/json\n\n401' "$hdr")"
  challenge="$(printf '%s\n' "$resp" | sed -n 's/^[Ww][Ww][Ww]-[Aa][Uu][Tt][Hh][Ee][Nn][Tt][Ii][Cc][Aa][Tt][Ee]: //p')"
  [ "$challenge" = "Bearer resource_metadata=\"$META_URL\"" ]; new=$?
  echo "$resp" | grep -Fixq "www-authenticate: Bearer resource_metadata=\"$META_URL\""; old=$?
  echo "new=$new old=$old"
done
```

    Expected, in order: `new=0 old=0`, `new=0 old=0`, `new=1 old=0`, `new=1 old=0`. A lower-case scheme or a re-cased URL now fails, and the old `-Fixq` accepted both.

- [ ] **Step 4: Syntax and smoke.**
  - `bash -n scripts/smoke.sh` and `shellcheck scripts/smoke.sh` produce no output and exit 0.
  - Build `webhooks-mcp:dev` with the recipe, then run `scripts/smoke.sh webhooks-mcp:dev`. Expected: the last line is `smoke: ok`, with exit 0. The run takes about 12 s.
  - `docker ps -a --filter name=wm-smoke- -q | wc -l` and `docker volume ls --filter name=wm-smoke- -q | wc -l` both print `0`.

- [ ] **Step 5: Commit** `scripts/smoke.sh` with the message `test(smoke): capture before grepping and match the challenge value exactly` (plus trailers).

---

### Task 5: Smoke posts to the returned URL and runs the edge's `oauth` mode (F6)

**Files:**
- Modify: `scripts/smoke.sh`

**Interfaces:**
- Consumes: Task 4's F5 lines, which move into the new helper unchanged except for a `($mode)` suffix on the messages.
- Produces:
  - `OAUTH_ONLY_NAME="${NAME}-oauth-only"`, also removed by `cleanup`.
  - `start_container` no longer injects `MCP_AUTH_KEY`. The static run and the `static+oauth` run pass `-e MCP_AUTH_KEY="$KEY"` themselves.
  - `check_oauth_wiring <mode>` checks the metadata (200 plus `resource`) and the unauthenticated 401 with the exact challenge.
  - A third run, `AUTH_MODE=oauth` with no key, follows the `static+oauth` run. The final line stays `smoke: ok`.

- [ ] **Step 1: Edit `scripts/smoke.sh`.**
  - **a. Variables and cleanup.** After `OAUTH_NAME="${NAME}-oauth"`, add `OAUTH_ONLY_NAME="${NAME}-oauth-only"`. In `cleanup()`, after the `$OAUTH_NAME` line, add `  docker rm -f "$OAUTH_ONLY_NAME" >/dev/null 2>&1 || true`.
  - **b. The key leaves `start_container`.** Delete its line `    -e MCP_AUTH_KEY="$KEY" \`.
    - Change `start_container "$NAME"` to `start_container "$NAME" -e MCP_AUTH_KEY="$KEY"`.
    - Change `start_container "$OAUTH_NAME" -e AUTH_MODE=static+oauth \` to `start_container "$OAUTH_NAME" -e MCP_AUTH_KEY="$KEY" -e AUTH_MODE=static+oauth \`.
  - **c. New helper.** Insert it directly before `docker volume create "$VOLUME" >/dev/null`:

```bash
# Needs no live issuer: the protected resource metadata and the 401 challenge.
check_oauth_wiring() {
  local mode="$1" body code resp challenge
  body="$(curl -sS -w '\n%{http_code}' "$MCP/.well-known/oauth-protected-resource/mcp")"
  code="${body##*$'\n'}"
  [ "$code" = "200" ] || fail "GET protected resource metadata ($mode): expected 200, got $code"
  echo "$body" | grep -Fq "\"resource\":\"$RESOURCE\"" || fail "metadata lacks the configured resource ($mode)"
  resp="$(curl -sS -D - -o /dev/null -w '%{http_code}' -X POST "$MCP/mcp" | tr -d '\r')"
  code="${resp##*$'\n'}"
  [ "$code" = "401" ] || fail "POST /mcp without credentials ($mode): expected 401, got $code"
  challenge="$(printf '%s\n' "$resp" | sed -n 's/^[Ww][Ww][Ww]-[Aa][Uu][Tt][Hh][Ee][Nn][Tt][Ii][Cc][Aa][Tt][Ee]: //p')"
  [ "$challenge" = "Bearer resource_metadata=\"$META_URL\"" ] \
    || fail "401 lacks WWW-Authenticate with resource_metadata ($mode)"
}
```

  - **d. Minted URL.** Replace the lines from `minted="$(echo "$mint_reply" | grep -Eo …` through the `code="$(status -X POST "$INGEST/hooks/$minted" …)"` line with the block below. The following `201` check and Task 4's `listed=` lines stay.

```bash
minted_re='"urls":\{"default":"https?://[^/"]+(/hooks/(minted\.smoke-[a-z2-7]+))"'
[[ $mint_reply =~ $minted_re ]] || fail "mint_webhook_url returned no default URL for a minted name"
minted_path="${BASH_REMATCH[1]}"
minted="${BASH_REMATCH[2]}"
code="$(status -X POST "$INGEST$minted_path" -H 'Content-Type: application/json' -d '{"minted":true}')"
```

  - **e. `static+oauth` uses the helper.** Replace everything between the `static+oauth` run's `wait_healthy` and its `init="$(mcp_call …` with:

```bash
check_oauth_wiring static+oauth

```

    That span is the metadata `body=`/`code=`/two checks, the blank line, the `resp=`/`code=`/401 check and Task 4's three challenge lines.
  - **f. Third run.** Insert it between the `static+oauth` `esac` and `echo "smoke: ok"`:

```bash
docker stop --time 10 "$OAUTH_NAME" >/dev/null
# The edge's mode (WM-08): oauth with no static key.
start_container "$OAUTH_ONLY_NAME" -e AUTH_MODE=oauth \
  -e OAUTH_ISSUER=https://issuer.smoke.invalid -e OAUTH_RESOURCE="$RESOURCE"
wait_healthy
check_oauth_wiring oauth

```

- [ ] **Step 2: Syntax.** `bash -n scripts/smoke.sh` and `shellcheck scripts/smoke.sh` produce no output and exit 0.

- [ ] **Step 3: Smoke.** Use `webhooks-mcp:dev` from Task 4 (`src/` is unchanged since), and run `scripts/smoke.sh webhooks-mcp:dev`.
  - Expected: the last line is `smoke: ok`, with exit 0, in about 12 s.
  - Both leftover counts (as in Task 4, Step 4) print `0`.

- [ ] **Step 4: Negative checks.** These need Docker. Use scratch copies only; the repo stays untouched.
  - **a. A wrong minted URL fails the new smoke and passed the old one.**

```bash
P=/tmp/claude-0/s/572822288849/scratchpad/wm-image; M="$P/mut"
git show HEAD:scripts/smoke.sh > "$P/smoke.before.sh"     # Task 4's version (HEAD before this task's commit)
rm -rf "$M" && mkdir -p "$M" && cp -r src pyproject.toml uv.lock README.md LICENSE .dockerignore "$M/"
sed -i 's|/hooks/{minted.event_name}|/hook/{minted.event_name}|' "$M/src/webhooks_mcp/mcp_app.py"
docker build -q -t webhooks-mcp:mut-hook -f "$P/Dockerfile.local" --build-context ca="$P/ca" \
  --network host --build-arg HTTPS_PROXY="$HTTPS_PROXY" "$M"
scripts/smoke.sh webhooks-mcp:mut-hook; echo "new rc=$?"
bash "$P/smoke.before.sh" webhooks-mcp:mut-hook; echo "old rc=$?"
docker rmi webhooks-mcp:mut-hook
```

    Expected: the new script prints `FAIL: mint_webhook_url returned no default URL for a minted name` and `new rc=1`. The old script prints `smoke: ok` and `old rc=0`.
  - **b. The oauth run really runs without a key, and a failure leaves nothing behind.** Copy `scripts/smoke.sh` to `$P/smoke.mut.sh`. In the copy only, re-add `    -e MCP_AUTH_KEY="$KEY" \` inside `start_container` before its `INGEST_BASE_URLS` line. Then run `bash "$P/smoke.mut.sh" webhooks-mcp:dev`.
    - Expected: `FAIL: listeners did not become healthy within 30 s`, and the dumped container log includes `error: MCP_AUTH_KEY must not be set when AUTH_MODE is oauth`. Exit 1, after about 40 s.
    - Afterwards, both leftover counts print `0`.

- [ ] **Step 5: Commit** `scripts/smoke.sh` with the message `test(smoke): post to the minted URL's path and smoke the edge's oauth mode` (plus trailers).

---

### Task 6: Final verification

**Files:** none changed.

- [ ] **Step 1: Run each check on the final HEAD.** Record each output for the PR.

| Command | Expected |
|---|---|
| `uv lock --check` | `Resolved 42 packages in …`, exit 0 |
| `uv run pytest -W error` | `323 passed, 2 skipped` |
| `uv run ruff check .` | `All checks passed!` |
| `uv run ruff format --check .` | `26 files already formatted` |
| `scripts/platform-manifest-test.sh` | `platform-manifest-test: 2 ports checked, 0 problems` |
| Rebuild `webhooks-mcp:dev` with the recipe, then `scripts/smoke.sh webhooks-mcp:dev` | `smoke: ok`, exit 0 (static, `static+oauth` and `oauth` runs) |
| `docker ps -a --filter name=wm-smoke- -q \| wc -l`; `docker volume ls --filter name=wm-smoke- -q \| wc -l` | `0`; `0` |

- [ ] **Step 2: Scope check.**
  - Run `git diff --stat eb7b2b0..HEAD`. Expected: exactly `scripts/smoke.sh`, `src/webhooks_mcp/jwks.py`, `src/webhooks_mcp/main.py`, `tests/test_constants.py`, `tests/test_jwks.py`, `tests/test_main.py`, and this plan.
  - Run `git diff eb7b2b0..HEAD -- pyproject.toml uv.lock docs/contracts.md platform-tenant.yml Dockerfile`. Expected: empty.

## Release note (for the final report and the PR)

- **Image content changed:** `src/webhooks_mcp/jwks.py` (cause `bad_jwks_uri`) and `src/webhooks_mcp/main.py` (startup-sweep error wording).
- **Not in the image:** `scripts/smoke.sh`, tests and docs (`.dockerignore` admits only `pyproject.toml`, `uv.lock`, `README.md`, `LICENSE` and `src/`).
- **Edge:** still needs the bump PR merged and a deploy (`docs/release.md`). Do not open the bump PR by hand.
- **For the PR body, accepted or deferred with no change:** M2 (the catch-all 503 is spec-allowed, and a traceback could carry a URL), M4 (httpx2 INFO logging of URLs predates #24, and the owner decides), M9 (the `insert()` Event has no payload, and no current caller emits it).
- **Local image build:** the image was built here from the scratch Dockerfile copy, and CI's `image` job checks the committed Dockerfile.

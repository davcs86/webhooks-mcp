import logging
from datetime import timedelta

import jwt
import pytest

from mcp_fixtures import KEY, serve
from oauth_fixtures import ISSUER, RESOURCE
from webhooks_mcp import mcp_app
from webhooks_mcp.config import Settings
from webhooks_mcp.constants import JWKS_MAX_AGE_SECONDS, JWKS_REFETCH_MIN_SECONDS
from webhooks_mcp.mcp_app import build_mcp_app

pytest_plugins = ["mcp_fixtures", "oauth_fixtures"]

MODES = ["static+oauth", "oauth"]
META = "https://wm.example/.well-known/oauth-protected-resource/mcp"
WELL_KNOWN = "/.well-known/oauth-protected-resource/mcp"
MCP_HEADERS = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
INIT = {
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
        "protocolVersion": "2025-06-18",
        "capabilities": {},
        "clientInfo": {"name": "t", "version": "0"},
    },
}
NO_TOKEN = f'Bearer resource_metadata="{META}"'
BAD_TOKEN = f'Bearer error="invalid_token", resource_metadata="{META}"'
SCOPES = ["webhooks-mcp", "groups", "openid", "profile"]
NO_SCOPE = (
    f'Bearer error="insufficient_scope", scope="webhooks-mcp groups openid profile", '
    f'resource_metadata="{META}"'
)
LOGGER = "webhooks_mcp.mcp_app"


def _bearer(token: str) -> dict[str, str]:
    return {**MCP_HEADERS, "Authorization": f"Bearer {token}"}


async def test_static_mode_has_no_metadata_route(mcp_http):
    assert (await mcp_http.get(WELL_KNOWN)).status_code == 404


async def test_ingest_has_no_metadata_route(ingest):
    assert (await ingest.get(WELL_KNOWN)).status_code == 404


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_metadata_body(oauth_http):
    r = await oauth_http.get(WELL_KNOWN)
    assert (r.status_code, r.json()) == (
        200,
        {
            "resource": RESOURCE,
            "authorization_servers": [ISSUER],
            "scopes_supported": ["webhooks-mcp", "groups", "openid", "profile"],
            "bearer_methods_supported": ["header"],
        },
    )


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_no_credentials_is_401_with_resource_metadata(oauth_http):
    r = await oauth_http.post("/mcp", json=INIT, headers={**MCP_HEADERS, "Host": "evil.example"})
    assert (r.status_code, r.json(), r.headers["www-authenticate"]) == (
        401,
        {"error": "unauthorized"},
        NO_TOKEN,
    )


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
@pytest.mark.parametrize(
    "value", ["Basic x", "Bearer ", "Bearer  t", "Bearer a b", "bearer KEY", "bearer TOKEN"]
)
async def test_malformed_header_is_401_without_error(oauth_http, issuer, value):
    value = value.replace("KEY", KEY).replace("TOKEN", issuer.token())
    r = await oauth_http.post("/mcp", json=INIT, headers={**MCP_HEADERS, "Authorization": value})
    assert (r.status_code, r.headers["www-authenticate"]) == (401, NO_TOKEN)


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_non_ascii_header_is_401(oauth_http):
    headers = [*MCP_HEADERS.items(), (b"authorization", b"Bearer \xff\xfe")]
    r = await oauth_http.post("/mcp", json=INIT, headers=headers)
    assert (r.status_code, r.headers["www-authenticate"]) == (401, NO_TOKEN)


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_two_authorization_headers_is_401(oauth_http, issuer):
    good = f"Bearer {issuer.token()}"
    headers = [*MCP_HEADERS.items(), ("Authorization", good), ("Authorization", good)]
    r = await oauth_http.post("/mcp", json=INIT, headers=headers)
    assert (r.status_code, r.headers["www-authenticate"]) == (401, NO_TOKEN)


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_refused_token_is_401_invalid_token(oauth_http, issuer):
    # A non-JWT that is not the static key: a wrong static key in static+oauth, an old key in oauth.
    for t in (issuer.token(aud="https://wm.example/other"), "x" * 40):
        r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(t))
        assert (r.status_code, r.headers["www-authenticate"]) == (401, BAD_TOKEN)


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_valid_token_reaches_mcp_with_or_without_sub(oauth_http, issuer):
    for t in (issuer.token(), issuer.token(drop=("sub",))):
        r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(t))
        assert r.status_code == 200 and r.json()["result"]["serverInfo"]["name"]


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_token_without_scope_is_403(oauth_http, issuer):
    for kw in ({"scp": ["offline_access"]}, {"drop": ("scp",)}, {"scp": "webhooks-mcp"}):
        r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token(**kw)))
        assert (r.status_code, r.json(), r.headers["www-authenticate"]) == (
            403,
            {"error": "insufficient_scope"},
            NO_SCOPE,
        )


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
async def test_metadata_lists_advertised_scopes(oauth_http):
    r = await oauth_http.get(WELL_KNOWN)
    assert b'"scopes_supported":["webhooks-mcp","groups","openid","profile"]' in r.content


@pytest.mark.parametrize("oauth_http", MODES, indirect=True)
@pytest.mark.parametrize("missing", ["groups", "openid", "profile"])
async def test_token_lacking_openid_or_profile_or_groups_is_403(oauth_http, issuer, missing):
    for kw in (
        {"scp": [s for s in SCOPES if s != missing]},
        {"drop": ("scp",), "scope": " ".join(s for s in SCOPES if s != missing)},
    ):
        r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token(**kw)))
        assert (r.status_code, r.json(), r.headers["www-authenticate"]) == (
            403,
            {"error": "insufficient_scope"},
            NO_SCOPE,
        )


@pytest.fixture
def outcomes():
    return mcp_app.AuthOutcomes()


@pytest.fixture
async def counted_http(request, store, verifier, outcomes, tmp_path):
    mode = getattr(request, "param", "oauth")
    key = KEY if mode == "static+oauth" else None
    settings = Settings(key, {"default": "https://hooks.example"}, tmp_path, mode, ISSUER, RESOURCE)
    async with serve(build_mcp_app(store, settings, verifier, outcomes)) as client:
        yield client


def _outcome_lines(caplog) -> list[str]:
    return [m for m in _refusals(caplog) if m.startswith("mcp auth outcomes:")]


def _line(served=0, scope_missing=0, no_reader_group=0, invalid=0, missing=0, unavailable=0):
    return (
        f"mcp auth outcomes: served={served} scope_missing={scope_missing} "
        f"no_reader_group={no_reader_group} invalid={invalid} missing={missing} "
        f"issuer_unavailable={unavailable}"
    )


async def test_no_reader_group_is_served_and_counted(counted_http, issuer, outcomes, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    tokens = [
        issuer.token(),
        issuer.token(groups=["webhooks-mcp"]),
        issuer.token(drop=("groups",)),
        issuer.token(groups="webhooks-mcp-reader"),
        issuer.token(groups=[["webhooks-mcp-reader"]]),
    ]
    for t in tokens:
        r = await counted_http.post("/mcp", json=INIT, headers=_bearer(t))
        assert r.status_code == 200 and r.json()["result"]["serverInfo"]["name"]
    outcomes.log()
    assert _outcome_lines(caplog) == [_line(served=5, no_reader_group=4)]


async def test_outcome_line_holds_counts_only(counted_http, issuer, outcomes, clock, caplog):
    caplog.set_level(logging.DEBUG)
    sub, group = "sub-secret-7", "grp-secret-3"
    served = issuer.token(sub=sub, groups=[group, "webhooks-mcp-reader"])
    no_reader = issuer.token(sub=sub, groups=[group])
    unscoped = issuer.token(sub=sub, scp=["webhooks-mcp", "groups"], groups=[group])
    bad = issuer.token(sub=sub, aud="https://x.example", groups=[group])
    for t, code in ((served, 200), (no_reader, 200), (unscoped, 403), (bad, 401)):
        assert (await counted_http.post("/mcp", json=INIT, headers=_bearer(t))).status_code == code
    assert (await counted_http.post("/mcp", json=INIT, headers=MCP_HEADERS)).status_code == 401
    clock.advance(timedelta(seconds=JWKS_MAX_AGE_SECONDS + 1))
    issuer.down = True
    late = issuer.token(sub=sub, groups=[group])
    assert (await counted_http.post("/mcp", json=INIT, headers=_bearer(late))).status_code == 503
    outcomes.log()
    outcomes.log()
    assert _outcome_lines(caplog) == [
        _line(served=2, scope_missing=1, no_reader_group=1, invalid=1, missing=1, unavailable=1),
        _line(),
    ]
    secrets = (served, no_reader, unscoped, bad, late, sub, group, "webhooks-mcp-reader")
    assert not any(s in caplog.text for s in secrets)


@pytest.mark.parametrize("counted_http", ["static+oauth"], indirect=True)
async def test_static_key_is_not_counted(counted_http, outcomes, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    assert (await counted_http.post("/mcp", json=INIT, headers=_bearer(KEY))).status_code == 200
    outcomes.log()
    assert _outcome_lines(caplog) == [_line()]


async def test_issuer_down_and_no_key_is_503(oauth_http, issuer):
    issuer.down = True
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert (r.status_code, r.json()) == (503, {"error": "issuer unavailable"})
    assert "www-authenticate" not in r.headers


@pytest.mark.parametrize("oauth_http", ["static+oauth"], indirect=True)
async def test_static_key_still_works_while_issuer_down(oauth_http, issuer):
    issuer.down = True
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(KEY))
    assert r.status_code == 200 and issuer.requests == []


@pytest.mark.parametrize("mode", MODES)
async def test_default_verifier_never_contacts_the_issuer_at_start(store, tmp_path, mode):
    key = KEY if mode == "static+oauth" else None
    settings = Settings(key, {"default": "https://hooks.example"}, tmp_path, mode, ISSUER, RESOURCE)
    async with serve(build_mcp_app(store, settings)) as client:
        r = await client.post("/mcp", json=INIT, headers=MCP_HEADERS)
        assert (r.status_code, r.headers["www-authenticate"]) == (401, NO_TOKEN)
        assert (await client.get(WELL_KNOWN)).status_code == 200
        if key:
            assert (await client.post("/mcp", json=INIT, headers=_bearer(key))).status_code == 200


def _refusals(caplog) -> list[str]:
    return [r.getMessage() for r in caplog.records if r.name == LOGGER]


async def test_refusals_log_mode_and_reason_only(oauth_http, issuer, clock, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    bad = issuer.token(aud="https://x.example", sub="sub-secret-7")
    unscoped = issuer.token(scp=["other"], sub="sub-secret-7")
    assert (await oauth_http.post("/mcp", json=INIT, headers=MCP_HEADERS)).status_code == 401
    assert (await oauth_http.post("/mcp", json=INIT, headers=_bearer(bad))).status_code == 401
    assert (await oauth_http.post("/mcp", json=INIT, headers=_bearer(unscoped))).status_code == 403
    clock.advance(timedelta(seconds=JWKS_REFETCH_MIN_SECONDS + 1))
    issuer.down = True
    fresh_kid = issuer.token(header={"kid": "k9"})
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(fresh_kid))
    assert r.status_code == 401  # the cached set is within JWKS_MAX_AGE_SECONDS
    assert _refusals(caplog) == [
        "mcp auth refused: mode=oauth reason=missing",
        "mcp auth refused: mode=oauth reason=invalid",
        "mcp auth refused: mode=oauth reason=scope",
        "mcp auth refused: mode=oauth reason=invalid",
    ]
    assert not any(s in caplog.text for s in (bad, unscoped, fresh_kid, KEY, "sub-secret-7"))


async def test_expired_key_set_with_issuer_down_is_503(oauth_http, issuer, clock):
    ok = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert ok.status_code == 200
    clock.advance(timedelta(seconds=JWKS_MAX_AGE_SECONDS + 1))
    issuer.down = True
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert (r.status_code, r.json()) == (503, {"error": "issuer unavailable"})
    assert "www-authenticate" not in r.headers


async def test_issuer_unavailable_is_logged(oauth_http, issuer, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    issuer.down = True
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert r.status_code == 503
    assert _refusals(caplog) == ["mcp auth refused: mode=oauth reason=issuer_unavailable"]


async def test_static_mode_logs_no_refusal(mcp_http, caplog):
    caplog.set_level(logging.DEBUG)
    await mcp_http.post("/mcp", json=INIT, headers=MCP_HEADERS)
    assert not [r for r in caplog.records if r.name == LOGGER]


async def test_unexpected_library_error_in_fetch_is_503(oauth_http, issuer, monkeypatch):
    def load(_doc):
        raise RuntimeError("boom")

    monkeypatch.setattr(jwt.PyJWKSet, "from_dict", staticmethod(load))
    r = await oauth_http.post("/mcp", json=INIT, headers=_bearer(issuer.token()))
    assert (r.status_code, r.json()) == (503, {"error": "issuer unavailable"})


async def test_static_mode_duplicate_authorization_last_wins(mcp_http):
    good, bad = ("Authorization", f"Bearer {KEY}"), ("Authorization", "Bearer nope")
    ok = await mcp_http.post("/mcp", json=INIT, headers=[*MCP_HEADERS.items(), bad, good])
    refused = await mcp_http.post("/mcp", json=INIT, headers=[*MCP_HEADERS.items(), good, bad])
    assert (ok.status_code, refused.status_code) == (200, 401)
    assert refused.headers["www-authenticate"] == "Bearer"

import asyncio
import logging
from datetime import timedelta

import httpx2
import jwt
import pytest

from oauth_fixtures import DISCOVERY, ISSUER
from webhooks_mcp.constants import (
    JWKS_MAX_AGE_SECONDS,
    JWKS_MAX_RESPONSE_BYTES,
    JWKS_REFETCH_MIN_SECONDS,
)
from webhooks_mcp.jwks import IssuerUnavailable

pytest_plugins = ["oauth_fixtures"]


async def test_first_key_fetches_discovery_then_jwks(jwks_cache, issuer):
    assert (await jwks_cache.key("k1")).key_id == "k1"
    assert issuer.requests == [DISCOVERY, "/jwks"]


async def test_cached_key_needs_no_fetch(jwks_cache, issuer):
    await jwks_cache.key("k1")
    await jwks_cache.key("k1")
    assert len(issuer.requests) == 2


async def test_keys_refresh_after_max_age(jwks_cache, issuer, clock):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=JWKS_MAX_AGE_SECONDS + 1))
    await jwks_cache.key("k1")
    assert len(issuer.requests) == 4


async def test_unknown_kid_refetch_is_rate_limited_after_success(jwks_cache, issuer, clock):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=JWKS_REFETCH_MIN_SECONDS - 1))
    assert await jwks_cache.key("k2") is None and len(issuer.requests) == 2
    issuer.add_key("k2")
    clock.advance(timedelta(seconds=2))
    assert (await jwks_cache.key("k2")).key_id == "k2" and len(issuer.requests) == 4
    assert await jwks_cache.key("k3") is None and len(issuer.requests) == 4


async def test_retry_after_failure_is_rate_limited(jwks_cache, issuer, clock):
    issuer.down = True
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    issuer.down = False
    with pytest.raises(IssuerUnavailable):  # within the limit: no attempt
        await jwks_cache.key("k1")
    assert issuer.requests == [DISCOVERY]
    clock.advance(timedelta(seconds=JWKS_REFETCH_MIN_SECONDS + 1))
    assert (await jwks_cache.key("k1")).key_id == "k1"


async def test_concurrent_lookups_share_one_fetch(jwks_cache, issuer):
    issuer.gate = asyncio.Event()
    tasks = [asyncio.create_task(jwks_cache.key("k1")) for _ in range(5)]
    await asyncio.sleep(0.01)
    issuer.gate.set()
    assert all(k.key_id == "k1" for k in await asyncio.gather(*tasks))
    assert issuer.requests == [DISCOVERY, "/jwks"]


async def test_failed_fetch_keeps_a_set_within_max_age(jwks_cache, issuer, clock):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=JWKS_REFETCH_MIN_SECONDS + 1))
    issuer.down = True
    assert await jwks_cache.key("k2") is None  # a set within max age → 401, not 503
    assert (await jwks_cache.key("k1")).key_id == "k1"


@pytest.mark.parametrize("fail", ["down", "timeout"])
async def test_expired_set_with_refetch_failing_raises(
    jwks_cache, issuer, clock, monkeypatch, fail
):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=JWKS_MAX_AGE_SECONDS + 1))
    if fail == "down":
        issuer.down = True
    else:
        monkeypatch.setattr("webhooks_mcp.jwks.JWKS_FETCH_TIMEOUT_SECONDS", 0.05)
        issuer.delay = 1
    with pytest.raises(IssuerUnavailable):  # k1 is in the expired set
        await jwks_cache.key("k1")
    assert issuer.requests == [DISCOVERY, "/jwks", DISCOVERY]


async def test_expired_set_with_refetch_rate_limited_raises(jwks_cache, issuer, clock):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=JWKS_MAX_AGE_SECONDS - 1))
    issuer.down = True
    assert await jwks_cache.key("k2") is None  # the attempt fails; the set is still in age
    issuer.down = False
    clock.advance(timedelta(seconds=2))  # set expired, last attempt 2 s ago
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    assert len(issuer.requests) == 3  # no attempt within the limit


@pytest.mark.parametrize(
    "break_issuer",
    [
        lambda i: i.discovery.update(issuer=ISSUER + "/"),
        lambda i: i.discovery.update(jwks_uri="http://auth.example/jwks"),
        lambda i: i.discovery.update(jwks_uri="https://other.example/jwks"),
        lambda i: i.override.update({DISCOVERY: httpx2.Response(500)}),
        lambda i: i.override.update(
            {"/jwks": httpx2.Response(302, headers={"Location": "/jwks2"})}
        ),
        lambda i: i.override.update({DISCOVERY: httpx2.Response(200, content=b"{not json")}),
        lambda i: i.override.update({DISCOVERY: httpx2.Response(200, json=["not", "an", "obj"])}),
        lambda i: i.override.update({"/jwks": httpx2.Response(200, json={"keys": []})}),
        lambda i: i.jwks["keys"][0].pop("kid"),
        lambda i: i.discovery.update(jwks_uri="https://auth.example/j\u0001"),
        lambda i: i.override.update(
            {DISCOVERY: httpx2.Response(200, content=b"[" * 30000 + b"]" * 30000)}
        ),
    ],
)
async def test_bad_issuer_responses_are_failed_fetches(jwks_cache, issuer, break_issuer):
    break_issuer(issuer)
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")


async def test_streamed_response_over_the_cap_stops_reading(jwks_cache, issuer):
    sent = 0

    async def chunks():
        nonlocal sent
        for _ in range(128):
            sent += 1
            yield b"x" * 8192

    issuer.override["/jwks"] = httpx2.Response(200, content=chunks())  # no Content-Length
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    assert sent <= JWKS_MAX_RESPONSE_BYTES // 8192 + 1


async def test_fetch_timeout_is_a_failed_fetch(jwks_cache, issuer, monkeypatch):
    monkeypatch.setattr("webhooks_mcp.jwks.JWKS_FETCH_TIMEOUT_SECONDS", 0.05)
    issuer.delay = 1
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")


@pytest.mark.parametrize("jwks_uri", ["https://AUTH.example/jwks", "https://auth.example:443/jwks"])
async def test_jwks_uri_on_the_same_origin_is_accepted(jwks_cache, issuer, jwks_uri):
    issuer.discovery["jwks_uri"] = jwks_uri
    assert (await jwks_cache.key("k1")).key_id == "k1"


async def test_backward_clock_step_never_extends_the_set(jwks_cache, issuer, clock):
    await jwks_cache.key("k1")
    clock.advance(timedelta(seconds=-2 * JWKS_MAX_AGE_SECONDS))
    issuer.down = True
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    assert issuer.requests == [DISCOVERY, "/jwks", DISCOVERY]


JWKS_LOGGER = "webhooks_mcp.jwks"


def _jwks_lines(caplog) -> list[str]:
    return [r.getMessage() for r in caplog.records if r.name == JWKS_LOGGER]


def _raise_on_load(monkeypatch, exc: Exception) -> None:
    def load(_doc):
        raise exc

    monkeypatch.setattr(jwt.PyJWKSet, "from_dict", staticmethod(load))


@pytest.mark.parametrize(
    ("break_issuer", "cause"),
    [
        (lambda i: setattr(i, "down", True), "ConnectError"),
        (lambda i: i.override.update({DISCOVERY: httpx2.Response(500)}), "http_status"),
        (lambda i: i.discovery.update(issuer=ISSUER + "/"), "issuer_mismatch"),
        (lambda i: i.discovery.update(jwks_uri="https://other.example/jwks"), "jwks_uri_origin"),
        (
            lambda i: i.override.update({DISCOVERY: httpx2.Response(200, content=b"{x")}),
            "JSONDecodeError",
        ),
        (lambda i: i.jwks["keys"][0].pop("kid"), "no_keys"),
        (
            lambda i: i.override.update({"/jwks": httpx2.Response(200, json={"keys": []})}),
            "PyJWKSetError",
        ),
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
    ],
)
async def test_failed_fetch_logs_one_enumerated_cause(
    jwks_cache, issuer, caplog, break_issuer, cause
):
    caplog.set_level(logging.WARNING, logger=JWKS_LOGGER)
    break_issuer(issuer)
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    with pytest.raises(IssuerUnavailable):  # within the refetch floor: no attempt, no line
        await jwks_cache.key("k1")
    assert _jwks_lines(caplog) == [f"jwks fetch failed: cause={cause}"]
    assert not any("auth.example" in line or "://" in line for line in _jwks_lines(caplog))
    assert all(r.exc_info is None for r in caplog.records if r.name == JWKS_LOGGER)


async def test_fetch_timeout_logs_its_class(jwks_cache, issuer, caplog, monkeypatch):
    caplog.set_level(logging.WARNING, logger=JWKS_LOGGER)
    monkeypatch.setattr("webhooks_mcp.jwks.JWKS_FETCH_TIMEOUT_SECONDS", 0.05)
    issuer.delay = 1
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    assert _jwks_lines(caplog) == ["jwks fetch failed: cause=TimeoutError"]


async def test_fetch_failure_log_names_no_url(jwks_cache, caplog, monkeypatch):
    caplog.set_level(logging.DEBUG)
    _raise_on_load(monkeypatch, RuntimeError(f"cannot load {ISSUER}/jwks"))
    with pytest.raises(IssuerUnavailable):
        await jwks_cache.key("k1")
    assert _jwks_lines(caplog) == ["jwks fetch failed: cause=RuntimeError"]
    assert not any("auth.example" in line for line in _jwks_lines(caplog))


async def test_cancelled_fetch_is_not_a_failed_fetch(jwks_cache, issuer, caplog):
    caplog.set_level(logging.DEBUG)
    issuer.gate = asyncio.Event()
    task = asyncio.create_task(jwks_cache.key("k1"))
    await asyncio.sleep(0.01)
    task.cancel()
    with pytest.raises(asyncio.CancelledError):
        await task
    assert _jwks_lines(caplog) == []

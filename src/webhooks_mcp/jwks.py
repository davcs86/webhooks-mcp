import asyncio
import json
import logging
from collections.abc import Callable
from datetime import datetime
from typing import Any
from urllib.parse import urlsplit

import httpx2
import jwt

from webhooks_mcp.clock import utcnow
from webhooks_mcp.constants import (
    JWKS_FETCH_TIMEOUT_SECONDS,
    JWKS_MAX_AGE_SECONDS,
    JWKS_MAX_RESPONSE_BYTES,
    JWKS_REFETCH_MIN_SECONDS,
)

log = logging.getLogger(__name__)


class IssuerUnavailable(Exception):
    pass


class _FetchFailed(Exception):
    # cause is an enumerated reason or a class name: never a URL, token or key.
    def __init__(self, cause: str) -> None:
        super().__init__(cause)
        self.cause = cause


class JwksCache:
    def __init__(
        self, issuer: str, client: httpx2.AsyncClient, clock: Callable[[], datetime] = utcnow
    ) -> None:
        self._issuer = issuer
        self._client = client
        self._clock = clock
        self._keys: dict[str, jwt.PyJWK] = {}
        self._fetched_at: float | None = None
        self._last_attempt: float | None = None
        self._lock = asyncio.Lock()

    def _in_age(self, now: float) -> bool:
        return (
            bool(self._keys)
            and self._fetched_at is not None
            and 0 <= now - self._fetched_at < JWKS_MAX_AGE_SECONDS
        )

    async def key(self, kid: str) -> jwt.PyJWK | None:
        now = self._clock().timestamp()
        if kid in self._keys and self._in_age(now):
            return self._keys[kid]
        async with self._lock:
            now = self._clock().timestamp()
            if kid in self._keys and self._in_age(now):
                return self._keys[kid]
            if (
                self._last_attempt is None
                or not 0 <= now - self._last_attempt < JWKS_REFETCH_MIN_SECONDS
            ):
                self._last_attempt = now
                try:
                    keys = await self._fetch()
                except _FetchFailed as exc:
                    log.warning("jwks fetch failed: cause=%s", exc.cause)
                else:
                    self._keys, self._fetched_at = keys, now
            if not self._in_age(now):
                raise IssuerUnavailable
            return self._keys.get(kid)

    async def _get_json(self, url: str) -> Any:
        async with (
            asyncio.timeout(JWKS_FETCH_TIMEOUT_SECONDS),
            self._client.stream("GET", url) as response,
        ):
            if response.status_code != 200:
                raise _FetchFailed("http_status")
            body = bytearray()
            async for chunk in response.aiter_bytes():
                body += chunk
                if len(body) > JWKS_MAX_RESPONSE_BYTES:
                    raise _FetchFailed("too_large")
        return json.loads(body)

    async def _fetch(self) -> dict[str, jwt.PyJWK]:
        # Every failure inside the fetch is a 503 (C1), so nothing but _FetchFailed leaves it.
        try:
            return await self._fetch_keys()
        except _FetchFailed:
            raise
        except Exception as exc:
            raise _FetchFailed(type(exc).__name__) from None

    async def _fetch_keys(self) -> dict[str, jwt.PyJWK]:
        discovery = await self._get_json(f"{self._issuer}/.well-known/openid-configuration")
        if not isinstance(discovery, dict):
            raise _FetchFailed("bad_discovery")
        if discovery.get("issuer") != self._issuer:
            raise _FetchFailed("issuer_mismatch")
        jwks_uri = discovery.get("jwks_uri")
        if not isinstance(jwks_uri, str):
            raise _FetchFailed("bad_discovery")
        parts, origin = urlsplit(jwks_uri), urlsplit(self._issuer)
        if parts.scheme != "https" or (parts.hostname, parts.port or 443) != (
            origin.hostname,
            origin.port or 443,
        ):
            raise _FetchFailed("jwks_uri_origin")
        doc = await self._get_json(jwks_uri)
        if not isinstance(doc, dict):
            raise _FetchFailed("bad_jwks")
        keys = {
            k.key_id: k
            for k in jwt.PyJWKSet.from_dict(doc).keys
            if isinstance(k.key_id, str) and k.key_id
        }
        if not keys:
            raise _FetchFailed("no_keys")
        return keys

    async def aclose(self) -> None:
        await self._client.aclose()

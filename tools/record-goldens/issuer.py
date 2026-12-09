"""Fake OIDC issuer for record.sh: discovery and JWKS over HTTPS, and RS256 test tokens.

python3 -I issuer.py <bind-host> <port> <issuer-url> <resource> <cert.pem> <key.pem> <tokens.json>
Stdlib only. The RSA key is made at each run and never leaves this process;
tokens.json is read by record.py only.
"""

import base64
import hashlib
import json
import os
import secrets
import ssl
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

KID = "golden-1"
SCOPES = ["webhooks-mcp", "groups", "openid", "profile"]
GROUPS = ["webhooks-mcp", "webhooks-mcp-reader"]
# The claims each token kind changes from the "ok" token; None drops the claim.
KINDS: dict[str, dict] = {
    "ok": {},
    "noscope": {"scp": ["webhooks-mcp"]},
    "no_groups_scope": {"scp": [s for s in SCOPES if s != "groups"]},
    "no_openid": {"scp": [s for s in SCOPES if s != "openid"]},
    "no_profile": {"scp": [s for s in SCOPES if s != "profile"]},
    "scope_string": {"scp": None, "scope": " ".join(SCOPES)},
    "no_reader_group": {"groups": ["webhooks-mcp"]},
    "no_groups_claim": {"groups": None},
    "wrong_audience": {"aud": "https://wm.example/other"},
    "expired": {"exp": -3600},
    "unknown_kid": {},
}
# PKCS#1 v1.5 DigestInfo prefix for SHA-256 (RFC 8017 §9.2).
_SHA256_PREFIX = bytes.fromhex("3031300d060960864801650304020105000420")


def _probable_prime(n: int) -> bool:
    if any(n % p == 0 for p in (3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37)):
        return False
    d, s = n - 1, 0
    while d % 2 == 0:
        d, s = d // 2, s + 1
    for _ in range(40):
        x = pow(secrets.randbelow(n - 3) + 2, d, n)
        if x in (1, n - 1):
            continue
        for _ in range(s - 1):
            x = pow(x, 2, n)
            if x == n - 1:
                break
        else:
            return False
    return True


def _prime(bits: int, e: int) -> int:
    while True:
        p = secrets.randbits(bits) | (3 << (bits - 2)) | 1
        if p % e != 1 and _probable_prime(p):
            return p


def _b64(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


def _uint(n: int) -> str:
    return _b64(n.to_bytes((n.bit_length() + 7) // 8, "big"))


class Key:
    def __init__(self) -> None:
        self.e = 65537
        p, q = _prime(1024, self.e), _prime(1024, self.e)
        self.n, self.d = p * q, pow(self.e, -1, (p - 1) * (q - 1))

    def jwk(self) -> dict:
        return {
            "kty": "RSA",
            "n": _uint(self.n),
            "e": _uint(self.e),
            "kid": KID,
            "alg": "RS256",
            "use": "sig",
        }

    def sign(self, header: dict, claims: dict) -> str:
        parts = (_b64(json.dumps(v, separators=(",", ":")).encode()) for v in (header, claims))
        signing_input = ".".join(parts).encode()
        k = (self.n.bit_length() + 7) // 8
        t = _SHA256_PREFIX + hashlib.sha256(signing_input).digest()
        em = b"\x00\x01" + b"\xff" * (k - len(t) - 3) + b"\x00" + t
        sig = pow(int.from_bytes(em, "big"), self.d, self.n).to_bytes(k, "big")
        return f"{signing_input.decode()}.{_b64(sig)}"


def tokens(key: Key, issuer: str, resource: str) -> dict[str, str]:
    now = int(time.time())
    out = {}
    for kind, change in KINDS.items():
        claims = {
            "iss": issuer,
            "aud": resource,
            "sub": "golden",
            "exp": now + 3600,
            "scp": SCOPES,
            "groups": GROUPS,
        }
        for name, value in change.items():
            if value is None:
                claims.pop(name)
            else:
                claims[name] = now + value if name == "exp" else value
        kid = "golden-unknown" if kind == "unknown_kid" else KID
        out[kind] = key.sign({"alg": "RS256", "typ": "at+jwt", "kid": kid}, claims)
    return out


def main() -> None:
    host, port, issuer, resource, cert, keyfile, out = sys.argv[1:8]
    key = Key()
    documents = {
        "/.well-known/openid-configuration": {"issuer": issuer, "jwks_uri": f"{issuer}/jwks"},
        "/jwks": {"keys": [key.jwk()]},
    }

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            doc = documents.get(self.path)
            body = json.dumps(doc).encode() if doc is not None else b"{}"
            self.send_response(200 if doc is not None else 404)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_args) -> None:
            pass

    server = ThreadingHTTPServer((host, int(port)), Handler)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_2
    ctx.load_cert_chain(cert, keyfile)
    server.socket = ctx.wrap_socket(server.socket, server_side=True)
    fd = os.open(out + ".tmp", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as f:
        json.dump(tokens(key, issuer, resource), f)
    os.replace(out + ".tmp", out)
    server.serve_forever()


if __name__ == "__main__":
    main()

"""Records webhooks-mcp's goldens and legacy fixture from containers record.sh started (README.md).

Stdlib and httpx only; run with python3 -I. It runs docker to fill a volume and copy the database.
"""

import argparse
import base64
import codecs
import functools
import hashlib
import json
import re
import socket
import sqlite3
import subprocess
import time
from pathlib import Path

import httpx

MCP_PORT, INGEST_PORT = 9100, 9101
# constants.py: MAX_BODY_BYTES, INGEST_MAX_CONCURRENT_REQUESTS, MAX_CONCURRENT_REQUESTS.
MAX_BODY, INGEST_LIMIT, MCP_LIMIT = 262_144, 32, 200
RECORDED_HEADERS = (
    "content-type",
    "www-authenticate",
    "connection",
    "cache-control",
    "vary",
    "allow",
    "location",
)
ACCEPT = "application/json, text/event-stream"
JSON = [("content-type", "application/json")]
# Literal Authorization values. "lowercase" and "repeated" send the ok token;
# any other kind names an issuer.py token.
LITERAL_AUTH = {
    "none": [],
    "basic": [b"Basic c2FtcGxl"],
    "invalid": [b"Bearer not-a-valid-token"],
    "empty_bearer": [b"Bearer "],
    "double_space": [b"Bearer  t"],
    "two_words": [b"Bearer a b"],
    "non_ascii": [b"Bearer \xff\xfe"],
}
# h11 refuses to send a header value ending in whitespace; these go over a raw socket.
RAW_AUTH = ("empty_bearer",)
REFUSED = (
    *LITERAL_AUTH,
    "lowercase",
    "repeated",
    "wrong_audience",
    "expired",
    "unknown_kid",
    "noscope",
    "no_groups_scope",
    "no_openid",
    "no_profile",
)
SERVED = ("scope_string", "no_reader_group", "no_groups_claim")
CALLS_NAME = "golden.calls"
CORPUS_NAME = "golden.corpus"
UUID_RE = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
ISO_RE = re.compile(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{6}\+00:00")


def tool_calls(ids: dict[int, str]) -> dict[str, tuple[str, dict]]:
    name = CALLS_NAME
    return {
        "call_list_events_defaults": ("list_events", {"event_name": name}),
        "call_list_events_page": (
            "list_events",
            {"event_name": name, "after_seq": 1, "page_size": 1},
        ),
        "call_list_events_empty_page": ("list_events", {"event_name": name, "after_seq": 3}),
        "call_list_events_zero_page_size": ("list_events", {"event_name": name, "page_size": 0}),
        "call_list_events_large_page_size": (
            "list_events",
            {"event_name": name, "page_size": 1000},
        ),
        "call_list_events_negative_after_seq": (
            "list_events",
            {"event_name": name, "after_seq": -5},
        ),
        "call_list_events_huge_after_seq": (
            "list_events",
            {"event_name": name, "after_seq": 2**70},
        ),
        "call_list_events_unknown_name": ("list_events", {"event_name": "golden.none"}),
        "call_list_events_invalid_name": ("list_events", {"event_name": "Golden Calls"}),
        "call_list_events_quoted_integer": ("list_events", {"event_name": name, "after_seq": "1"}),
        "call_list_events_unknown_argument": ("list_events", {"event_name": name, "limit": 1}),
        "call_list_events_wrong_type": ("list_events", {"event_name": name, "after_seq": "later"}),
        "call_list_events_missing_argument": ("list_events", {}),
        "call_get_event": ("get_event", {"event_id": ids[1]}),
        "call_get_event_large": ("get_event", {"event_id": ids[2]}),
        "call_get_event_not_found": ("get_event", {"event_id": "no-such-event"}),
        "call_wait_for_event_found": ("wait_for_event", {"event_name": name}),
        "call_wait_for_event_timeout": (
            "wait_for_event",
            {"event_name": name, "after_seq": 3, "timeout_s": 0},
        ),
        "call_wait_for_event_negative_timeout": (
            "wait_for_event",
            {"event_name": name, "after_seq": 3, "timeout_s": -1},
        ),
        "call_wait_for_event_nan": (
            "wait_for_event",
            {"event_name": name, "timeout_s": float("nan")},
        ),
        "call_wait_for_event_infinity": (
            "wait_for_event",
            {"event_name": name, "timeout_s": float("inf")},
        ),
        "call_wait_for_event_invalid_name": ("wait_for_event", {"event_name": "Golden Calls"}),
        "call_mint_webhook_url": ("mint_webhook_url", {"label": "golden"}),
        "call_mint_webhook_url_invalid_label": ("mint_webhook_url", {"label": "Golden!"}),
        "call_list_event_names": ("list_event_names", {}),
        "call_unknown_tool": ("no_such_tool", {}),
    }


def body_field(raw: bytes, key: str = "body") -> dict:
    try:
        return {key: raw.decode("utf-8")}
    except UnicodeDecodeError:
        return {f"{key}_base64": base64.b64encode(raw).decode()}


def typed(name: str, payload: bytes) -> bytes:
    return b'{"event_name":"' + name.encode() + b'","payload":' + payload + b"}"


def nested(depth: int) -> bytes:
    return b"[" * depth + b"]" * depth


def padded(size: int) -> bytes:
    return b'{"p":"' + b"a" * (size - 8) + b'"}'


def schema_hash(db: Path) -> str:
    # OQ-8, Task 11: (type, name, tbl_name, sql) sorted by (type, name), sql whitespace runs
    # collapsed to one space, NULL as empty; tab-joined, one line per row, each ending in a newline.
    with sqlite3.connect(db) as c:
        rows = c.execute(
            "SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name"
        ).fetchall()
    lines = [
        "\t".join((t, n, tb, re.sub(r"\s+", " ", s) if s is not None else "")) + "\n"
        for t, n, tb, s in rows
    ]
    return hashlib.sha256("".join(lines).encode()).hexdigest()


def raw_request(path: str, headers: list, body: bytes) -> bytes:
    lines = [f"POST {path} HTTP/1.1".encode(), b"host: golden"]
    lines += [k.encode() + b": " + (v if isinstance(v, bytes) else v.encode()) for k, v in headers]
    return b"\r\n".join(lines) + b"\r\n\r\n" + body


def raw_exchange(ip: str, port: int, data: bytes) -> dict:
    # For requests httpx will not send: the body is read to its Content-Length, else to EOF.
    with socket.create_connection((ip, port), timeout=10) as s:
        s.sendall(data)
        buf = b""
        while b"\r\n\r\n" not in buf:
            buf += s.recv(65536)
        head, _, body = buf.partition(b"\r\n\r\n")
        lines = head.decode("latin-1").split("\r\n")
        pairs = (line.split(":", 1) for line in lines[1:])
        headers = {k.strip().lower(): v.strip() for k, v in pairs}
        length = int(headers.get("content-length", -1))
        while length < 0 or len(body) < length:
            chunk = s.recv(65536)
            if not chunk:
                break
            body += chunk
    return {"status": int(lines[0].split()[1]), "headers": recorded(headers), **body_field(body)}


def recorded(headers) -> dict:
    # Starlette builds Allow from a set, so its order differs per process: sorted here.
    out = {h: headers[h] for h in RECORDED_HEADERS if h in headers}
    if "allow" in out:
        out["allow"] = ", ".join(sorted(out["allow"].split(", ")))
    return out


class Recorder:
    def __init__(self, args: argparse.Namespace, tokens: dict[str, str]) -> None:
        self.args, self.tokens = args, tokens
        self.goldens: dict[str, dict] = {}
        self.seed_ids: dict[int, str] = {}
        self.depth: dict[str, int] = {}
        self.cap: dict[str, int] = {}

    def auth(self, kind: str) -> list[bytes]:
        if kind in LITERAL_AUTH:
            return LITERAL_AUTH[kind]
        ok = b"Bearer " + self.tokens["ok"].encode()
        if kind == "lowercase":
            return [b"b" + ok[1:]]
        if kind == "repeated":
            return [ok, ok]
        return [ok] if kind in ("ok", "down") else [b"Bearer " + self.tokens[kind].encode()]

    def send(
        self, ip: str, port: int, method: str, path: str, headers: list, body: bytes, chunked=False
    ) -> dict:
        # No pooled connections: each held connection counts against uvicorn's limit_concurrency.
        with httpx.Client(timeout=60, limits=httpx.Limits(max_keepalive_connections=0)) as c:
            for h in ("accept", "accept-encoding", "user-agent"):
                del c.headers[h]
            content = (body[i : i + 65536] for i in range(0, len(body), 65536)) if chunked else body
            r = c.request(method, f"http://{ip}:{port}{path}", headers=headers, content=content)
        return {
            "status": r.status_code,
            "headers": recorded(r.headers),
            **body_field(r.content),
        }

    def held(self, ip: str, port: int, n: int, fn):
        socks = [socket.create_connection((ip, port), timeout=10) for _ in range(n)]
        time.sleep(0.5)
        try:
            return fn()
        finally:
            for s in socks:
                s.close()
            time.sleep(0.5)

    def http(
        self,
        group: str,
        case: str,
        method: str,
        path: str,
        headers: dict,
        body: str,
        kind: str,
        **kw,
    ) -> dict:
        ip = kw.pop("ip", self.args.main_ip)
        auth = [("authorization", v) for v in self.auth(kind)]
        if kind in RAW_AUTH:
            length = [("content-length", str(len(body.encode())))]
            data = raw_request(path, [*headers.items(), *auth, *length], body.encode())
            send = functools.partial(raw_exchange, ip, MCP_PORT, data)
            kw["raw"] = True
        else:
            send = functools.partial(
                self.send, ip, MCP_PORT, method, path, [*headers.items(), *auth], body.encode()
            )
        held = kw.get("held_connections")
        response = self.held(ip, MCP_PORT, held, send) if held else send()
        request = {
            "method": method,
            "path": path,
            "auth": kind,
            "headers": headers,
            "body": body,
            **kw,
        }
        self.goldens[f"{group}/{case}"] = {"request": request, "response": response}
        return response

    def rpc(
        self, version: str, case: str, rid: int, method: str, params: dict, name=None, ip=None
    ) -> dict:
        headers = {"accept": ACCEPT, "content-type": "application/json"}
        msg = {"jsonrpc": "2.0", "id": rid, "method": method}
        if version in self.args.modern.split():
            meta = {
                "io.modelcontextprotocol/protocolVersion": version,
                "io.modelcontextprotocol/clientCapabilities": {},
                "io.modelcontextprotocol/clientInfo": {"name": "golden", "version": "1"},
            }
            params = {**params, "_meta": meta}
            headers |= {"mcp-protocol-version": version, "mcp-method": method}
            if name is not None:
                headers["mcp-name"] = name
        elif method != "initialize" and version >= "2025-06-18":
            headers["mcp-protocol-version"] = version
        msg["params"] = params
        return self.http(
            version,
            case,
            "POST",
            "/mcp",
            headers,
            json.dumps(msg),
            "ok",
            ip=ip or self.args.main_ip,
        )

    def ingest(
        self, case: str, path: str, body: bytes = b"", headers=JSON, method="POST", **kw
    ) -> dict:
        response = self.send(
            self.args.main_ip, INGEST_PORT, method, path, list(headers), body, kw.get("chunked")
        )
        self.goldens[f"ingest/{case}"] = {
            "request": {
                "method": method,
                "path": path,
                "headers": [
                    [k, v.decode("latin-1") if isinstance(v, bytes) else v] for k, v in headers
                ],
                **body_field(body),
                **kw,
            },
            "response": response,
        }
        return response

    def ingest_raw(self, case: str, path: str, headers: list, body: bytes) -> None:
        response = raw_exchange(self.args.main_ip, INGEST_PORT, raw_request(path, headers, body))
        request = {
            "method": "POST",
            "path": path,
            "headers": headers,
            **body_field(body),
            "raw": True,
        }
        self.goldens[f"ingest/{case}"] = {"request": request, "response": response}

    # Phases, in recording order: seq numbers and stored rows depend on it.

    def seed(self) -> None:
        xff = [*JSON, ("x-forwarded-for", "203.0.113.7")]
        for seq, (case, payload, headers) in enumerate(
            (
                ("typed_object_xff", '{"n":1,"s":"café"}'.encode(), xff),
                ("typed_large_payload", b'{"big":"' + b"x" * 5000 + b'"}', JSON),
                ("typed_array_payload", b"[1,2.5,null,true]", JSON),
            ),
            start=1,
        ):
            r = self.ingest(case, "/hooks", typed(CALLS_NAME, payload), headers)
            self.seed_ids[seq] = json.loads(r["body"])["event_id"]

    def mcp(self) -> None:
        for v in self.args.versions.split():
            if v in self.args.modern.split():
                r = self.rpc(v, "server_discover", 1, "server/discover", {})
            else:
                info = {
                    "protocolVersion": v,
                    "capabilities": {},
                    "clientInfo": {"name": "golden", "version": "1"},
                }
                r = self.rpc(v, "initialize", 1, "initialize", info)
            # A 503 here means the image did not trust the issuer's CA (README "CA trust").
            assert r["status"] == 200, r
            self.rpc(v, "tools_list", 2, "tools/list", {})
            for i, (case, (tool, arguments)) in enumerate(
                tool_calls(self.seed_ids).items(), start=10
            ):
                self.rpc(
                    v, case, i, "tools/call", {"name": tool, "arguments": arguments}, name=tool
                )
            unexpected = {"name": "mint_webhook_url", "arguments": {"label": "golden"}}
            self.rpc(
                v,
                "call_unexpected_error",
                99,
                "tools/call",
                unexpected,
                "mint_webhook_url",
                self.args.full_ip,
            )

    def http_cases(self) -> None:
        init = {
            "protocolVersion": "2025-11-25",
            "capabilities": {},
            "clientInfo": {"name": "golden", "version": "1"},
        }
        body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": init})
        headers = {"accept": ACCEPT, "content-type": "application/json"}
        for kind in REFUSED:
            self.http("http", f"refused_{kind}", "POST", "/mcp", headers, body, kind)
        r = self.http(
            "http", "refused_down", "POST", "/mcp", headers, body, "down", ip=self.args.down_ip
        )
        assert r["status"] == 503, r
        for kind in SERVED:
            self.http("http", f"served_{kind}", "POST", "/mcp", headers, body, kind)
        self.http("http", "healthz", "GET", "/healthz", {}, "", "none")
        self.http(
            "http", "metadata", "GET", "/.well-known/oauth-protected-resource/mcp", {}, "", "none"
        )
        self.http(
            "http",
            "unknown_path",
            "POST",
            "/hooks",
            {"content-type": "application/json"},
            "{}",
            "none",
        )
        # uvicorn's limit_concurrency counts open connections, this request's own included.
        r = self.http(
            "http",
            "connection_cap",
            "POST",
            "/mcp",
            headers,
            body,
            "ok",
            held_connections=MCP_LIMIT - 1,
        )
        assert r["status"] == 503, r

    def mint(self, label: str) -> str:
        args = {"name": "mint_webhook_url", "arguments": {"label": label}}
        msg = json.dumps(
            {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": args}
        ).encode()
        headers = [*JSON, ("accept", ACCEPT), ("authorization", self.auth("ok")[0])]
        r = self.send(self.args.main_ip, MCP_PORT, "POST", "/mcp", headers, msg)
        return re.search(rf"minted\.{label}-[a-z2-7]{{12}}", r["body"]).group(0)

    def max_depth(self, case: str, path: str, build) -> None:
        # Largest accepted payload nesting, by bisection. Probes share one Idempotency-Key: one row.
        def ok(depth: int) -> bool:
            headers = [*JSON, ("idempotency-key", f"depth-probe-{case}")]
            response = self.send(
                self.args.main_ip, INGEST_PORT, "POST", path, headers, build(depth)
            )
            return response["status"] in (200, 201)

        lo, hi = 1, MAX_BODY // 2
        assert ok(lo) and not ok(hi), case
        while hi - lo > 1:
            mid = (lo + hi) // 2
            lo, hi = (mid, hi) if ok(mid) else (lo, mid)
        self.depth[case] = lo
        self.ingest(f"depth_max_{case}", path, build(lo))
        self.ingest(f"depth_over_{case}", path, build(lo + 1))

    def corpus(self) -> None:
        minted = f"/hooks/{self.mint('corpus')}"
        bom = {
            "utf8": codecs.BOM_UTF8,
            "utf16le": codecs.BOM_UTF16_LE,
            "utf16be": codecs.BOM_UTF16_BE,
        }
        bom |= {"utf32le": codecs.BOM_UTF32_LE, "utf32be": codecs.BOM_UTF32_BE}
        codec = {"utf8": "utf-8", "utf16le": "utf-16-le", "utf16be": "utf-16-be"}
        codec |= {"utf32le": "utf-32-le", "utf32be": "utf-32-be"}
        values = {
            "float_1e16": b"1e16",
            "float_1E5": b"1E5",
            "float_negative_zero": b"-0.0",
            "float_0_1": b"0.1",
            "float_1e-07": b"1e-07",
            "float_1e400": b"1e400",
            "int_2_pow_64": b"18446744073709551616",
            "int_below_int64": b"-9223372036854775809",
            "int_4300_digits": b"9" * 4300,
            "int_4301_digits": b"9" * 4301,
            "duplicate_keys": b'{"a":1,"b":2,"a":3}',
            "escapes": rb'"\u0000\u001f\u007f\"\\\/\b\f\n\r\t"',
            "raw_control": b'"a\x01b"',
            "non_ascii": '{"s":"café ü 😀 中文"}'.encode(),
            "escaped_surrogate_pair": rb'"\ud83d\ude00"',
            "lone_high_surrogate": rb'"\ud800"',
            "lone_low_surrogate": rb'"\udfff"',
            "encoded_surrogate": b'"\xed\xa0\x80"',
            "invalid_utf8": b'"\xff"',
            **{f"{e}_bom": bom[e] + f'{{"enc":"{e}","s":"é"}}'.encode(codec[e]) for e in codec},
            **{e: f'{{"enc":"{e}","s":"é"}}'.encode(codec[e]) for e in codec if e != "utf8"},
            "empty": b"",
            "whitespace": b" \t\r\n",
            "whitespace_around": b' {"a": 1} \n',
            "nan_token": b"NaN",
            "infinity_token": b"[Infinity]",
            "negative_infinity_token": b"-Infinity",
            "null": b"null",
            "cap_exact": padded(MAX_BODY),
            "cap_plus_one": padded(MAX_BODY + 1),
        }
        for case, body in values.items():
            self.ingest(case, minted, body)
        self.ingest("chunked_over_cap", minted, padded(MAX_BODY + 1), chunked=True)
        self.ingest_raw(
            "content_length_non_digit",
            minted,
            [("content-type", "application/json"), ("content-length", "1x")],
            b"{}",
        )
        self.max_depth("minted", minted, nested)

        name = CORPUS_NAME
        envelopes = {
            "typed_not_object": b"[1]",
            "typed_missing_name": b'{"payload":1}',
            "typed_name_not_string": b'{"event_name":1,"payload":1}',
            "typed_name_uppercase": typed("Golden.corpus", b"1"),
            "typed_name_128": typed("g" * 128, b"1"),
            "typed_name_129": typed("g" * 129, b"1"),
            "typed_minted_prefix": typed("minted.corpus", b"1"),
            "typed_missing_payload": b'{"event_name":"golden.corpus"}',
            "typed_payload_null": typed(name, b"null"),
            "typed_invalid_json": b"{",
            "typed_cap_plus_one": typed(name, padded(MAX_BODY + 1 - len(typed(name, b"")))),
        }
        for case, body in envelopes.items():
            self.ingest(case, "/hooks", body)
        self.max_depth("typed", "/hooks", lambda depth: typed(name, nested(depth)))

        xff = {
            "xff_ipv4": ["203.0.113.9"],
            "xff_ipv6": ["2001:db8::1"],
            "xff_ipv6_expanded": ["2001:0DB8:0000:0000:0000:0000:0000:0002"],
            "xff_ipv4_mapped": ["::ffff:192.0.2.1"],
            "xff_zone": ["fe80::1%eth0"],
            "xff_garbage": ["not-an-ip"],
            "xff_list": ["203.0.113.11, 198.51.100.1"],
            "xff_list_spaces": ["203.0.113.13 , 198.51.100.4"],
            "xff_two_headers": ["203.0.113.12", "198.51.100.2"],
            "xff_lone_comma": [","],
        }
        for case, forwarded in xff.items():
            headers = [*JSON, *[("x-forwarded-for", v) for v in forwarded]]
            self.ingest(case, "/hooks", typed(name, b"1"), headers)
        # h11 strips a value's leading and trailing whitespace on both sides: raw socket.
        body = typed(name, b"1")
        spaced = [("x-forwarded-for", "  203.0.113.10  "), ("content-length", str(len(body)))]
        self.ingest_raw("xff_spaces", "/hooks", [*JSON, *spaced], body)

        key = [("idempotency-key", "k" * 255)]
        self.ingest("idempotency_255", "/hooks", typed(name, b"1"), [*JSON, *key])
        self.ingest("idempotency_255_repeat", "/hooks", typed(name, b"2"), [*JSON, *key])
        self.ingest(
            "idempotency_256", "/hooks", typed(name, b"1"), [*JSON, ("idempotency-key", "k" * 256)]
        )
        self.ingest(
            "idempotency_256_invalid_body", "/hooks", b"{", [*JSON, ("idempotency-key", "k" * 256)]
        )
        self.ingest(
            "idempotency_empty", "/hooks", typed(name, b"1"), [*JSON, ("idempotency-key", "")]
        )
        self.ingest(
            "idempotency_latin1",
            "/hooks",
            typed(name, b"1"),
            [*JSON, ("idempotency-key", b"caf\xe9")],
        )

        self.ingest("minted_unknown", "/hooks/minted.ghost-abcdefghijkl", b"{}")
        self.ingest("minted_unknown_invalid_body", "/hooks/minted.ghost-abcdefghijkl", b"not json")
        self.ingest_raw(
            "minted_unknown_declared_over_cap",
            "/hooks/minted.ghost-abcdefghijkl",
            [("content-type", "application/json"), ("content-length", str(MAX_BODY + 1))],
            b"",
        )
        self.ingest("minted_invalid_name", "/hooks/Golden", b"{}")
        self.ingest("minted_typed_name", f"/hooks/{CALLS_NAME}", b"{}")
        self.ingest("get_hooks", "/hooks", method="GET", headers=[])
        self.ingest("get_minted", minted, method="GET", headers=[])
        self.ingest("post_healthz", "/healthz", b"{}")
        self.ingest("unknown_path", "/nope", b"{}")
        self.ingest("mcp_path", "/mcp", b"{}")
        self.ingest("trailing_slash", "/hooks/", typed(name, b"1"))
        self.ingest("healthz", "/healthz", method="GET", headers=[])
        for n in (INGEST_LIMIT - 2, INGEST_LIMIT - 1):
            case = f"connections_{n}_open"
            send = functools.partial(
                self.ingest, case, "/hooks", typed(name, b"1"), held_connections=n
            )
            self.cap[case] = self.held(self.args.main_ip, INGEST_PORT, n, send)["status"]


def wait_healthy(ip: str) -> None:
    for _ in range(100):
        try:
            if all(
                httpx.get(f"http://{ip}:{p}/healthz", timeout=1).status_code == 200
                for p in (MCP_PORT, INGEST_PORT)
            ):
                return
        except httpx.HTTPError:
            pass
        time.sleep(0.2)
    raise SystemExit(f"{ip}: listeners did not become healthy")


def normalise(goldens: dict, events: list[tuple], minted: list[tuple]) -> dict:
    # Volatile values become placeholders by rule (README "Normalisation").
    subs = []
    for seq, event_id, received_at in events:
        subs += [(event_id, f"{{{{event_id:{seq}}}}}"), (received_at, f"{{{{received_at:{seq}}}}}")]
    for name, label, expires_at in minted:
        subs += [(name, f"minted.{label}-{{{{suffix}}}}"), (expires_at, "{{expires_at}}")]

    def walk(value):
        if isinstance(value, str):
            for old, new in subs:
                value = value.replace(old, new)
            return value
        if isinstance(value, list):
            return [walk(v) for v in value]
        if isinstance(value, dict):
            return {k: walk(v) for k, v in value.items()}
        return value

    return walk(goldens)


def main() -> None:
    p = argparse.ArgumentParser()
    for opt in ("goldens", "legacy", "work", "tokens", "image", "revision", "versions", "modern"):
        p.add_argument(f"--{opt}", required=True)
    for role in ("main", "full", "down"):
        p.add_argument(f"--{role}", required=True)
        p.add_argument(f"--{role}-ip", required=True)
    args = p.parse_args()
    for ip in (args.main_ip, args.full_ip, args.down_ip):
        wait_healthy(ip)
    tokens_file = Path(args.tokens)
    while not tokens_file.exists():
        time.sleep(0.2)
    tokens = json.loads(tokens_file.read_text())
    # A write fails after start: the full container's tmpfs is filled (README "Unexpected error").
    fill = subprocess.run(
        ["docker", "exec", "-u", "10001", args.full, "sh", "-c", "cat /dev/zero > /data/fill"]
    )
    assert fill.returncode != 0

    r = Recorder(args, tokens)
    r.seed()
    r.mcp()
    r.http_cases()
    r.corpus()

    subprocess.run(["docker", "stop", "-t", "10", args.main], check=True, stdout=subprocess.DEVNULL)
    db = Path(args.work) / "events.db"
    subprocess.run(["docker", "cp", f"{args.main}:/data/events.db", str(db)], check=True)
    with sqlite3.connect(db) as c:
        assert c.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
        events = c.execute("SELECT seq, event_id, received_at FROM events ORDER BY seq").fetchall()
        minted = c.execute(
            "SELECT event_name, label, expires_at FROM minted_urls ORDER BY event_name"
        ).fetchall()
        stored = {
            row[0]: dict(
                zip(
                    ("payload", "payload_bytes", "source_ip", "idempotency_key"),
                    row[1:],
                    strict=True,
                )
            )
            for row in c.execute(
                "SELECT event_id, payload, payload_bytes, source_ip, idempotency_key FROM events"
            )
        }
    for key, golden in r.goldens.items():
        if key.startswith("ingest/"):
            response = golden["response"]
            event_id = (
                json.loads(response["body"]).get("event_id")
                if response["status"] in (200, 201)
                else None
            )
            golden["stored"] = stored[event_id] if event_id else None

    goldens = normalise(r.goldens, events, minted)
    out = Path(args.goldens)
    for key, golden in sorted(goldens.items()):
        text = json.dumps(golden, indent=2) + "\n"
        assert not UUID_RE.search(text) and not ISO_RE.search(text), key
        assert not any(t in text for t in tokens.values()), key
        (out / key).parent.mkdir(parents=True, exist_ok=True)
        (out / f"{key}.json").write_text(text)
    (out / "SOURCE").write_text(f"image {args.image}\nrevision {args.revision}\n")
    fixture = Path(args.legacy) / f"events-{schema_hash(db)[:12]}.db"
    fixture.parent.mkdir(parents=True, exist_ok=True)
    fixture.write_bytes(db.read_bytes())
    print(
        json.dumps(
            {
                "fixture": fixture.name,
                "depth": r.depth,
                "ingest_connections": r.cap,
                "cases": len(goldens),
            }
        )
    )


if __name__ == "__main__":
    main()

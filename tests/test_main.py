import asyncio
import json
import logging
import os
import signal
import socket
import sqlite3
import subprocess
import sys
import time

import httpx
import pytest

from webhooks_mcp.config import Settings
from webhooks_mcp.constants import INGEST_MAX_CONCURRENT_REQUESTS, MAX_CONCURRENT_REQUESTS
from webhooks_mcp.main import StoreOpenError, cli, run
from webhooks_mcp.store import EventStore

pytest_plugins = ["mcp_fixtures"]

MCP_HEADERS = {"Accept": "application/json, text/event-stream", "Content-Type": "application/json"}
GOOD = {"MCP_AUTH_KEY": "k" * 40, "INGEST_BASE_URLS": '{"default": "https://h.example"}'}


def _free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


@pytest.fixture
def ports() -> tuple[int, int]:
    mcp, ingest = _free_port(), _free_port()
    while ingest == mcp:
        ingest = _free_port()
    return mcp, ingest


@pytest.fixture
async def running(settings, ports):
    ready = asyncio.Event()
    task = asyncio.create_task(
        run(settings, mcp_port=ports[0], ingest_port=ports[1], host="127.0.0.1", ready=ready)
    )
    waiter = asyncio.create_task(ready.wait())
    await asyncio.wait({task, waiter}, timeout=10, return_when=asyncio.FIRST_COMPLETED)
    waiter.cancel()
    if task.done():
        task.result()
    assert ready.is_set()
    yield task
    if not task.done():
        task.cancel()
    await asyncio.gather(task, return_exceptions=True)


async def _call(client, port, auth, name, args, id_=2):
    body = {
        "jsonrpc": "2.0",
        "id": id_,
        "method": "tools/call",
        "params": {"name": name, "arguments": args},
    }
    r = await client.post(
        f"http://127.0.0.1:{port}/mcp", json=body, headers={**MCP_HEADERS, **auth}
    )
    assert r.status_code == 200, r.text
    return r.json()["result"]["structuredContent"]


async def test_both_listeners_serve_and_share_the_store(running, ports, auth):
    mcp_port, ingest_port = ports
    async with httpx.AsyncClient() as c:
        for port in ports:
            assert (await c.get(f"http://127.0.0.1:{port}/healthz")).status_code == 200
        r = await c.post(
            f"http://127.0.0.1:{ingest_port}/hooks",
            json={"event_name": "orders.new", "payload": {"n": 1}},
        )
        assert r.status_code == 201
        got = await _call(c, mcp_port, auth, "get_event", {"event_id": r.json()["event_id"]})
        assert got["payload"] == {"n": 1}
        assert (await c.post(f"http://127.0.0.1:{mcp_port}/hooks", json={})).status_code == 404
        assert (await c.post(f"http://127.0.0.1:{ingest_port}/mcp", json={})).status_code == 404
        unauth = await c.post(f"http://127.0.0.1:{mcp_port}/mcp", json={}, headers=MCP_HEADERS)
        assert unauth.status_code == 401
    running.cancel()
    await asyncio.wait_for(asyncio.gather(running, return_exceptions=True), 5)
    assert running.done()


async def test_wait_for_event_wakes_across_listeners(running, ports, auth):
    mcp_port, ingest_port = ports
    async with httpx.AsyncClient(timeout=10) as c:
        waiting = asyncio.create_task(
            _call(c, mcp_port, auth, "wait_for_event", {"event_name": "a.b", "timeout_s": 10})
        )
        await asyncio.sleep(0.3)
        start = time.monotonic()
        r = await c.post(
            f"http://127.0.0.1:{ingest_port}/hooks", json={"event_name": "a.b", "payload": {"x": 1}}
        )
        assert r.status_code == 201
        result = await asyncio.wait_for(waiting, 2)
        assert time.monotonic() - start < 2
        assert [e["payload"] for e in result["events"]] == [{"x": 1}]


async def test_shutdown_with_a_wait_in_flight_is_prompt(running, ports, auth):
    async with httpx.AsyncClient(timeout=30) as c:
        waiting = asyncio.create_task(
            _call(c, ports[0], auth, "wait_for_event", {"event_name": "a.b", "timeout_s": 25})
        )
        await asyncio.sleep(0.3)
        running.cancel()
        await asyncio.wait_for(asyncio.gather(running, return_exceptions=True), 8)
        waiting.cancel()
        await asyncio.gather(waiting, return_exceptions=True)


async def test_run_refuses_to_start_when_store_cannot_open(settings, tmp_path):
    blocker = tmp_path / "file"
    blocker.write_text("x")
    bad = type(settings)(settings.mcp_auth_key, settings.ingest_base_urls, blocker / "sub")
    with pytest.raises(StoreOpenError, match="DATA_DIR"):
        await run(bad, mcp_port=_free_port(), ingest_port=_free_port(), host="127.0.0.1")


async def test_run_fails_and_closes_store_when_a_port_is_taken(settings, ports):
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        s.listen()
        taken = s.getsockname()[1]
        with pytest.raises(RuntimeError, match=str(taken)):
            await asyncio.wait_for(
                run(settings, mcp_port=taken, ingest_port=ports[1], host="127.0.0.1"), 10
            )


async def test_sweep_runs_at_start_and_periodically(settings, ports, monkeypatch):
    calls = []

    async def fake_sweep(self):
        calls.append(1)

    monkeypatch.setattr("webhooks_mcp.store.EventStore.sweep", fake_sweep)
    monkeypatch.setattr("webhooks_mcp.main.SWEEP_INTERVAL_SECONDS", 0.05)
    ready = asyncio.Event()
    task = asyncio.create_task(
        run(settings, mcp_port=ports[0], ingest_port=ports[1], host="127.0.0.1", ready=ready)
    )
    await asyncio.wait_for(ready.wait(), 10)
    await asyncio.sleep(0.4)
    task.cancel()
    await asyncio.gather(task, return_exceptions=True)
    assert len(calls) >= 3


def _cli(env, **kw):
    full = {"PATH": os.environ["PATH"], **env}
    return subprocess.run(
        [sys.executable, "-m", "webhooks_mcp.main"],
        env=full,
        capture_output=True,
        text=True,
        timeout=20,
        **kw,
    )


@pytest.mark.parametrize(
    ("env", "var"),
    [
        ({}, "MCP_AUTH_KEY"),
        ({**GOOD, "INGEST_BASE_URLS": "x"}, "INGEST_BASE_URLS"),
        ({**GOOD, "AUTH_MODE": "bogus"}, "AUTH_MODE"),
    ],
)
def test_cli_exits_2_naming_variable_on_bad_env(env, var):
    p = _cli(env)
    assert p.returncode == 2 and var in p.stderr
    assert len(p.stderr.strip().splitlines()) == 1
    assert GOOD["MCP_AUTH_KEY"] not in p.stderr


def test_cli_exits_2_on_unwritable_data_dir(tmp_path):
    blocker = tmp_path / "file"
    blocker.write_text("x")
    p = _cli({**GOOD, "DATA_DIR": str(blocker / "data")})
    assert p.returncode == 2 and "DATA_DIR" in p.stderr
    assert len(p.stderr.strip().splitlines()) == 1


def test_cli_exits_2_on_missing_data_dir(tmp_path):
    p = _cli({**GOOD, "DATA_DIR": str(tmp_path / "nope")})
    assert p.returncode == 2 and "DATA_DIR" in p.stderr


@pytest.mark.skipif(os.geteuid() == 0, reason="root ignores directory permissions")
def test_cli_exits_2_on_read_only_data_dir(tmp_path):
    ro = tmp_path / "ro"
    ro.mkdir(mode=0o500)
    p = _cli({**GOOD, "DATA_DIR": str(ro)})
    assert p.returncode == 2 and "DATA_DIR" in p.stderr


def test_process_logs_json_lines_never_contain_the_key_and_exits_0_on_sigterm(tmp_path):
    mcp, ingest = _free_port(), _free_port()
    env = {
        "PATH": os.environ["PATH"],
        **GOOD,
        "DATA_DIR": str(tmp_path),
    }
    code = (
        "import asyncio,sys;from webhooks_mcp.main import _setup_logging, run;"
        "from webhooks_mcp.config import Settings;_setup_logging();"
        f"asyncio.run(run(Settings.from_env(), {mcp}, {ingest}, '127.0.0.1'))"
    )
    proc = subprocess.Popen(
        [sys.executable, "-c", code],
        env=env,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            try:
                if httpx.get(f"http://127.0.0.1:{ingest}/healthz").status_code == 200:
                    break
            except httpx.TransportError:
                time.sleep(0.05)
        key = GOOD["MCP_AUTH_KEY"]
        auth = {"Authorization": f"Bearer {key}", "X-Secret-Header": "s3cret-header-value"}
        body = {"jsonrpc": "2.0", "id": 1, "method": "ping"}
        httpx.post(f"http://127.0.0.1:{mcp}/mcp", json=body, headers={**MCP_HEADERS, **auth})
        httpx.post(
            f"http://127.0.0.1:{ingest}/hooks",
            json={"event_name": "a.b", "payload": {"a": 1}},
            headers=auth,
        )
    finally:
        proc.send_signal(signal.SIGTERM)
        out, err = proc.communicate(timeout=10)
    assert proc.returncode == 0, err
    assert key not in out and key not in err and "s3cret-header-value" not in out + err
    lines = [json.loads(line) for line in out.splitlines()]
    assert lines and all({"time", "level", "logger", "message"} <= set(x) for x in lines)


@pytest.fixture
def held_inserts(monkeypatch):
    gate, arrived = asyncio.Event(), asyncio.Event()
    real_insert = EventStore.insert

    async def held_insert(self, *args):
        arrived.set()
        await gate.wait()
        return await real_insert(self, *args)

    monkeypatch.setattr(EventStore, "insert", held_insert)
    return gate, arrived


async def test_ingest_listener_has_its_own_lower_concurrency_limit(held_inserts, running, ports):
    gate, arrived = held_inserts
    n = INGEST_MAX_CONCURRENT_REQUESTS + 8
    body = {"event_name": "a.b", "payload": 1}
    limits = httpx.Limits(max_connections=n, max_keepalive_connections=0)
    async with httpx.AsyncClient(timeout=10, limits=limits) as c:
        url = f"http://127.0.0.1:{ports[1]}/hooks"
        posts = []
        for _ in range(n):  # one at a time, so each request sees the ones already in flight
            arrived.clear()
            posts.append(asyncio.create_task(c.post(url, json=body)))
            arrival = asyncio.create_task(arrived.wait())
            await asyncio.wait({posts[-1], arrival}, timeout=5, return_when=asyncio.FIRST_COMPLETED)
            arrival.cancel()
        gate.set()
        codes = [r.status_code for r in await asyncio.gather(*posts)]
    assert set(codes) == {201, 503}
    assert codes.count(201) <= INGEST_MAX_CONCURRENT_REQUESTS < MAX_CONCURRENT_REQUESTS


async def _full_disk(self):
    raise sqlite3.OperationalError("database or disk is full")


async def test_run_reports_a_failed_startup_sweep_as_store_error(settings, ports, monkeypatch):
    monkeypatch.setattr("webhooks_mcp.store.EventStore.sweep", _full_disk)
    with pytest.raises(StoreOpenError, match="^startup sweep failed: database or disk is full$"):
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
    assert exit_.value.code == 2
    assert err == ["error: startup sweep failed: database or disk is full"]


def _oauth_settings(tmp_path) -> Settings:
    issuer, resource = "https://auth.example", "https://wm.example/mcp"
    return Settings(None, {"default": "https://h.example"}, tmp_path, "oauth", issuer, resource)


async def _start(settings, ports) -> asyncio.Task:
    ready = asyncio.Event()
    task = asyncio.create_task(
        run(settings, mcp_port=ports[0], ingest_port=ports[1], host="127.0.0.1", ready=ready)
    )
    await asyncio.wait_for(ready.wait(), 10)
    return task


async def _stop(task: asyncio.Task) -> None:
    task.cancel()
    await asyncio.wait_for(asyncio.gather(task, return_exceptions=True), 8)


def _outcome_lines(caplog) -> list[str]:
    return [m for r in caplog.records if (m := r.getMessage()).startswith("mcp auth outcomes:")]


async def test_outcome_line_at_shutdown(tmp_path, ports, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    task = await _start(_oauth_settings(tmp_path), ports)
    url = f"http://127.0.0.1:{ports[0]}/mcp"
    async with httpx.AsyncClient() as c:
        assert (await c.post(url, json={}, headers=MCP_HEADERS)).status_code == 401
        basic = {**MCP_HEADERS, "Authorization": "Basic x"}
        assert (await c.post(url, json={}, headers=basic)).status_code == 401
    assert _outcome_lines(caplog) == []
    await _stop(task)
    assert _outcome_lines(caplog) == [
        "mcp auth outcomes: served=0 scope_missing=0 no_reader_group=0 invalid=1 missing=1 "
        "issuer_unavailable=0"
    ]


async def test_outcome_line_is_logged_periodically(tmp_path, ports, monkeypatch, caplog):
    caplog.set_level(logging.INFO, logger="webhooks_mcp")
    monkeypatch.setattr("webhooks_mcp.main.OUTCOME_LOG_SECONDS", 0.05)
    task = await _start(_oauth_settings(tmp_path), ports)
    await asyncio.sleep(0.4)
    periodic = len(_outcome_lines(caplog))
    await _stop(task)
    assert periodic >= 3 and len(_outcome_lines(caplog)) > periodic


async def test_static_mode_logs_no_outcome_line(settings, ports, monkeypatch, caplog):
    caplog.set_level(logging.DEBUG)
    monkeypatch.setattr("webhooks_mcp.main.OUTCOME_LOG_SECONDS", 0.05)
    task = await _start(settings, ports)
    async with httpx.AsyncClient() as c:
        r = await c.post(f"http://127.0.0.1:{ports[0]}/mcp", json={}, headers=MCP_HEADERS)
        assert r.status_code == 401
    await asyncio.sleep(0.2)
    await _stop(task)
    assert _outcome_lines(caplog) == []

# Legacy schema history

Every `_SCHEMA` that `src/webhooks_mcp/store.py` has held, and the `sqlite_master` hash a database made by that
commit's `EventStore.open` carries. The importer accepts only these hashes (plan OQ-8, Task 11).

## Hash

SHA-256 over the rows of `SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name`:

- in `sql`, each run of whitespace becomes one space; a NULL `sql` (an autoindex) is the empty string;
- the four fields are joined by a tab, and each row ends with `\n`;
- `hash12` is the first 12 hex digits.

`record.py#schema_hash` computes it. The normalised text of the one hash so far (tabs shown as `<TAB>`):

```
index <TAB> events_name_seq <TAB> events <TAB> CREATE INDEX events_name_seq ON events (event_name, seq)
index <TAB> events_received <TAB> events <TAB> CREATE INDEX events_received ON events (received_at)
index <TAB> sqlite_autoindex_events_1 <TAB> events <TAB> 
index <TAB> sqlite_autoindex_events_2 <TAB> events <TAB> 
index <TAB> sqlite_autoindex_minted_urls_1 <TAB> minted_urls <TAB> 
table <TAB> events <TAB> events <TAB> CREATE TABLE events ( seq INTEGER PRIMARY KEY AUTOINCREMENT, event_id TEXT NOT NULL UNIQUE, event_name TEXT NOT NULL, payload TEXT NOT NULL, payload_bytes INTEGER NOT NULL, received_at TEXT NOT NULL, source_ip TEXT, idempotency_key TEXT, UNIQUE (event_name, idempotency_key) )
table <TAB> minted_urls <TAB> minted_urls <TAB> CREATE TABLE minted_urls ( event_name TEXT PRIMARY KEY, label TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL )
table <TAB> sqlite_sequence <TAB> sqlite_sequence <TAB> CREATE TABLE sqlite_sequence(name,seq)
```

Full hash: `4e2830748efd6d71114439af52b52d505f20a5ddf8b572ae690519b928f02dc7`.

## Commits

Every commit on `origin/main` that changed `store.py` (`git log origin/main -- src/webhooks_mcp/store.py`; the
clone is complete, not shallow). The `_SCHEMA` text is byte-identical in all ten. A database was made with each one's
own `EventStore.open`, and each gave the same hash.

| Commit | Date | Subject | hash12 |
|---|---|---|---|
| `46d9fbc` | 2026-11-11 | feat: event store with retention, idempotency and wait | `4e2830748efd` |
| `cab07e4` | 2026-11-11 | fix: serialise store writes in the worker thread, roll back failed transactions | `4e2830748efd` |
| `1621a5f` | 2026-11-11 | feat: run both listeners with retention sweep | `4e2830748efd` |
| `dc7fe7f` | 2026-11-11 | fix: bound the store on insert by per-name cap and global byte budget | `4e2830748efd` |
| `c2cd7df` | 2026-11-11 | fix: keep in-flight ingest requests small while they wait for the writer | `4e2830748efd` |
| `0c5b56d` | 2026-11-11 | fix: read only inlinable payloads in lists and waits; cap list_event_names | `4e2830748efd` |
| `696d86d` | 2026-11-11 | fix: charge a fixed per-row overhead against the store byte budget | `4e2830748efd` |
| `8f1e84a` | 2026-11-15 | fix: move literal caps into constants and close constitution doc-lies | `4e2830748efd` |
| `0678259` | 2026-12-09 | refactor: move utcnow to a neutral clock module | `4e2830748efd` |
| `8ab9de3` | 2026-12-09 | refactor: derive payload_truncated from the store's inline result | `4e2830748efd` |
| `c425368` (image) | 2026-12-09 | the preparatory release, by digest in `../goldens/SOURCE` | `4e2830748efd` |

The last row is the image `record.sh` ran, whose `org.opencontainers.image.revision` label is `c425368`. Its
`store.py` is `8ab9de3`'s.

## Fixtures

| File | hash12 | Made by |
|---|---|---|
| `events-4e2830748efd.db` | `4e2830748efd` | the preparatory image, during the golden recording: its volume after a clean stop |

There is one distinct hash, so there is one fixture. The recorded volume takes the name, because the image's own
`EventStore.open` made it and it holds the synthetic corpus. Its contents:
- 48 events, `seq` 1 to 48, and `sqlite_sequence` 48;
- 6 minted URLs;
- `auto_vacuum` INCREMENTAL;
- WAL mode.

The file is in WAL mode, so opening it creates `-wal` and `-shm` beside it. Tests copy it to a temporary directory
first.

## Reproduce

From a complete clone, for each commit above (Python 3.13; `store.py` needs only the standard library):

```bash
git archive "$commit" src/webhooks_mcp | tar -x -C "$dir"
python3 -I - "$dir/src" "$dir/events.db" <<'EOF'
import asyncio, hashlib, re, sqlite3, sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from webhooks_mcp.store import EventStore

async def make(path):
    store = EventStore(Path(path))
    await store.open()
    await store.close()

asyncio.run(make(sys.argv[2]))
rows = sqlite3.connect(sys.argv[2]).execute(
    "SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name").fetchall()
text = "".join("\t".join((t, n, tb, re.sub(r"\s+", " ", s) if s is not None else "")) + "\n"
               for t, n, tb, s in rows)
print(hashlib.sha256(text.encode()).hexdigest())
EOF
```

A new `_SCHEMA` on `release/legacy` before cutover adds a row here and a fixture, made the same way.

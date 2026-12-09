---
# tenantkit: generated, do not edit
name: add-migration
description: Write a tenant-kit tenant's database migration - the next numbered SQL file in the dialect of tenantkit.yaml's store (SQLite or PostgreSQL) - and prove it applies. Use when a tenant needs a new table, column or index, or any other change to its schema.
---

# Add a migration

The tenant's schema is the numbered SQL files in `api/internal/store/migrations/`, embedded in the API. At every
start (and in every test that opens a database through `migrations.Run`) the kit applies its own stream first, then
each tenant file above the stored version, one transaction per file, then the role migration from
`api/acl/roles.yaml`. `<name>-api migrate` applies them without serving.

## Rules

- Name the file `NNNN_<what>.sql`, the next number after the highest one: `0002_item_notes.sql`. A gap or two files
  with one number are refused at start.
- A merged migration is never edited, renamed or removed: databases have applied it. Fix it with a new one.
- Write in the dialect of `store` in `tenantkit.yaml`. Only that dialect runs; there is no second copy to keep.
- Never insert a user, an assignment or anything that names a person. Roles come from `roles.yaml`; people are
  created on the running service.
- Never alter a table the kit's stream creates (such as `users`, `sessions` or `roles`), or create one with the same
  name.
- Instants are unix seconds in an integer column (`INTEGER` in SQLite, `BIGINT` in PostgreSQL).

## Steps

1. **Write the file** in `api/internal/store/migrations/`.

   With `store: sqlite`, tables are `STRICT`:

   ```sql
   CREATE TABLE item_notes (
   	id         TEXT PRIMARY KEY,
   	item_id    TEXT NOT NULL REFERENCES items (id) ON DELETE CASCADE,
   	body       TEXT NOT NULL,
   	created_at INTEGER NOT NULL
   ) STRICT;
   CREATE INDEX item_notes_item ON item_notes (item_id, created_at);
   ```

   With `store: postgres`, compare text bytewise where order or uniqueness matters (the server's collation is not
   fixed), and keep no session state:

   ```sql
   CREATE TABLE item_notes (
   	id         TEXT COLLATE "C" PRIMARY KEY,
   	item_id    TEXT COLLATE "C" NOT NULL REFERENCES items (id) ON DELETE CASCADE,
   	body       TEXT NOT NULL,
   	created_at BIGINT NOT NULL
   );
   CREATE INDEX item_notes_item ON item_notes (item_id, created_at);
   ```

2. **Queries** go in `api/internal/store/`: `?` parameters for SQLite, `$1` for PostgreSQL, written through
   `db.Writer()` and read through `db.Reader()`.

3. **Test** the queries through the service (the `add-rpc` skill): `newEnv` in
   `api/internal/service/service_test.go` opens a fresh database and runs every migration, so a broken file fails
   there. With PostgreSQL, `go test` needs `TENANTKIT_TEST_POSTGRES` naming a server whose role may create databases;
   without it the database tests skip, and under CI they fail.

## The one-time import

A tenant replacing an older service imports its SQLite database once (`store: sqlite` only; with `postgres` the API
refuses `IMPORT_FROM` and `IMPORT_FILE` at start):

- `IMPORT_FROM` is the directory of the legacy file, mounted read-only; `IMPORT_FILE` its name (default `<name>.db`,
  the kit's). Unset `IMPORT_FROM` imports nothing.
- On every start (`serve`, `admin`, `migrate`) a guard refuses when `DATA_DIR` holds a `<name>.db` with tables but no
  `tenantkit_schema_version`, or a file named `IMPORT_FILE` when that differs from the kit's. Other files (such as
  `*.pre-restore` copies) are ignored.
- `api/internal/legacy/import.go` is yours: `New` returns your `importer.Source` (`Identify`, `PreFlight`, `Import`,
  `Check`). The default, `importer.NoSource`, refuses with `no_importer`.
- With `IMPORT_FROM` set and no marker, `serve` migrates the empty database, needs three times the source plus 64 MiB
  free, copies the source, checks its integrity, identifies it, then runs `Import` and `Check` in one transaction
  that writes the marker only if both pass; tasks and listeners start after. A refusal keeps the process up: every
  kit listener answers only `/healthz`, 503 `{"status":"unavailable","reason":"<code>"}`. The codes are
  `source_missing`, `source_changed`, `source_unknown`, `integrity`, `low_disk` (the next start tries again),
  `check_failed`, `crashed_twice` and `no_importer`. While an import is pending, `admin` and plain `migrate` refuse.
- `<name>-api migrate --import-status` prints "marker present" or "no marker"; it reads only `DATA_DIR`, writes nothing
  and needs no `IMPORT_FROM`. `<name>-api migrate --import-check` runs the checks and your `PreFlight` without
  importing and prints the problems by id; `<name>-api migrate --import` runs the whole import and stops before tasks
  and listeners. Each takes one flag alone. An image older than kit v1.1 ignores the flags and runs plain migrations,
  so run them only on an image you know is newer.

```sh
IMPORT_FROM=/legacy <name>-api migrate --import-check
<name>-api migrate --import-status
```

## Check

```sh
go vet ./...
go test -race ./...
```

Both pass, and the run applied the new file: a test that reads or writes the new table passes.

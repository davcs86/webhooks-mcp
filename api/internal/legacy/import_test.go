package legacy_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/acl"
	"github.com/davcs86/homelab-tenant-kit/go/importer"
	"github.com/davcs86/homelab-tenant-kit/go/importer/importertest"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"github.com/davcs86/homelab-tenant-kit/go/store/sqlite"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/ingest"
	"github.com/davcs86/webhooks-mcp/api/internal/legacy"
	"github.com/davcs86/webhooks-mcp/api/internal/service"
	"github.com/davcs86/webhooks-mcp/api/internal/store"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
)

// The fixtures and their history are testdata/legacy, made by the preparatory image from synthetic data only.
const (
	fixture   = "../../../testdata/legacy/events-4e2830748efd.db"
	history   = "../../../testdata/legacy/schema-history.md"
	knownHash = "4e2830748efd6d71114439af52b52d505f20a5ddf8b572ae690519b928f02dc7"
	srcFile   = "events.db"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// legacyCopy copies a fixture into a fresh IMPORT_FROM directory and returns that directory.
func legacyCopy(t testing.TB, from string) string {
	t.Helper()
	dir := t.TempDir()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, srcFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// tamper runs statements on the legacy copy in dir, as a legacy writer could have.
func tamper(t testing.TB, dir string, stmts ...string) {
	t.Helper()
	w, r, err := sqlite.Open(context.Background(), filepath.Join(dir, srcFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	for _, s := range stmts {
		if _, err := w.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func kitDB(t testing.TB, dir string) *kitstore.DB {
	t.Helper()
	ctx := context.Background()
	roles, err := acl.LoadRoles(aclfiles.FS, "roles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := kitstore.Open(ctx, kitstore.Config{Driver: "sqlite", DataDir: dir, Name: "webhooks-mcp"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Run(ctx, db, roles); err != nil {
		t.Fatal(err)
	}
	return db
}

// runImport is serve's import: the kit's Run on a migrated kit database, with src as the tenant's importer.
func runImport(t testing.TB, src importer.Source, from string) (*kitstore.DB, importer.Outcome, error) {
	t.Helper()
	dataDir := t.TempDir()
	db := kitDB(t, dataDir)
	out, err := importer.Run(context.Background(), db, importer.Settings{DataDir: dataDir, From: from, File: srcFile}, src, discard)
	return db, out, err
}

// checkOnly is migrate --import-check.
func checkOnly(t testing.TB, from string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := importer.CheckOnly(context.Background(), importer.Settings{DataDir: t.TempDir(), From: from, File: srcFile}, legacy.New(), &out)
	return out.String(), err
}

func refusalCode(err error) string {
	if r := (*importer.Refusal)(nil); errors.As(err, &r) {
		return r.Code
	}
	return fmt.Sprintf("not a refusal: %v", err)
}

func scalar[T any](t testing.TB, db *sql.DB, query string) T {
	t.Helper()
	var v T
	if err := db.QueryRow(query).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

// assertNothingWritten checks a refused import: no marker, and no row in a table Import writes.
func assertNothingWritten(t testing.TB, db *kitstore.DB) {
	t.Helper()
	r := db.Reader()
	if n := scalar[int](t, r, `SELECT count(*) FROM sqlite_schema WHERE name = 'tenantkit_import'`); n != 0 {
		t.Error("the marker table exists")
	}
	for _, q := range []string{`SELECT count(*) FROM events`, `SELECT count(*) FROM minted_urls`,
		`SELECT count(*) FROM sqlite_sequence WHERE name = 'events'`} {
		if n := scalar[int](t, r, q); n != 0 {
			t.Errorf("%s = %d, want 0", q, n)
		}
	}
}

// quoted returns every row of query as SQL literals, which carry each value's type as well as its bytes.
func quoted(t testing.TB, db *sql.DB, query string) [][]string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out [][]string
	for rows.Next() {
		row := make([]string, len(cols))
		ptrs := make([]any, len(cols))
		for i := range row {
			ptrs[i] = &row[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

const (
	quotedEvents = `SELECT quote(seq), quote(event_id), quote(event_name), quote(payload), quote(payload_bytes),
		quote(received_at), quote(source_ip), quote(idempotency_key) FROM events ORDER BY seq`
	quotedMinted = `SELECT quote(event_name), quote(label), quote(created_at), quote(expires_at) FROM minted_urls
		ORDER BY event_name`
)

func openReadOnly(t testing.TB, path string) *sql.DB {
	t.Helper()
	db, err := sqlite.OpenReadOnly(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestEachHistoricalSchemaIsIdentified(t *testing.T) {
	doc, err := os.ReadFile(history)
	if err != nil {
		t.Fatal(err)
	}
	documented := regexp.MustCompile("Full hash: `([0-9a-f]{64})`").FindAllStringSubmatch(string(doc), -1)
	fixtures, err := filepath.Glob("../../../testdata/legacy/events-*.db")
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 || len(fixtures) != len(documented) {
		t.Fatalf("%d fixtures, %d documented hashes; want one fixture per hash", len(fixtures), len(documented))
	}
	var identified []string
	for _, f := range fixtures {
		hash12 := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "events-"), ".db")
		out, err := checkOnly(t, legacyCopy(t, f))
		if err != nil {
			t.Fatalf("%s: %v\n%s", f, err, out)
		}
		first, _, _ := strings.Cut(out, "\n")
		value, ok := strings.CutPrefix(first, "source sqlite_master_sha256 ")
		if !ok || !strings.HasPrefix(value, hash12) {
			t.Fatalf("%s: identified as %q, want sqlite_master_sha256 %s…", f, first, hash12)
		}
		identified = append(identified, value)
	}
	var want []string
	for _, m := range documented {
		want = append(want, m[1])
	}
	slices.Sort(identified)
	slices.Sort(want)
	if !slices.Equal(identified, want) {
		t.Fatalf("identified %v, schema-history.md documents %v", identified, want)
	}
}

func TestUnknownSchemaRefused(t *testing.T) {
	cases := map[string]func(t *testing.T) string{
		"another service's database": func(t *testing.T) string {
			dir := t.TempDir()
			importertest.Legacy(t, filepath.Join(dir, srcFile), 3)
			return dir
		},
		"an extra index": func(t *testing.T) string {
			dir := legacyCopy(t, fixture)
			tamper(t, dir, `CREATE INDEX events_extra ON events (event_id)`)
			return dir
		},
		"an extra column": func(t *testing.T) string {
			dir := legacyCopy(t, fixture)
			tamper(t, dir, `ALTER TABLE minted_urls ADD COLUMN note TEXT`)
			return dir
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			from := build(t)
			if _, err := checkOnly(t, from); refusalCode(err) != importer.CodeSourceUnknown {
				t.Errorf("check: %v, want %s", err, importer.CodeSourceUnknown)
			}
			db, _, err := runImport(t, legacy.New(), from)
			if refusalCode(err) != importer.CodeSourceUnknown {
				t.Fatalf("import: %v, want %s", err, importer.CodeSourceUnknown)
			}
			assertNothingWritten(t, db)
		})
	}
}

func TestImportCarriesEveryColumnAndTheSequence(t *testing.T) {
	from := legacyCopy(t, fixture)
	// After eviction or a sweep the sequence exceeds MAX(seq).
	tamper(t, from, `UPDATE sqlite_sequence SET seq = 1048 WHERE name = 'events'`)
	db, out, err := runImport(t, legacy.New(), from)
	if err != nil {
		t.Fatal(err)
	}
	want := importer.Counts{"events": 48, "minted_urls": 6, "sqlite_sequence": 1}
	if fmt.Sprint(out.Counts) != fmt.Sprint(want) || len(out.Problems) != 0 {
		t.Fatalf("outcome %v %v, want %v and no problem", out.Counts, out.Problems, want)
	}
	src := openReadOnly(t, filepath.Join(from, srcFile))
	for _, q := range []string{quotedEvents, quotedMinted} {
		got, want := quoted(t, db.Reader(), q), quoted(t, src, q)
		if len(want) == 0 || !slices.EqualFunc(got, want, slices.Equal) {
			t.Errorf("%s: the kit's rows differ from the source's", q)
		}
	}
	if seq := scalar[int64](t, db.Reader(), `SELECT seq FROM sqlite_sequence WHERE name = 'events'`); seq != 1048 {
		t.Errorf("sqlite_sequence = %d, want 1048", seq)
	}
	var kind, value, counts string
	if err := db.Reader().QueryRow(`SELECT source_kind, source_value, counts FROM tenantkit_import`).Scan(&kind, &value, &counts); err != nil {
		t.Fatal(err)
	}
	if kind != "sqlite_master_sha256" || value != knownHash || counts != `{"events":48,"minted_urls":6,"sqlite_sequence":1}` {
		t.Errorf("marker %s %s %s", kind, value, counts)
	}
}

// tampering is the real importer with one change made inside the import's transaction, between Import and Check.
type tampering struct {
	importer.Source
	stmt string
}

func (s tampering) Import(ctx context.Context, tx *sql.Tx, src *sql.DB) error {
	if err := s.Source.Import(ctx, tx, src); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, s.stmt)
	return err
}

func TestCheckFailsOnEachInvariant(t *testing.T) {
	cases := []struct {
		name string
		// written changes what Import wrote; source changes the legacy file before the import.
		written, source string
		code            string
	}{
		{name: "events.seq", written: `UPDATE events SET seq = 2000 WHERE seq = 48`, code: "seq_range"},
		{name: "events.event_id", written: `UPDATE events SET event_id = 'x' WHERE seq = 5`, code: "checksum"},
		{name: "events.event_name", written: `UPDATE events SET event_name = 'other' WHERE seq = 5`, code: "checksum"},
		{name: "events.payload", written: `UPDATE events SET payload = '{"n":2,"s":"café"}' WHERE seq = 1`, code: "checksum"},
		{name: "events.payload length", written: `UPDATE events SET payload = '[]' WHERE seq = 1`, code: "byte_total"},
		{name: "events.payload_bytes", written: `UPDATE events SET payload_bytes = 20 WHERE seq = 1`, code: "byte_total"},
		{name: "events.received_at", written: `UPDATE events SET received_at = '2026-12-09T17:11:53.340829+00:00' WHERE seq = 1`, code: "checksum"},
		{name: "events.source_ip", written: `UPDATE events SET source_ip = NULL WHERE seq = 1`, code: "checksum"},
		{name: "events.idempotency_key", written: `UPDATE events SET idempotency_key = 'k' WHERE seq = 1`, code: "checksum"},
		{name: "events row", written: `DELETE FROM events WHERE seq = 20`, code: "count"},
		{name: "minted_urls.event_name", written: `UPDATE minted_urls SET event_name = 'minted.golden-aaaaaaaaaaaa' WHERE label = 'corpus'`, code: "checksum"},
		{name: "minted_urls.label", written: `UPDATE minted_urls SET label = 'other' WHERE label = 'corpus'`, code: "checksum"},
		{name: "minted_urls.created_at", written: `UPDATE minted_urls SET created_at = expires_at WHERE label = 'corpus'`, code: "checksum"},
		{name: "minted_urls.expires_at", written: `UPDATE minted_urls SET expires_at = created_at WHERE label = 'corpus'`, code: "checksum"},
		{name: "minted_urls row", written: `DELETE FROM minted_urls WHERE label = 'corpus'`, code: "count"},
		{name: "sqlite_sequence.seq", written: `UPDATE sqlite_sequence SET seq = 49 WHERE name = 'events'`, code: "sequence"},
		{name: "source type", source: `UPDATE events SET payload = CAST(payload AS BLOB) WHERE seq = 3`, code: "type"},
		{name: "source bytes", source: `UPDATE events SET payload_bytes = 18 WHERE seq = 3`, code: "bytes"},
		{name: "source time", source: `UPDATE events SET received_at = '2026-12-09 17:11:53' WHERE seq = 3`, code: "time"},
		{name: "source name", source: `UPDATE events SET event_name = 'Golden' WHERE seq = 3`, code: "name"},
		{name: "source json", source: `UPDATE events SET payload = '[1,', payload_bytes = 3 WHERE seq = 3`, code: "json"},
		{name: "source minted name", source: `UPDATE minted_urls SET label = 'other' WHERE label = 'corpus'`, code: "name"},
		{name: "source minted time", source: `UPDATE minted_urls SET expires_at = '2026-12-16' WHERE label = 'corpus'`, code: "time"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			from := legacyCopy(t, fixture)
			src := legacy.New()
			if c.source != "" {
				tamper(t, from, c.source)
			} else {
				src = tampering{Source: src, stmt: c.written}
			}
			db, out, err := runImport(t, src, from)
			if refusalCode(err) != importer.CodeCheckFailed {
				t.Fatalf("import: %v, want %s", err, importer.CodeCheckFailed)
			}
			if !slices.ContainsFunc(out.Problems, func(p importer.Problem) bool { return p.Code == c.code }) {
				t.Errorf("problems %v, want one %s", out.Problems, c.code)
			}
			assertNothingWritten(t, db)
		})
	}
}

func TestPreFlightReportsByID(t *testing.T) {
	from := legacyCopy(t, fixture)
	tamper(t, from,
		`UPDATE events SET payload = CAST(payload AS BLOB) WHERE seq = 2`,
		`UPDATE events SET payload_bytes = 4 WHERE seq = 3`,
		`UPDATE events SET received_at = '2026-12-09T17:11:56Z' WHERE seq = 4`,
		`UPDATE events SET event_name = 'Bad Name' WHERE seq = 5`,
		`UPDATE events SET payload = '{bad', payload_bytes = 4 WHERE seq = 6`,
		`UPDATE events SET event_name = '.x', received_at = '' WHERE seq = 7`,
		`UPDATE minted_urls SET label = 'other' WHERE event_name = 'minted.golden-dzrupgr34ia5'`,
		`UPDATE minted_urls SET created_at = '2026-02-30T00:00:00.000000+00:00' WHERE event_name = 'minted.golden-toe2tpv65fwm'`,
	)
	out, err := checkOnly(t, from)
	if refusalCode(err) != importer.CodeCheckFailed {
		t.Errorf("check: %v, want %s", err, importer.CodeCheckFailed)
	}
	want := "source sqlite_master_sha256 " + knownHash + "\n" +
		"problems: 9\n" +
		"type 2\n" +
		"bytes 3\n" +
		"time 4\n" +
		"name 5\n" +
		"json 6\n" +
		"time 7\n" +
		"name 7\n" +
		"name minted.golden-dzrupgr34ia5\n" +
		"time minted.golden-toe2tpv65fwm\n"
	if out != want {
		t.Errorf("printed:\n%s\nwant:\n%s", out, want)
	}
	clean, err := checkOnly(t, legacyCopy(t, fixture))
	if err != nil || !strings.HasSuffix(clean, "problems: 0\n") {
		t.Errorf("the untouched fixture: %v\n%s", err, clean)
	}
}

// openService opens the service over an imported database, its clock on a day the fixture's minted names are active.
func openService(t testing.TB, db *kitstore.DB) (*service.Service, *store.Events) {
	t.Helper()
	opts := service.Defaults()
	opts.Store.Now = func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) }
	svc := service.New(db, discard)
	if err := svc.Open(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	events, err := store.Open(context.Background(), db, opts.Store)
	if err != nil {
		t.Fatal(err)
	}
	return svc, events
}

func TestNextInsertAfterImportContinuesTheSequence(t *testing.T) {
	for _, c := range []struct {
		name     string
		sequence string
		want     int64
	}{
		{"sequence at MAX(seq)", "", 49},
		{"sequence above MAX(seq)", `UPDATE sqlite_sequence SET seq = 1048 WHERE name = 'events'`, 1049},
		{"every event evicted", `DELETE FROM events`, 49},
	} {
		t.Run(c.name, func(t *testing.T) {
			from := legacyCopy(t, fixture)
			if c.sequence != "" {
				tamper(t, from, c.sequence)
			}
			db, _, err := runImport(t, legacy.New(), from)
			if err != nil {
				t.Fatal(err)
			}
			_, events := openService(t, db)
			ev, dup, err := events.Insert(context.Background(), "golden.calls", `{"n":3}`, nil, nil)
			if err != nil || dup {
				t.Fatalf("insert: %v %v", dup, err)
			}
			if ev.Seq != c.want {
				t.Errorf("seq %d, want %d", ev.Seq, c.want)
			}
		})
	}
}

func TestAfterSeqCursorFromLegacyReturnsTheNextEvents(t *testing.T) {
	from := legacyCopy(t, fixture)
	src := openReadOnly(t, filepath.Join(from, srcFile))
	type row struct {
		Seq                        int64
		ID, Name, Payload, Receive string
	}
	var legacyRows []row
	rows, err := src.Query(`SELECT seq, event_id, event_name, payload, received_at FROM events WHERE event_name = 'golden.corpus' ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.Seq, &r.ID, &r.Name, &r.Payload, &r.Receive); err != nil {
			t.Fatal(err)
		}
		legacyRows = append(legacyRows, r)
	}
	if err := errors.Join(rows.Err(), rows.Close(), src.Close()); err != nil {
		t.Fatal(err)
	}
	if len(legacyRows) < 4 {
		t.Fatalf("the fixture holds %d golden.corpus events", len(legacyRows))
	}
	cursor := legacyRows[2].Seq // the last seq a client read from the legacy service

	db, _, err := runImport(t, legacy.New(), from)
	if err != nil {
		t.Fatal(err)
	}
	_, events := openService(t, db)
	got, err := events.List(context.Background(), "golden.corpus", cursor, 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var next []row
	for _, ev := range got {
		next = append(next, row{ev.Seq, ev.EventID, ev.EventName, *ev.Payload, ev.ReceivedAt})
	}
	if !slices.Equal(next, legacyRows[3:]) {
		t.Errorf("after_seq %d returned %v, want %v", cursor, next, legacyRows[3:])
	}
}

func TestMintedURLFromBeforeImportStillAccepts(t *testing.T) {
	from := legacyCopy(t, fixture)
	db, _, err := runImport(t, legacy.New(), from)
	if err != nil {
		t.Fatal(err)
	}
	svc, events := openService(t, db)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- ingest.Serve(svc, discard)(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-served })

	names := quoted(t, db.Reader(), `SELECT event_name FROM minted_urls ORDER BY event_name`)
	if len(names) != 6 {
		t.Fatalf("%d minted names imported, want 6", len(names))
	}
	for _, n := range names {
		name := strings.Trim(n[0], "'")
		resp, err := http.Post("http://"+ln.Addr().String()+"/hooks/"+name, "application/json", strings.NewReader(`{"after":"import"}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("POST /hooks/%s: %d, want 201", name, resp.StatusCode)
		}
		got, err := events.List(context.Background(), name, 48, 10, 1<<20)
		if err != nil || len(got) != 1 || *got[0].Payload != `{"after":"import"}` {
			t.Errorf("%s after the import: %v %v", name, got, err)
		}
	}
}

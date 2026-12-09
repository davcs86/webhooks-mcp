package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/acl"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"github.com/google/uuid"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// Python references are to tests/test_store.py and tests/test_mcp_app.py at webhooks-mcp c425368.

// all is an inline limit that inlines every payload, as the legacy list without inline_max_bytes does.
const all = math.MaxInt64

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func openKitDB(t *testing.T, dir string) *kitstore.DB {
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

func openEvents(t *testing.T, db *kitstore.DB, clock *fakeClock, adjust func(*Options)) *Events {
	t.Helper()
	opts := Defaults()
	opts.Now = clock.Now
	if adjust != nil {
		adjust(&opts)
	}
	e, err := Open(context.Background(), db, opts)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func newStore(t *testing.T, adjust func(*Options)) (*Events, *fakeClock) {
	t.Helper()
	clock := newClock()
	return openEvents(t, openKitDB(t, t.TempDir()), clock, adjust), clock
}

func ptr(s string) *string { return &s }

func insert(t *testing.T, e *Events, name, payload string, sourceIP, key *string) (Event, bool) {
	t.Helper()
	ev, dup, err := e.Insert(context.Background(), name, payload, sourceIP, key)
	if err != nil {
		t.Fatal(err)
	}
	return ev, dup
}

func list(t *testing.T, e *Events, name string, after, limit, inline int64) []Event {
	t.Helper()
	evs, err := e.List(context.Background(), name, after, limit, inline)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func get(t *testing.T, e *Events, id string) (Event, bool) {
	t.Helper()
	ev, ok, err := e.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return ev, ok
}

func payloads(evs []Event) []string {
	out := []string{}
	for _, ev := range evs {
		if ev.Payload == nil {
			out = append(out, "<nil>")
		} else {
			out = append(out, *ev.Payload)
		}
	}
	return out
}

func seqs(evs []Event) []int64 {
	out := []int64{}
	for _, ev := range evs {
		out = append(out, ev.Seq)
	}
	return out
}

// realTotal is the byte total recomputed from the table, as _real_total (test_store.py:278).
func realTotal(t *testing.T, e *Events) int64 {
	t.Helper()
	var payload, rows int64
	if err := e.db.Reader().QueryRow(`SELECT COALESCE(SUM(payload_bytes), 0), COUNT(*) FROM events`).Scan(&payload, &rows); err != nil {
		t.Fatal(err)
	}
	return payload + wm.RowOverheadBytes*rows
}

func total(e *Events) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.totalBytes
}

func checkTotal(t *testing.T, e *Events) {
	t.Helper()
	if got, want := total(e), realTotal(t, e); got != want {
		t.Fatalf("running total %d, real sum %d", got, want)
	}
}

func count(t *testing.T, e *Events, table string) int {
	t.Helper()
	var n int
	if err := e.db.Reader().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pragma(t *testing.T, e *Events, name string) int64 {
	t.Helper()
	var v int64
	if err := e.db.Writer().QueryRow(`PRAGMA ` + name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// test_insert_assigns_increasing_seq_and_uuid (test_store.py:38)
func TestInsertAssignsIncreasingSeqAndUUID(t *testing.T) {
	e, _ := newStore(t, nil)
	a, dupA := insert(t, e, "a.b", `{"x":1}`, ptr("100.64.0.1"), nil)
	b, _ := insert(t, e, "a.b", `{"x":2}`, nil, nil)
	if dupA || b.Seq <= a.Seq || a.PayloadBytes != 7 {
		t.Fatalf("dup %t, seqs %d then %d, payload_bytes %d", dupA, a.Seq, b.Seq, a.PayloadBytes)
	}
	if got, _ := get(t, e, a.EventID); got.Payload == nil || *got.Payload != `{"x":1}` {
		t.Fatalf("payload %v", payloads([]Event{got}))
	}
	if u, err := uuid.Parse(a.EventID); err != nil || u.Version() != 4 {
		t.Fatalf("event_id %q is not a UUID v4", a.EventID)
	}
	checkTotal(t, e)
}

// test_idempotency_key_returns_original (test_store.py:46)
func TestIdempotencyKeyReturnsOriginal(t *testing.T) {
	e, _ := newStore(t, nil)
	a, _ := insert(t, e, "a.b", "1", nil, ptr("k1"))
	b, dup := insert(t, e, "a.b", "2", nil, ptr("k1"))
	if b.EventID != a.EventID || !dup || b.Seq != a.Seq {
		t.Fatalf("second insert %+v dup %t, want the first %+v", b, dup, a)
	}
	if got, _ := get(t, e, b.EventID); *got.Payload != "1" {
		t.Fatalf("payload %s, want the original 1", *got.Payload)
	}
	checkTotal(t, e)
}

// test_same_key_under_another_name_is_a_new_event (test_store.py:53)
func TestSameKeyUnderAnotherNameIsANewEvent(t *testing.T) {
	e, _ := newStore(t, nil)
	a, _ := insert(t, e, "a.b", "1", nil, ptr("k1"))
	b, dup := insert(t, e, "c.d", "1", nil, ptr("k1"))
	if dup || a.EventID == b.EventID {
		t.Fatalf("dup %t, ids %s %s", dup, a.EventID, b.EventID)
	}
}

// test_concurrent_same_key_makes_one_row (test_store.py:59)
func TestConcurrentSameKeyMakesOneRow(t *testing.T) {
	e, _ := newStore(t, nil)
	type result struct {
		ev  Event
		dup bool
		err error
	}
	results := make([]result, 20)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			ev, dup, err := e.Insert(context.Background(), "a.b", "1", nil, ptr("k"))
			results[i] = result{ev, dup, err}
		})
	}
	wg.Wait()
	ids, fresh := map[string]bool{}, 0
	for _, r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		ids[r.ev.EventID] = true
		if !r.dup {
			fresh++
		}
	}
	if len(ids) != 1 || fresh != 1 || count(t, e, "events") != 1 {
		t.Fatalf("%d ids, %d fresh inserts, %d rows; want 1 each", len(ids), fresh, count(t, e, "events"))
	}
	checkTotal(t, e)
}

// test_get_returns_event_or_none (test_store.py:65)
func TestGetReturnsEventOrNone(t *testing.T) {
	e, _ := newStore(t, nil)
	a, _ := insert(t, e, "a.b", `{"x":1}`, ptr("100.64.0.1"), nil)
	want := a
	want.Payload = ptr(`{"x":1}`)
	if got, ok := get(t, e, a.EventID); !ok || !equal(got, want) {
		t.Fatalf("get %+v, want %+v", got, want)
	}
	if _, ok := get(t, e, uuid.NewString()); ok {
		t.Fatal("an unknown id was found")
	}
}

func equal(a, b Event) bool {
	samePtr := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.Seq == b.Seq && a.EventID == b.EventID && a.EventName == b.EventName && samePtr(a.Payload, b.Payload) &&
		a.PayloadBytes == b.PayloadBytes && a.ReceivedAt == b.ReceivedAt && samePtr(a.SourceIP, b.SourceIP) &&
		a.Truncated == b.Truncated
}

// test_insert_returns_metadata_without_payload (test_store.py:71)
func TestInsertReturnsMetadataWithoutPayload(t *testing.T) {
	e, _ := newStore(t, nil)
	fresh, _ := insert(t, e, "a.b", `{"x":1}`, ptr("100.64.0.1"), ptr("k"))
	dup, _ := insert(t, e, "a.b", `{"x":1}`, ptr("100.64.0.1"), ptr("k"))
	if fresh.Payload != nil || !equal(dup, fresh) {
		t.Fatalf("fresh %+v, duplicate %+v", fresh, dup)
	}
	stored, _ := get(t, e, fresh.EventID)
	stored.Payload = nil
	if !equal(stored, fresh) {
		t.Fatalf("stored %+v, inserted %+v", stored, fresh)
	}
}

// test_list_is_cursor_paginated (test_store.py:79)
func TestListIsCursorPaginated(t *testing.T) {
	e, _ := newStore(t, nil)
	for i := range 5 {
		insert(t, e, "a.b", string(rune('0'+i)), nil, nil)
	}
	first := list(t, e, "a.b", 0, 2, all)
	rest := list(t, e, "a.b", first[len(first)-1].Seq, 10, all)
	if got := payloads(append(first, rest...)); !slices.Equal(got, []string{"0", "1", "2", "3", "4"}) {
		t.Fatalf("payloads %v", got)
	}
}

// test_names_counts_sorted_by_name (test_store.py:87)
func TestNamesCountsSortedByName(t *testing.T) {
	e, _ := newStore(t, nil)
	insert(t, e, "b.x", "1", nil, nil)
	insert(t, e, "a.x", "1", nil, nil)
	insert(t, e, "b.x", "2", nil, nil)
	names, truncated, err := e.Names(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []NameCount{{"a.x", 1}, {"b.x", 2}}) || truncated {
		t.Fatalf("names %v truncated %t", names, truncated)
	}
}

// test_mint_name_shape_and_activity (test_store.py:129)
func TestMintNameShapeAndActivity(t *testing.T) {
	e, clock := newStore(t, nil)
	ctx := context.Background()
	m, err := e.Mint(ctx, "backfill")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^minted\.backfill-[a-z2-7]{12}$`).MatchString(m.EventName) || m.Label != "backfill" {
		t.Fatalf("minted %+v", m)
	}
	if active, err := e.IsMintedActive(ctx, m.EventName); err != nil || !active {
		t.Fatalf("active %t err %v, want active", active, err)
	}
	clock.advance(wm.EventTTL + time.Second)
	if active, err := e.IsMintedActive(ctx, m.EventName); err != nil || active {
		t.Fatalf("active %t err %v after the TTL, want inactive", active, err)
	}
}

// test_unknown_minted_name_is_inactive (test_store.py:137)
func TestUnknownMintedNameIsInactive(t *testing.T) {
	e, _ := newStore(t, nil)
	if active, err := e.IsMintedActive(context.Background(), "minted.nope-aaaaaaaaaaaa"); err != nil || active {
		t.Fatalf("active %t err %v", active, err)
	}
}

// test_sweep_drops_expired_and_trims_per_name (test_store.py:141)
func TestSweepDropsExpiredAndTrimsPerName(t *testing.T) {
	// The insert path trims too; a smaller cap would hide whether the sweep does, so this uses the real one.
	e, clock := newStore(t, nil)
	insert(t, e, "old.e", "1", nil, nil)
	clock.advance(wm.EventTTL + time.Second)
	for i := range wm.MaxEventsPerName + 3 {
		insert(t, e, "new.e", strconv.Itoa(i), nil, nil)
	}
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := list(t, e, "old.e", 0, 10, all); len(got) != 0 {
		t.Fatalf("old.e kept %d events", len(got))
	}
	kept := list(t, e, "new.e", 0, wm.MaxEventsPerName+10, all)
	if len(kept) != wm.MaxEventsPerName || *kept[0].Payload != "3" {
		t.Fatalf("new.e kept %d, first %s; want %d, first 3", len(kept), *kept[0].Payload, wm.MaxEventsPerName)
	}
	checkTotal(t, e)
}

// test_sweep_drops_expired_minted_urls (test_store.py:152)
func TestSweepDropsExpiredMintedURLs(t *testing.T) {
	e, clock := newStore(t, nil)
	ctx := context.Background()
	m, err := e.Mint(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(wm.EventTTL + time.Second)
	if err := e.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if active, _ := e.IsMintedActive(ctx, m.EventName); active || count(t, e, "minted_urls") != 0 {
		t.Fatalf("active %t, %d rows left", active, count(t, e, "minted_urls"))
	}
}

// test_event_name_validation (test_store.py:159)
func TestEventNameValidation(t *testing.T) {
	e, _ := newStore(t, nil)
	for _, n := range []string{"a", "ingest.backfill.completed", "a-b_c.1", strings.Repeat("a", 128)} {
		if !e.ValidName(n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", "A.b", ".a", "a/b", "a b", strings.Repeat("a", 129), "a\n", "é"} {
		if e.ValidName(n) {
			t.Errorf("%q accepted", n)
		}
	}
}

// test_name_and_suffix_caps_are_read_at_call_time (test_store.py:165): the caps come from the store's Options.
func TestNameAndSuffixCapsComeFromOptions(t *testing.T) {
	short, _ := newStore(t, func(o *Options) { o.MaxEventNameChars = 3 })
	if !short.ValidName("abc") || short.ValidName("abcd") {
		t.Fatal("MaxEventNameChars 3 is not applied")
	}
	e, _ := newStore(t, func(o *Options) { o.MintedSuffixChars = 4 })
	m, err := e.Mint(context.Background(), "job")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^minted\.job-[a-z2-7]{4}$`).MatchString(m.EventName) {
		t.Fatalf("minted %s", m.EventName)
	}
}

// test_open_fails_when_parent_is_not_a_directory (test_store.py:173)
func TestOpenFailsWhenParentIsNotADirectory(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := kitstore.Open(context.Background(), kitstore.Config{Driver: "sqlite", DataDir: blocker, Name: "webhooks-mcp"})
	if err == nil {
		_ = db.Close()
		t.Fatal("opened a database under a file")
	}
}

// test_open_fails_on_unwritable_path (test_store.py:181), skipped for root as there.
func TestOpenFailsOnUnwritablePath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	db, err := kitstore.Open(context.Background(), kitstore.Config{Driver: "sqlite", DataDir: ro, Name: "webhooks-mcp"})
	if err == nil {
		_ = db.Close()
		t.Fatal("opened a database in a read-only directory")
	}
}

// test_payload_bytes_counts_utf8_bytes (test_store.py:188)
func TestPayloadBytesCountsUTF8Bytes(t *testing.T) {
	e, _ := newStore(t, nil)
	if ev, _ := insert(t, e, "a.b", `"é€"`, nil, nil); ev.PayloadBytes != 7 {
		t.Fatalf("payload_bytes %d, want 7", ev.PayloadBytes)
	}
}

// test_open_requires_wal (test_store.py:193), test_open_keeps_sqlite_temp_files_in_memory (:249) and
// test_new_database_uses_incremental_auto_vacuum (:367): the kit opens the file; these hold what the store needs.
func TestDatabaseIsWALWithMemoryTempAndIncrementalVacuum(t *testing.T) {
	e, _ := newStore(t, nil)
	var mode string
	if err := e.db.Writer().QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode %q err %v", mode, err)
	}
	if v := pragma(t, e, "temp_store"); v != 2 {
		t.Fatalf("temp_store %d, want 2 (memory)", v)
	}
	if v := pragma(t, e, "auto_vacuum"); v != 2 {
		t.Fatalf("auto_vacuum %d, want 2 (incremental)", v)
	}
}

// test_mint_rejects_label_that_makes_invalid_name (test_store.py:203)
func TestMintRejectsLabelThatMakesInvalidName(t *testing.T) {
	e, _ := newStore(t, nil)
	for _, label := range []string{"Bad Label", strings.Repeat("a", 200), "x/y"} {
		if _, err := e.Mint(context.Background(), label); !errors.Is(err, ErrInvalidName) {
			t.Errorf("label %q: err %v, want ErrInvalidName", label, err)
		}
	}
	if n := count(t, e, "minted_urls"); n != 0 {
		t.Fatalf("%d minted rows", n)
	}
}

// test_sweep_keeps_rows_exactly_at_ttl (test_store.py:209)
func TestSweepKeepsRowsExactlyAtTTL(t *testing.T) {
	e, clock := newStore(t, nil)
	ctx := context.Background()
	insert(t, e, "a.b", "1", nil, nil)
	m, err := e.Mint(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(wm.EventTTL)
	if err := e.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if len(list(t, e, "a.b", 0, 10, all)) != 1 {
		t.Fatal("an event exactly at the TTL was swept")
	}
	if active, _ := e.IsMintedActive(ctx, m.EventName); !active {
		t.Fatal("a minted name exactly at its expiry is inactive")
	}
}

// test_cancelled_insert_does_not_break_single_writer (test_store.py:218) and
// test_close_waits_for_an_in_flight_insert_of_a_cancelled_caller (:253): a caller's cancellation never cuts an insert
// short, so the row and the total stay in step and a retry with the key finds it.
func TestCancelledCallerStillCompletesItsInsert(t *testing.T) {
	e, _ := newStore(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	first, dup, err := e.Insert(ctx, "a.b", "1", nil, ptr("k"))
	if err != nil || dup {
		t.Fatalf("insert with a cancelled context: dup %t err %v", dup, err)
	}
	second, dup := insert(t, e, "a.b", "1", nil, ptr("k"))
	if !dup || second.EventID != first.EventID || len(list(t, e, "a.b", 0, 10, all)) != 1 {
		t.Fatalf("retry %+v dup %t; want the first insert's row", second, dup)
	}
	checkTotal(t, e)
}

// test_failed_sweep_rolls_back_partial_deletes (test_store.py:239): the minted delete fails after the events delete.
func TestFailedSweepRollsBackPartialDeletes(t *testing.T) {
	e, clock := newStore(t, nil)
	ctx := context.Background()
	insert(t, e, "old.e", "1", nil, nil)
	if _, err := e.Mint(ctx, "x"); err != nil {
		t.Fatal(err)
	}
	clock.advance(wm.EventTTL + time.Second)
	if _, err := e.db.Writer().Exec(`CREATE TRIGGER fail_minted BEFORE DELETE ON minted_urls BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if err := e.Sweep(ctx); err == nil {
		t.Fatal("the sweep did not fail")
	}
	if _, err := e.db.Writer().Exec(`DROP TRIGGER fail_minted`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Mint(ctx, "later"); err != nil { // an unrelated commit must not persist the half-done sweep
		t.Fatal(err)
	}
	if n := len(list(t, e, "old.e", 0, 10, all)); n != 1 {
		t.Fatalf("old.e has %d events after a failed sweep, want 1", n)
	}
	checkTotal(t, e)
}

// test_per_name_cap_holds_on_insert_without_sweep (test_store.py:285)
func TestPerNameCapHoldsOnInsertWithoutSweep(t *testing.T) {
	e, _ := newStore(t, func(o *Options) { o.MaxEventsPerName = 3 })
	var inserted []int64
	for i := range 4 {
		ev, _ := insert(t, e, "a.b", strconv.Itoa(i), nil, nil)
		inserted = append(inserted, ev.Seq)
	}
	insert(t, e, "c.d", "9", nil, nil)
	if got := seqs(list(t, e, "a.b", 0, 10, all)); !slices.Equal(got, inserted[1:]) {
		t.Fatalf("a.b keeps %v, want %v", got, inserted[1:])
	}
	newer, _ := insert(t, e, "a.b", "5", nil, nil)
	if newer.Seq <= slices.Max(inserted) {
		t.Fatalf("seq %d reused", newer.Seq)
	}
	if len(list(t, e, "a.b", 0, 10, all)) != 3 || len(list(t, e, "c.d", 0, 10, all)) != 1 {
		t.Fatal("the cap trimmed the wrong name")
	}
	checkTotal(t, e)
}

// test_global_byte_budget_evicts_oldest_first (test_store.py:297)
func TestGlobalByteBudgetEvictsOldestFirst(t *testing.T) {
	budget := int64(3*(30+wm.RowOverheadBytes) + 10)
	e, _ := newStore(t, func(o *Options) { o.MaxStoreBytes = budget })
	payload := `"` + strings.Repeat("x", 28) + `"`
	var inserted []int64
	for i := range 10 {
		ev, _ := insert(t, e, "n"+strconv.Itoa(i%3)+".e", payload, nil, nil)
		inserted = append(inserted, ev.Seq)
		checkTotal(t, e)
	}
	if realTotal(t, e) > budget {
		t.Fatalf("total %d over the budget %d", realTotal(t, e), budget)
	}
	var remaining []int64
	for _, name := range []string{"n0.e", "n1.e", "n2.e"} {
		remaining = append(remaining, seqs(list(t, e, name, 0, 20, all))...)
	}
	slices.Sort(remaining)
	if !slices.Equal(remaining, inserted[7:]) {
		t.Fatalf("kept %v, want the newest three %v", remaining, inserted[7:])
	}
}

// test_budget_charges_a_fixed_overhead_per_row (test_store.py:307)
func TestBudgetChargesAFixedOverheadPerRow(t *testing.T) {
	budget := int64(10 * (1 + wm.RowOverheadBytes))
	e, _ := newStore(t, func(o *Options) { o.MaxStoreBytes = budget })
	var newest Event
	for i := range 50 {
		n := strconv.Itoa(1000 + i)[1:]
		newest, _ = insert(t, e, "n"+n+".e", "1", nil, ptr(n+strings.Repeat("k", 252)))
	}
	if rows := int64(count(t, e, "events")); rows > budget/(1+wm.RowOverheadBytes) {
		t.Fatalf("%d rows within a budget of %d", rows, budget)
	}
	if _, ok := get(t, e, newest.EventID); !ok {
		t.Fatal("the newest event was evicted")
	}
	checkTotal(t, e)
	if total(e) > budget {
		t.Fatalf("total %d over the budget %d", total(e), budget)
	}
}

// test_newest_event_survives_even_when_larger_than_budget (test_store.py:318)
func TestNewestEventSurvivesEvenWhenLargerThanBudget(t *testing.T) {
	e, _ := newStore(t, func(o *Options) { o.MaxStoreBytes = 10 })
	insert(t, e, "a.b", "1", nil, nil)
	big, _ := insert(t, e, "c.d", `"`+strings.Repeat("x", 50)+`"`, nil, nil)
	if got := seqs(list(t, e, "c.d", 0, 10, all)); !slices.Equal(got, []int64{big.Seq}) {
		t.Fatalf("c.d keeps %v, want [%d]", got, big.Seq)
	}
	if len(list(t, e, "a.b", 0, 10, all)) != 0 {
		t.Fatal("the older event was not evicted")
	}
	checkTotal(t, e)
}

// test_running_total_tracks_real_sum (test_store.py:326), checked after every operation.
func TestRunningTotalTracksRealSum(t *testing.T) {
	budget := int64(5 * (32 + wm.RowOverheadBytes))
	adjust := func(o *Options) { o.MaxEventsPerName, o.MaxStoreBytes = 4, budget }
	dir, clock := t.TempDir(), newClock()
	db := openKitDB(t, dir)
	e := openEvents(t, db, clock, adjust)
	ctx := context.Background()
	for i := range 6 {
		insert(t, e, "a.b", strings.Repeat(strconv.Itoa(i), i+1), nil, nil)
		checkTotal(t, e)
	}
	insert(t, e, "a.b", "1", nil, ptr("k"))
	checkTotal(t, e)
	insert(t, e, "a.b", "1", nil, ptr("k"))
	checkTotal(t, e)
	if total(e) == 0 {
		t.Fatal("total is 0")
	}
	for i := range 12 {
		insert(t, e, "x"+strconv.Itoa(i)+".e", `"`+strings.Repeat("y", 30)+`"`, nil, nil)
		checkTotal(t, e)
	}
	if total(e) > budget {
		t.Fatalf("total %d over the budget %d", total(e), budget)
	}
	clock.advance(wm.EventTTL / 2)
	insert(t, e, "late.e", "7", nil, nil)
	clock.advance(wm.EventTTL/2 + time.Second)
	if err := e.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	checkTotal(t, e)
	if total(e) != 1+wm.RowOverheadBytes {
		t.Fatalf("total after the sweep %d, want %d", total(e), 1+wm.RowOverheadBytes)
	}
	insert(t, e, "b.c", "22", nil, nil)
	checkTotal(t, e)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openEvents(t, openKitDB(t, dir), clock, adjust)
	if got, want := total(reopened), int64(3+2*wm.RowOverheadBytes); got != want || realTotal(t, reopened) != want {
		t.Fatalf("total after reopening %d, want %d", got, want)
	}
}

// test_failed_insert_leaves_running_total_unchanged (test_store.py:359): the per-name trim fails after the INSERT.
func TestFailedInsertLeavesRunningTotalUnchanged(t *testing.T) {
	e, _ := newStore(t, func(o *Options) { o.MaxEventsPerName = 1 })
	insert(t, e, "a.b", "1", nil, nil)
	if _, err := e.db.Writer().Exec(`CREATE TRIGGER fail_delete BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT, 'injected'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Insert(context.Background(), "a.b", "22", nil, nil); err == nil {
		t.Fatal("the insert did not fail")
	}
	checkTotal(t, e)
	if total(e) != 1+wm.RowOverheadBytes || count(t, e, "events") != 1 {
		t.Fatalf("total %d, %d rows after a failed insert", total(e), count(t, e, "events"))
	}
}

// test_sweep_returns_freed_pages_to_the_filesystem (test_store.py:371), counted above the kit's own tables' pages.
func TestSweepReturnsFreedPagesToTheFilesystem(t *testing.T) {
	e, clock := newStore(t, nil)
	base := pragma(t, e, "page_count")
	for range 20 {
		insert(t, e, "a.b", `"`+strings.Repeat("x", 20_000)+`"`, nil, nil)
	}
	before := pragma(t, e, "page_count")
	clock.advance(wm.EventTTL + time.Second)
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if free := pragma(t, e, "freelist_count"); free != 0 {
		t.Fatalf("freelist_count %d, want 0", free)
	}
	if after := pragma(t, e, "page_count"); after-base >= (before-base)/4 {
		t.Fatalf("page_count %d, was %d, %d before any event", after, before, base)
	}
}

// test_list_events_does_not_load_payloads_it_will_not_inline (test_mcp_app.py:224), WM-03: a list over the inline
// limit reads no payload, so 100 rows of 174 KB allocate far less than one of them each.
func TestListDoesNotLoadPayloadsItWillNotInline(t *testing.T) {
	e, _ := newStore(t, nil)
	big := "[" + strings.TrimSuffix(strings.Repeat("{},", 87_000), ",") + "]"
	for range 100 {
		insert(t, e, "a.b", big, nil, nil)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	evs := list(t, e, "a.b", 0, 100, wm.InlinePayloadBytes)
	runtime.ReadMemStats(&after)
	if len(evs) != 100 || slices.ContainsFunc(evs, func(ev Event) bool { return !ev.Truncated || ev.Payload != nil }) {
		t.Fatalf("%d events, not all truncated", len(evs))
	}
	if grew := after.TotalAlloc - before.TotalAlloc; grew > 4<<20 {
		t.Fatalf("listing allocated %d bytes; one payload is %d", grew, len(big))
	}
}

// test_wait_for_event_truncates_without_loading_large_payloads (test_mcp_app.py:238), the store's half: a payload
// over the inline limit comes back unread and flagged.
func TestListTruncatesPayloadsOverTheInlineLimit(t *testing.T) {
	e, _ := newStore(t, nil)
	insert(t, e, "a.b", `{"big":"`+strings.Repeat("x", 5000)+`"}`, nil, nil)
	evs := list(t, e, "a.b", 0, wm.WaitResultLimit, wm.InlinePayloadBytes)
	if len(evs) != 1 || evs[0].Payload != nil || !evs[0].Truncated {
		t.Fatalf("events %+v", evs)
	}
}

// test_store_list_inlines_only_up_to_the_given_size (test_mcp_app.py:245)
func TestListInlinesOnlyUpToTheGivenSize(t *testing.T) {
	e, _ := newStore(t, nil)
	insert(t, e, "a.b", `{"s":1}`, nil, nil)
	insert(t, e, "a.b", `"`+strings.Repeat("x", 20)+`"`, nil, nil)
	evs := list(t, e, "a.b", 0, 10, 7)
	if got := payloads(evs); !slices.Equal(got, []string{`{"s":1}`, "<nil>"}) || evs[1].PayloadBytes != 22 {
		t.Fatalf("payloads %v, sizes %d", got, evs[1].PayloadBytes)
	}
	if got := payloads(list(t, e, "a.b", 0, 10, all)); !slices.Equal(got, []string{`{"s":1}`, `"` + strings.Repeat("x", 20) + `"`}) {
		t.Fatalf("payloads without a limit %v", got)
	}
}

// test_store_marks_rows_it_did_not_inline (test_mcp_app.py:284); the stored text null is a payload, not a truncation
// (test_stored_null_payload_is_returned_not_truncated, :253).
func TestListMarksRowsItDidNotInline(t *testing.T) {
	e, _ := newStore(t, nil)
	insert(t, e, "a.b", `{"s":1}`, nil, nil)
	insert(t, e, "a.b", `"`+strings.Repeat("x", 20)+`"`, nil, nil)
	insert(t, e, "a.b", "null", nil, nil)
	evs := list(t, e, "a.b", 0, 10, 7)
	if evs[0].Truncated || !evs[1].Truncated || evs[2].Truncated {
		t.Fatalf("truncated %t %t %t, want false true false", evs[0].Truncated, evs[1].Truncated, evs[2].Truncated)
	}
	if evs[1].Payload != nil || evs[2].Payload == nil || *evs[2].Payload != "null" {
		t.Fatalf("payloads %v", payloads(evs))
	}
	if slices.ContainsFunc(list(t, e, "a.b", 0, 10, all), func(ev Event) bool { return ev.Truncated }) {
		t.Fatal("a list without a limit truncated")
	}
	if got, _ := get(t, e, evs[1].EventID); got.Truncated || got.Payload == nil {
		t.Fatal("get truncated")
	}
}

// test_payload_truncated_follows_the_threshold_the_store_used (test_mcp_app.py:295), the store's half: the limit
// is inclusive, and the flag follows the limit the call passed.
func TestTruncationFollowsTheLimitPassed(t *testing.T) {
	e, _ := newStore(t, nil)
	insert(t, e, "a.b", `"1234567"`, nil, nil)
	insert(t, e, "a.b", `"12345678"`, nil, nil)
	evs := list(t, e, "a.b", 0, 10, 9)
	if evs[0].Truncated || *evs[0].Payload != `"1234567"` || !evs[1].Truncated || evs[1].Payload != nil {
		t.Fatalf("at 9 bytes: %v truncated %t %t", payloads(evs), evs[0].Truncated, evs[1].Truncated)
	}
}

// test_list_event_names_is_capped (test_mcp_app.py:259)
func TestNamesAreCapped(t *testing.T) {
	e, _ := newStore(t, nil)
	for i := range wm.ListNamesLimit + 2 {
		insert(t, e, "n"+strconv.Itoa(10000 + i)[1:]+".e", "1", nil, nil)
	}
	names, truncated, err := e.Names(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || len(names) != wm.ListNamesLimit || names[0] != (NameCount{"n0000.e", 1}) {
		t.Fatalf("names %v truncated %t", names, truncated)
	}
	if !slices.IsSortedFunc(names, func(a, b NameCount) int { return strings.Compare(a.EventName, b.EventName) }) {
		t.Fatalf("names %v not sorted", names)
	}
	exact, _ := newStore(t, func(o *Options) { o.ListNamesLimit = 1 })
	insert(t, exact, "a.b", "1", nil, nil)
	if _, truncated, _ := exact.Names(context.Background()); truncated {
		t.Fatal("truncated with exactly the limit")
	}
}

// TestSeqNeverReusedAfterEviction: AUTOINCREMENT keeps every after_seq cursor valid once rows are gone.
func TestSeqNeverReusedAfterEviction(t *testing.T) {
	e, clock := newStore(t, func(o *Options) { o.MaxEventsPerName = 1 })
	insert(t, e, "a.b", "1", nil, nil)
	last, _ := insert(t, e, "a.b", "2", nil, nil)
	clock.advance(wm.EventTTL + time.Second)
	if err := e.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, "events"); n != 0 {
		t.Fatalf("%d events after the sweep", n)
	}
	next, _ := insert(t, e, "a.b", "3", nil, nil)
	if next.Seq != last.Seq+1 {
		t.Fatalf("seq %d after %d", next.Seq, last.Seq)
	}
}

// TestSweepAndInsertAgreeOnPerNameCap (WM-06): the bulk window in Sweep keeps exactly the rows the insert path keeps.
func TestSweepAndInsertAgreeOnPerNameCap(t *testing.T) {
	insertPath, _ := newStore(t, func(o *Options) { o.MaxEventsPerName = 3 })
	dir, clock := t.TempDir(), newClock()
	db := openKitDB(t, dir)
	loose := openEvents(t, db, clock, func(o *Options) { o.MaxEventsPerName = 5 })
	for i := range 5 {
		insert(t, insertPath, "a.b", strconv.Itoa(i), nil, nil)
		insert(t, loose, "a.b", strconv.Itoa(i), nil, nil)
	}
	swept := openEvents(t, db, clock, func(o *Options) { o.MaxEventsPerName = 3 })
	if err := swept.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	byInsert, bySweep := payloads(list(t, insertPath, "a.b", 0, 10, all)), payloads(list(t, swept, "a.b", 0, 10, all))
	if !slices.Equal(byInsert, bySweep) || !slices.Equal(bySweep, []string{"2", "3", "4"}) {
		t.Fatalf("insert keeps %v, sweep keeps %v", byInsert, bySweep)
	}
	checkTotal(t, swept)
}

// TestTimestampsCompareAsText: received_at and expires_at sort by time as text, which the sweep and IsMintedActive
// compare (store.py:99-101).
func TestTimestampsCompareAsText(t *testing.T) {
	moments := []time.Time{
		time.Date(2026, 1, 2, 9, 59, 59, 999_999_000, time.UTC),
		time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 10, 0, 0, 1_000, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.FixedZone("x", 5*3600)),
		time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC),
	}
	var texts []string
	for _, m := range moments {
		texts = append(texts, iso(m))
	}
	if !slices.IsSorted(texts) {
		t.Fatalf("not sorted as text: %v", texts)
	}
}

// TestISOFixedWidth: the legacy isoformat(timespec="microseconds") in UTC, always 32 characters.
func TestISOFixedWidth(t *testing.T) {
	for m, want := range map[time.Time]string{
		time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC):                              "2026-11-11T12:00:00.000000+00:00",
		time.Date(2026, 11, 11, 12, 0, 0, 1_999, time.UTC):                          "2026-11-11T12:00:00.000001+00:00",
		time.Date(2026, 11, 11, 7, 30, 5, 123_456_000, time.FixedZone("x", -16200)): "2026-11-11T12:00:05.123456+00:00",
	} {
		if got := iso(m); got != want || len(got) != 32 {
			t.Errorf("iso(%v) = %q, want %q", m, got, want)
		}
	}
	e, _ := newStore(t, nil)
	ev, _ := insert(t, e, "a.b", "1", nil, nil)
	m, err := e.Mint(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if ev.ReceivedAt != "2026-11-11T12:00:00.000000+00:00" || m.ExpiresAt != "2026-11-18T12:00:00.000000+00:00" {
		t.Fatalf("received_at %s, expires_at %s", ev.ReceivedAt, m.ExpiresAt)
	}
}

// TestMigrationKeepsTodaysSchema: migration 0001 is store.py's _SCHEMA as STRICT tables (OQ-6).
func TestMigrationKeepsTodaysSchema(t *testing.T) {
	e, _ := newStore(t, nil)
	rows, err := e.db.Reader().Query(`SELECT name, type, "notnull", pk FROM pragma_table_info('events') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name, typ string
		var notNull, pk int
		if err := rows.Scan(&name, &typ, &notNull, &pk); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name+" "+typ+" "+strconv.Itoa(notNull)+" "+strconv.Itoa(pk))
	}
	want := []string{"seq INTEGER 0 1", "event_id TEXT 1 0", "event_name TEXT 1 0", "payload TEXT 1 0",
		"payload_bytes INTEGER 1 0", "received_at TEXT 1 0", "source_ip TEXT 0 0", "idempotency_key TEXT 0 0"}
	if !slices.Equal(cols, want) {
		t.Fatalf("events columns %v, want %v", cols, want)
	}
	var strict, autoinc int
	if err := e.db.Reader().QueryRow(`SELECT COUNT(*) FROM pragma_table_list WHERE name IN ('events', 'minted_urls') AND strict = 1`).Scan(&strict); err != nil {
		t.Fatal(err)
	}
	if err := e.db.Reader().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'sqlite_sequence'`).Scan(&autoinc); err != nil {
		t.Fatal(err)
	}
	if strict != 2 || autoinc != 1 {
		t.Fatalf("%d STRICT tables, sqlite_sequence %d", strict, autoinc)
	}
	if _, err := e.db.Writer().Exec(`INSERT INTO events (event_id, event_name, payload, payload_bytes, received_at) VALUES ('x', 'a', '1', 'one', 't')`); err == nil {
		t.Fatal("a STRICT table took text in payload_bytes")
	}
	for _, idx := range []string{"events_name_seq", "events_received"} {
		var n int
		if err := e.db.Reader().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&n); err != nil || n != 1 {
			t.Fatalf("index %s: %d, %v", idx, n, err)
		}
	}
}

// TestOpenRequiresWAL: the store refuses a database that is not in WAL mode, as the legacy store did; the kit asks
// for WAL in its DSN, and SQLite keeps the old mode silently where WAL cannot be had.
func TestOpenRequiresWAL(t *testing.T) {
	ctx := context.Background()
	if err := requireWAL(ctx, openKitDB(t, t.TempDir()).Writer()); err != nil {
		t.Fatalf("the kit's database: %v", err)
	}
	plain, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "plain.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plain.Close() })
	if err := requireWAL(ctx, plain); err == nil || !strings.Contains(err.Error(), "wal") {
		t.Fatalf("a rollback-journal database: %v, want a refusal naming wal", err)
	}
}

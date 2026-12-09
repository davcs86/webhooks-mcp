package tasks

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/davcs86/homelab-tenant-kit/go/acl"
	"github.com/davcs86/homelab-tenant-kit/go/app"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"google.golang.org/protobuf/proto"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/service"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
)

// Python references are to tests/test_main.py at webhooks-mcp c425368.

func openDB(t *testing.T) *kitstore.DB {
	t.Helper()
	ctx := context.Background()
	roles, err := acl.LoadRoles(aclfiles.FS, "roles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := kitstore.Open(ctx, kitstore.Config{Driver: "sqlite", DataDir: t.TempDir(), Name: "webhooks-mcp"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Run(ctx, db, roles); err != nil {
		t.Fatal(err)
	}
	return db
}

func discard() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

func events(t *testing.T, db *kitstore.DB) int {
	t.Helper()
	var n int
	if err := db.Reader().QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// failWrites makes every write on the store's one writer connection fail.
func failWrites(t *testing.T, db *kitstore.DB) {
	t.Helper()
	if _, err := db.Writer().Exec(`PRAGMA query_only = 1`); err != nil {
		t.Fatal(err)
	}
}

// test_sweep_runs_at_start_and_periodically (test_main.py:141), its start half: an expired event is gone once List
// returns, and List returns the sweeper and no checks.
func TestListSweepsOnceAtStart(t *testing.T) {
	db := openDB(t)
	if _, err := db.Writer().Exec(`INSERT INTO events (event_id, event_name, payload, payload_bytes, received_at)
		VALUES ('old', 'a.b', '1', 1, '2000-01-01T00:00:00.000000+00:00')`); err != nil {
		t.Fatal(err)
	}
	jobs, checks, err := List(service.New(db, discard()), app.Deps{DB: db, Log: discard(), Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Name != "sweeper" || len(checks) != 0 || events(t, db) != 0 {
		t.Fatalf("%d tasks, %d checks, %d events left", len(jobs), len(checks), events(t, db))
	}
}

// test_run_reports_a_failed_startup_sweep_as_store_error (test_main.py:291) and
// test_cli_exits_2_when_the_startup_sweep_fails (:297): serve refuses to start, naming the sweep (exit 1, OQ-10).
func TestStartupSweepFailureRefusesStart(t *testing.T) {
	db := openDB(t)
	failWrites(t, db)
	_, _, err := List(service.New(db, discard()), app.Deps{DB: db, Log: discard(), Getenv: func(string) string { return "" }})
	if err == nil || !strings.HasPrefix(err.Error(), "startup sweep failed: ") {
		t.Fatalf("err %v, want the startup sweep's failure", err)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen", what)
		}
	}
}

// test_sweep_runs_at_start_and_periodically (test_main.py:141), its periodic half, and _sweep_forever (main.py): a
// failed sweep is logged and the sweeper goes on; at shutdown it returns nil.
func TestSweeperSweepsPeriodicallyAndLogsFailures(t *testing.T) {
	db := openDB(t)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	opts := service.Defaults()
	opts.Store.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	svc := service.New(db, discard())
	if err := svc.Open(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Ingest(context.Background(), "a.b", "1", nil, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	now = now.Add(wm.EventTTL + time.Second)
	mu.Unlock()
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sweeper(svc, 10*time.Millisecond, slog.New(slog.NewJSONHandler(logs, nil)))(ctx) }()
	eventually(t, "the periodic sweep", func() bool { return events(t, db) == 0 })
	failWrites(t, db)
	eventually(t, "the failure log line", func() bool { return strings.Contains(logs.String(), "retention sweep failed") })
	select {
	case err := <-done:
		t.Fatalf("the sweeper returned %v after a failed sweep", err)
	default:
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("at shutdown: %v", err)
	}
}

// test_shutdown_with_a_wait_in_flight_is_prompt (test_main.py:110), the task's half: shutdown ends a wait in flight.
func TestSweeperEndsWaitsAtShutdown(t *testing.T) {
	db := openDB(t)
	svc := service.New(db, discard())
	if err := svc.Open(context.Background(), service.Defaults()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = sweeper(svc, time.Hour, discard())(ctx) }()
	waited := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		_, _ = svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String("a.b"), TimeoutS: 25}))
		waited <- time.Since(start)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case d := <-waited:
		if d > time.Second {
			t.Fatalf("the wait ended after %v", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the wait outlived shutdown")
	}
}

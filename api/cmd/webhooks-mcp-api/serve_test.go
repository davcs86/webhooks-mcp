package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/acl"
	"github.com/davcs86/homelab-tenant-kit/go/config"
	"github.com/davcs86/homelab-tenant-kit/go/store"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
)

// Python references are to tests/test_main.py and tests/test_store.py at webhooks-mcp c425368.

// TestMain gives the package's tests the INGEST_BASE_URLS serve needs: the kit's TestListenersMatchTenantkitYAML builds
// the listeners from the environment, and listeners.List refuses to start without it.
func TestMain(m *testing.M) {
	if os.Getenv("INGEST_BASE_URLS") == "" {
		_ = os.Setenv("INGEST_BASE_URLS", `{"default":"https://hooks.example.test"}`)
	}
	os.Exit(m.Run())
}

// serving is serve run in-process on the contract ports (8080, 9100, 9101), stopped by cancel as SIGTERM stops it.
type serving struct {
	data, token string
	out         *syncWriter
	cancel      context.CancelFunc
	done        chan struct{} // closed when serve returns, with err set
	err         error
}

type syncWriter struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

const testResource = "https://webhooks-mcp.example.test/mcp"

func serveEnv(data string, extra map[string]string) func(string) string {
	vars := map[string]string{"DATA_DIR": data, "INTERNAL_API_TOKEN": testInternalToken, "OIDC_ISSUER": testIssuer,
		"MCP_OAUTH_ISSUER": testIssuer, "MCP_OAUTH_RESOURCE": testResource, "MCP_ACCEPT_ACCESS_TOKENS": "true",
		"INGEST_BASE_URLS": `{"default":"https://hooks.example.test"}`}
	for k, v := range extra {
		vars[k] = v
	}
	return func(k string) string { return vars[k] }
}

// startServe migrates a fresh DATA_DIR, creates a reader's access token, then runs serve until it answers on both
// listeners.
func startServe(t *testing.T) *serving {
	t.Helper()
	data := t.TempDir()
	db, roles := openDBAt(t, data)
	token := accessToken(t, db, roles, apiv1.PermEventRead)
	_ = db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	s := &serving{data: data, token: token, out: &syncWriter{}, cancel: cancel, done: make(chan struct{})}
	go func() {
		s.err = run(ctx, []string{"serve"}, serveEnv(data, nil), nil, s.out, s.out)
		close(s.done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
		}
	})
	for _, port := range []string{"9100", "9101"} {
		deadline := time.Now().Add(10 * time.Second)
		for {
			res, err := http.Get("http://127.0.0.1:" + port + "/healthz")
			if err == nil {
				_ = res.Body.Close()
				if res.StatusCode == http.StatusOK {
					break
				}
			}
			select {
			case <-s.done:
				t.Fatalf("serve returned %v; output:\n%s", s.err, s.out)
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("port %s never answered; output:\n%s", port, s.out)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	return s
}

func openDBAt(t *testing.T, data string) (*store.DB, acl.RoleSet) {
	t.Helper()
	ctx := context.Background()
	roles, err := acl.LoadRoles(aclfiles.FS, "roles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, store.Config{Driver: "sqlite", DataDir: data, Name: "webhooks-mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Run(ctx, db, roles); err != nil {
		t.Fatal(err)
	}
	return db, roles
}

// stop cancels serve, as SIGTERM does, and returns how long it took to return and what it returned.
func (s *serving) stop(t *testing.T) (time.Duration, error) {
	t.Helper()
	start := time.Now()
	s.cancel()
	select {
	case <-s.done:
		return time.Since(start), s.err
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not return within 10 s")
		return 0, nil
	}
}

func (s *serving) call(t *testing.T, tool string, args map[string]any) (int, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:9100/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Errorf("%s: %v", tool, err)
		return 0, nil
	}
	defer res.Body.Close()
	var msg struct {
		Result struct {
			StructuredContent map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	_ = json.NewDecoder(res.Body).Decode(&msg)
	return res.StatusCode, msg.Result.StructuredContent
}

func ingestPost(t *testing.T, path, body string, headers ...string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:9101"+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// test_both_listeners_serve_and_share_the_store (test_main.py:72): an event POSTed to ingest is read over MCP; each
// listener answers 404 for the other's paths; serve stops at SIGTERM.
func TestBothListenersServeAndShareTheStore(t *testing.T) {
	s := startServe(t)
	status, body := ingestPost(t, "/hooks", `{"event_name":"orders.new","payload":{"n":1}}`)
	if status != http.StatusCreated {
		t.Fatalf("ingest: %d %s", status, body)
	}
	var created struct {
		EventID string `json:"event_id"`
	}
	_ = json.Unmarshal([]byte(body), &created)
	if status, got := s.call(t, "get_event", map[string]any{"event_id": created.EventID}); status != http.StatusOK || !reflect.DeepEqual(got["payload"], map[string]any{"n": 1.0}) {
		t.Fatalf("get_event: %d %v", status, got)
	}
	if status, _ := ingestPost(t, "/mcp", "{}"); status != http.StatusNotFound {
		t.Errorf("POST /mcp on ingest: %d", status)
	}
	res, err := http.Post("http://127.0.0.1:9100/hooks", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("POST /hooks on MCP: %d", res.StatusCode)
	}
	if d, err := s.stop(t); err != nil || d > 8*time.Second {
		t.Fatalf("stop: %v after %v", err, d)
	}
}

// test_wait_for_event_wakes_across_listeners (test_main.py:93)
func TestWaitForEventWakesAcrossListeners(t *testing.T) {
	s := startServe(t)
	got := make(chan map[string]any, 1)
	go func() {
		_, r := s.call(t, "wait_for_event", map[string]any{"event_name": "a.b", "timeout_s": 10})
		got <- r
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	if status, body := ingestPost(t, "/hooks", `{"event_name":"a.b","payload":{"x":1}}`); status != http.StatusCreated {
		t.Fatalf("ingest: %d %s", status, body)
	}
	select {
	case r := <-got:
		evs, _ := r["events"].([]any)
		if len(evs) != 1 || time.Since(start) > 2*time.Second {
			t.Fatalf("got %v after %v", r, time.Since(start))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the wait was not woken within 2 s")
	}
}

// TestShutdownWithWaitInFlightUnder8s, test_shutdown_with_a_wait_in_flight_is_prompt (test_main.py:110): SIGTERM with a
// 25 s wait in flight; the wait answers an empty page and serve returns well within the kit's 8 s.
func TestShutdownWithWaitInFlightUnder8s(t *testing.T) {
	s := startServe(t)
	got := make(chan int, 1)
	go func() {
		status, _ := s.call(t, "wait_for_event", map[string]any{"event_name": "a.b", "timeout_s": 25})
		got <- status
	}()
	time.Sleep(300 * time.Millisecond)
	d, err := s.stop(t)
	if err != nil || d > 2*time.Second {
		t.Fatalf("serve returned %v after %v", err, d)
	}
	if status := <-got; status != http.StatusOK {
		t.Fatalf("the wait in flight got %d", status)
	}
}

// test_close_waits_for_an_in_flight_insert_of_a_cancelled_caller (test_store.py:253), its shutdown-ordering half: a
// POST waiting for the writer at SIGTERM is stored and answered before serve closes the store.
func TestShutdownWaitsForAnInsertInFlight(t *testing.T) {
	s := startServe(t)
	lock, err := sql.Open("sqlite", "file:"+filepath.Join(s.data, "webhooks-mcp.db")+"?_txlock=immediate&_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	tx, err := lock.Begin()
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan int, 1)
	go func() {
		status, _ := ingestPost(t, "/hooks", `{"event_name":"a.b","payload":1}`)
		answered <- status
	}()
	time.Sleep(200 * time.Millisecond)
	stopped := make(chan error, 1)
	go func() { _, err := s.stop(t); stopped <- err }()
	select {
	case err := <-stopped:
		t.Fatalf("serve returned %v with an insert in flight", err)
	case <-time.After(300 * time.Millisecond):
	}
	_ = tx.Rollback()
	if status := <-answered; status != http.StatusCreated {
		t.Fatalf("the insert in flight got %d", status)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	var n int
	if err := lock.QueryRow(`SELECT COUNT(*) FROM events WHERE event_name = 'a.b'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d events, %v; want the insert stored", n, err)
	}
}

// TestLogLinesNeverHoldTokens, test_process_logs_json_lines_never_contain_the_key_and_exits_0_on_sigterm
// (test_main.py:208): every line is JSON, and neither the access token nor a header value reaches the log.
func TestLogLinesNeverHoldTokens(t *testing.T) {
	s := startServe(t)
	const secret = "s3cret-header-value"
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:9100/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+s.token+"x")
	req.Header.Set("X-Secret-Header", secret)
	if res, err := http.DefaultClient.Do(req); err == nil {
		_ = res.Body.Close()
	}
	ingestPost(t, "/hooks", `{"event_name":"a.b","payload":{"a":1}}`, "Authorization", "Bearer "+s.token, "X-Secret-Header", secret)
	ingestPost(t, "/hooks", `{"event_name":"Bad","payload":1}`, "X-Secret-Header", secret)
	if _, err := s.stop(t); err != nil {
		t.Fatal(err)
	}
	out := s.out.String()
	if strings.Contains(out, s.token) || strings.Contains(out, secret) || strings.Contains(out, testInternalToken) {
		t.Fatalf("a credential or header value reached the log:\n%s", out)
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !json.Valid([]byte(line)) {
			t.Fatalf("not a JSON line: %q", line)
		}
	}
}

// test_cli_exits_2_naming_variable_on_bad_env (test_main.py:180), its INGEST_BASE_URLS cases: serve refuses before
// any listener starts, naming the variable and not its value (exit 1, OQ-10).
func TestServeRefusesABadIngestBaseURLs(t *testing.T) {
	for _, raw := range []string{"", "x", `{"staging":"https://h.example"}`} {
		// Bounded: a serve that started anyway returns nil when this ends.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := run(ctx, []string{"serve"}, serveEnv(t.TempDir(), map[string]string{"INGEST_BASE_URLS": raw}), nil, io.Discard, io.Discard)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "INGEST_BASE_URLS") || (raw != "" && strings.Contains(err.Error(), raw)) {
			t.Errorf("%q: err %v, want a refusal naming INGEST_BASE_URLS", raw, err)
		}
	}
}

// TestDataDirDefaultsToData: with DATA_DIR unset the store lives in /data (tests/test_config.py#test_from_env_ok).
func TestDataDirDefaultsToData(t *testing.T) {
	var s settings
	if err := config.Load(func(string) string { return "" }, &s); err != nil {
		t.Fatal(err)
	}
	if s.DataDir != "/data" {
		t.Fatalf("DataDir %q, want /data", s.DataDir)
	}
}

// TestServeFailsAndClosesTheStoreWhenAPortIsTaken: with 9101 held, serve returns an error naming the listener and
// its port, and the store is closed: SQLite checkpoints and removes the -wal file only when its last connection closes
// (tests/test_main.py#test_run_fails_and_closes_store_when_a_port_is_taken).
func TestServeFailsAndClosesTheStoreWhenAPortIsTaken(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:9101")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	data := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = run(ctx, []string{"serve"}, serveEnv(data, nil), nil, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "ingest") || !strings.Contains(err.Error(), ":9101") {
		t.Fatalf("err %v, want a refusal naming listener ingest and :9101", err)
	}
	if _, err := os.Stat(filepath.Join(data, "webhooks-mcp.db")); err != nil {
		t.Fatalf("the store was never opened: %v", err)
	}
	if _, err := os.Stat(filepath.Join(data, "webhooks-mcp.db-wal")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("webhooks-mcp.db-wal remains (%v): the store was not closed", err)
	}
}

// TestServeRefusesADataDirItCannotUse: a DATA_DIR under a file, or (as a non-root user) a read-only one, refuses
// start with an error naming the path (tests/test_main.py#test_run_refuses_to_start_when_store_cannot_open and the
// unwritable and read-only DATA_DIR cases; the kit names the path, not the variable: Golden exceptions).
func TestServeRefusesADataDirItCannotUse(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	dirs := []string{filepath.Join(file, "data")}
	if os.Geteuid() != 0 { // root ignores directory permissions
		ro := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(ro, 0o500); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, ro)
	}
	for _, data := range dirs {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := run(ctx, []string{"serve"}, serveEnv(data, nil), nil, io.Discard, io.Discard)
		cancel()
		if err == nil || !strings.Contains(err.Error(), data) {
			t.Errorf("%s: err %v, want a refusal naming the path", data, err)
		}
	}
}

// TestServeRefusesBadOAuthSettingsNamingTheVariable: each issuer and resource tests/test_config.py refused is
// refused here, the error naming the variable and never echoing the value
// (tests/test_config.py#test_auth_refusals_name_the_variable).
func TestServeRefusesBadOAuthSettingsNamingTheVariable(t *testing.T) {
	cases := map[string][]string{
		"MCP_OAUTH_ISSUER": {"", "http://auth.example", "https://auth.example/", "https://auth.example?x=1",
			"https://auth.example#f", "https://auth.example?", "https://auth.example#", "auth.example", "https://",
			"https://exa mple", " https://auth.example", "https://auth.example\n", "https://auth.example/ ",
			"https://auth.ex\tample"},
		"MCP_OAUTH_RESOURCE": {"", "http://wm.example/mcp", "https://wm.example", "https://wm.example/",
			"https://wm.example/mcp/", "https://wm.example/MCP", "https://wm.example/x/mcp", "https://wm.example/mcp?x",
			"https://wm.example/mcp?", "https://wm.example/mcp#", "https://wm ex/mcp", "https://wm.example/mcp\n",
			"https://wm.example/m\tcp"},
	}
	for name, values := range cases {
		for _, v := range values {
			extra := map[string]string{name: v}
			if name == "MCP_OAUTH_ISSUER" && v != "" {
				extra["OIDC_ISSUER"] = v // serve refuses two issuers first otherwise; an empty one falls back to OIDC_ISSUER
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := run(ctx, []string{"serve"}, serveEnv(t.TempDir(), extra), nil, io.Discard, io.Discard)
			cancel()
			if err == nil || !strings.Contains(err.Error(), name) || (len(v) > 8 && strings.Contains(err.Error(), v)) {
				t.Errorf("%s=%q: err %v, want a refusal naming %s", name, v, err, name)
			}
		}
	}
}

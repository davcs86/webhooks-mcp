package ingest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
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

	"connectrpc.com/connect"
	"github.com/davcs86/homelab-tenant-kit/go/acl"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"google.golang.org/protobuf/proto"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/service"
	"github.com/davcs86/webhooks-mcp/api/internal/store"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
)

// Python references are to tests/test_ingest_app.py, tests/test_mcp_app.py and tests/test_main.py at webhooks-mcp
// c425368.

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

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

// env is the ingest listener over a fresh store, served on a loopback port.
type env struct {
	svc   *service.Service
	db    *kitstore.DB
	clock *fakeClock
	h     *handler
	addr  string
}

func newEnv(t *testing.T, wrap func(Events) Events) env {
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
	clock := &fakeClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	opts := service.Defaults()
	opts.Store.Now = clock.Now
	svc := service.New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err := svc.Open(ctx, opts); err != nil {
		t.Fatal(err)
	}
	var events Events = svc
	if wrap != nil {
		events = wrap(svc)
	}
	srv := newServer(events, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return env{svc: svc, db: db, clock: clock, h: srv.Handler.(*handler), addr: ln.Addr().String()}
}

func (e env) mint(t *testing.T, label string) string {
	t.Helper()
	res, err := e.svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String(label)}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.EventName
}

var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

// post sends body to path with the headers (name, value pairs) and returns the status and response body.
func (e env) post(t *testing.T, path string, body io.Reader, headers ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://"+e.addr+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func (e env) postString(t *testing.T, path, body string, headers ...string) (int, string) {
	t.Helper()
	return e.post(t, path, strings.NewReader(body), headers...)
}

// stored is a row as the goldens record it.
type stored struct {
	Payload        string  `json:"payload"`
	PayloadBytes   int64   `json:"payload_bytes"`
	SourceIP       *string `json:"source_ip"`
	IdempotencyKey *string `json:"idempotency_key"`
	EventName      string  `json:"-"`
}

func (e env) row(t *testing.T, id string) stored {
	t.Helper()
	var s stored
	err := e.db.Reader().QueryRow(`SELECT payload, payload_bytes, source_ip, idempotency_key, event_name FROM events
		WHERE event_id = ?`, id).Scan(&s.Payload, &s.PayloadBytes, &s.SourceIP, &s.IdempotencyKey, &s.EventName)
	if err != nil {
		t.Fatalf("event %s: %v", id, err)
	}
	return s
}

func (e env) count(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.db.Reader().QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func eventID(t *testing.T, body string) string {
	t.Helper()
	var r struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal([]byte(body), &r); err != nil || r.EventID == "" {
		t.Fatalf("body %q holds no event_id", body)
	}
	return r.EventID
}

// waitConns waits until the listener counts n open connections.
func (e env) waitConns(t *testing.T, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for e.h.conns.Load() != n {
		if time.Now().After(deadline) {
			t.Fatalf("%d connections open, want %d", e.h.conns.Load(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// ingestGolden is one recorded ingest exchange (tools/record-goldens/README.md).
type ingestGolden struct {
	Request struct {
		Method          string      `json:"method"`
		Path            string      `json:"path"`
		Headers         [][2]string `json:"headers"`
		Body            *string     `json:"body"`
		BodyBase64      *string     `json:"body_base64"`
		Chunked         bool        `json:"chunked"`
		Raw             bool        `json:"raw"`
		HeldConnections int64       `json:"held_connections"`
	} `json:"request"`
	Response struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	} `json:"response"`
	Stored *stored `json:"stored"`
}

func (g ingestGolden) body(t *testing.T) []byte {
	t.Helper()
	if g.Request.BodyBase64 != nil {
		b, err := base64.StdEncoding.DecodeString(*g.Request.BodyBase64)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if g.Request.Body != nil {
		return []byte(*g.Request.Body)
	}
	return nil
}

const (
	goldensDir = "../../../testdata/goldens/ingest"
	// recordedHost is the main container's address the recorder's client named in Host (trailing_slash's Location).
	recordedHost = "10.213.77.10:9101"
	// recordedPeer is the recorder's peer address; here the peer is loopback.
	recordedPeer = "10.213.77.1"
)

var eventRef = regexp.MustCompile(`\{\{event_id:(\d+)\}\}`)

// loadIngestGoldens returns every ingest golden by name, in the order they were recorded: by the seq of the event
// they answer, those answering none first.
func loadIngestGoldens(t *testing.T) ([]string, map[string]ingestGolden) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(goldensDir, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no ingest goldens: %v", err)
	}
	goldens := map[string]ingestGolden{}
	var names []string
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var g ingestGolden
		if err := json.Unmarshal(raw, &g); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		goldens[name], names = g, append(names, name)
	}
	seq := func(name string) int {
		m := eventRef.FindStringSubmatch(goldens[name].Response.Body)
		if m == nil {
			return 0
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}
	slices.SortStableFunc(names, func(a, b string) int { return seq(a) - seq(b) })
	return names, goldens
}

// send writes g's request on its own connection, byte for byte as the recorder's client sent it, and reads the
// answer.
func (e env) send(t *testing.T, g ingestGolden, path string) *http.Response {
	t.Helper()
	conn, err := net.Dial("tcp", e.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	body := g.body(t)
	var req bytes.Buffer
	fmt.Fprintf(&req, "%s %s HTTP/1.1\r\nHost: %s\r\n", g.Request.Method, path, recordedHost)
	for _, h := range g.Request.Headers {
		fmt.Fprintf(&req, "%s: %s\r\n", h[0], toLatin1(t, h[1]))
	}
	switch {
	case g.Request.Raw:
	case g.Request.Chunked:
		req.WriteString("Transfer-Encoding: chunked\r\n")
	case g.Request.Method == http.MethodPost:
		fmt.Fprintf(&req, "Content-Length: %d\r\n", len(body))
	}
	req.WriteString("\r\n")
	if g.Request.Chunked {
		for rest := body; len(rest) > 0; {
			n := min(len(rest), 64<<10)
			fmt.Fprintf(&req, "%x\r\n%s\r\n", n, rest[:n])
			rest = rest[n:]
		}
		req.WriteString("0\r\n\r\n")
	} else {
		req.Write(body)
	}
	if _, err := conn.Write(req.Bytes()); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: g.Request.Method})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// toLatin1 is s's bytes as the recorder sent them: one latin-1 byte per character.
func toLatin1(t *testing.T, s string) []byte {
	t.Helper()
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			t.Fatalf("%q is not latin-1", s)
		}
		b = append(b, byte(r))
	}
	return b
}

// recordedHeaders are the response headers the recorder records; each must be present with its value or absent.
var recordedHeaders = []string{"content-type", "connection", "allow", "location"}

// TestIngestGoldens replays every ingest golden in recording order: status, the recorded headers, the body (event
// ids mapped to the golden's references) and the stored row, or no row. content_length_non_digit's body is Go's own
// 400 text (Golden exceptions, OQ-5).
func TestIngestGoldens(t *testing.T) {
	e := newEnv(t, nil)
	corpus := e.mint(t, "corpus")
	names, goldens := loadIngestGoldens(t)
	ids := map[string]string{} // golden reference -> event id
	for _, name := range names {
		g := goldens[name]
		t.Run(name, func(t *testing.T) {
			path := strings.ReplaceAll(g.Request.Path, "minted.corpus-{{suffix}}", corpus)
			e.waitConns(t, 0)
			for range g.Request.HeldConnections {
				c, err := net.Dial("tcp", e.addr)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
			}
			e.waitConns(t, g.Request.HeldConnections)
			before := e.count(t)
			res := e.send(t, g, path)
			raw, err := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			body := string(raw)
			if res.StatusCode != g.Response.Status {
				t.Fatalf("status %d, want %d (body %q)", res.StatusCode, g.Response.Status, body)
			}
			for _, k := range recordedHeaders {
				want, recorded := g.Response.Headers[k]
				got, present := res.Header.Get(k), len(res.Header.Values(k)) > 0
				if k == "connection" && res.Close {
					// ReadResponse takes Connection: close out of the header into Close.
					got, present = "close", true
				}
				if present != recorded || got != want {
					t.Errorf("header %s: %q (present %t), want %q (present %t)", k, got, present, want, recorded)
				}
			}
			var id string
			if m := eventRef.FindStringSubmatch(g.Response.Body); m != nil {
				id = eventID(t, body)
				if known, ok := ids[m[0]]; ok && known != id {
					t.Fatalf("event %s, want %s's %s", id, m[0], known)
				}
				ids[m[0]] = id
				body = strings.ReplaceAll(body, id, m[0])
			}
			if name != "content_length_non_digit" && body != g.Response.Body {
				t.Fatalf("body %q, want %q", body, g.Response.Body)
			}
			if g.Stored == nil {
				if n := e.count(t); n != before {
					t.Fatalf("%d events stored, want none", n-before)
				}
				return
			}
			got, want := e.row(t, id), *g.Stored
			if want.SourceIP != nil && *want.SourceIP == recordedPeer {
				loopback := "127.0.0.1"
				want.SourceIP = &loopback
			}
			got.EventName = ""
			if !equalStored(got, want) {
				t.Fatalf("stored %s, want %s", show(got), show(want))
			}
		})
	}
}

func equalStored(a, b stored) bool {
	eq := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.Payload == b.Payload && a.PayloadBytes == b.PayloadBytes && eq(a.SourceIP, b.SourceIP) &&
		eq(a.IdempotencyKey, b.IdempotencyKey)
}

func show(s stored) string { b, _ := json.Marshal(s); return string(b) }

// TestPyJSONCorpus: every golden body posted to the minted endpoint parses and compacts to the stored bytes, or is
// refused with the recorded reason.
func TestPyJSONCorpus(t *testing.T) {
	names, goldens := loadIngestGoldens(t)
	n := 0
	for _, name := range names {
		g := goldens[name]
		if g.Request.Method != http.MethodPost || !strings.HasPrefix(g.Request.Path, "/hooks/minted.corpus-") || g.Request.Raw || g.Response.Status == http.StatusRequestEntityTooLarge {
			continue
		}
		n++
		payload, err := compactBody(g.body(t))
		switch {
		case g.Stored != nil && (err != nil || payload != g.Stored.Payload):
			t.Errorf("%s: stored %q (%v), want %q", name, payload, err, g.Stored.Payload)
		case g.Stored == nil && (err == nil || `{"error":"`+err.Error()+`"}` != g.Response.Body):
			t.Errorf("%s: %v, want %s", name, err, g.Response.Body)
		}
	}
	if n < 30 {
		t.Fatalf("only %d corpus bodies", n)
	}
}

// test_typed_post_stores_and_returns_201 (test_ingest_app.py:10)
func TestTypedPostStoresAndReturns201(t *testing.T) {
	e := newEnv(t, nil)
	status, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":{"x":1}}`, "X-Forwarded-For", "100.64.0.7, 10.0.0.1")
	if status != http.StatusCreated || !strings.HasSuffix(body, `"duplicate":false}`) {
		t.Fatalf("%d %s", status, body)
	}
	if s := e.row(t, eventID(t, body)); s.EventName != "a.b" || s.Payload != `{"x":1}` || *s.SourceIP != "100.64.0.7" {
		t.Fatalf("stored %+v", s)
	}
}

// test_source_ip_falls_back_to_socket_peer (test_ingest_app.py:21) and
// test_invalid_forwarded_for_falls_back_to_peer (:31)
func TestSourceIPFallsBackToThePeer(t *testing.T) {
	e := newEnv(t, nil)
	for _, xff := range []string{"", "garbage", strings.Repeat("x", 12_000), "1.2.3.4.5", "999.1.1.1", "fe80::1%eth0", "fe80::1%" + strings.Repeat("x", 12_000)} {
		var headers []string
		if xff != "" {
			headers = []string{"X-Forwarded-For", xff}
		}
		_, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, headers...)
		if s := e.row(t, eventID(t, body)); s.SourceIP == nil || *s.SourceIP != "127.0.0.1" {
			t.Errorf("X-Forwarded-For %.20q: source_ip %v", xff, s.SourceIP)
		}
	}
}

// test_valid_forwarded_for_is_stored (test_ingest_app.py:46)
func TestValidForwardedForIsStored(t *testing.T) {
	e := newEnv(t, nil)
	for xff, want := range map[string]string{"203.0.113.9": "203.0.113.9", "2001:db8::1, 10.0.0.1": "2001:db8::1", "::ffff:1.2.3.4": "::ffff:1.2.3.4"} {
		_, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "X-Forwarded-For", xff)
		if s := e.row(t, eventID(t, body)); *s.SourceIP != want {
			t.Errorf("%s: source_ip %s, want %s", xff, *s.SourceIP, want)
		}
	}
}

func want422(t *testing.T, status int, body string) {
	t.Helper()
	var r struct {
		Error string `json:"error"`
	}
	if status != http.StatusUnprocessableEntity || json.Unmarshal([]byte(body), &r) != nil || r.Error == "" {
		t.Fatalf("%d %s, want 422 with an error", status, body)
	}
}

// test_typed_rejects_non_finite_numbers (test_ingest_app.py:62) and test_minted_rejects_non_finite_numbers (:68)
func TestNonFiniteNumbersAre422(t *testing.T) {
	e := newEnv(t, nil)
	for _, body := range []string{`{"event_name":"a.b","payload":1e999}`, `{"event_name":"a.b","payload":-1e999}`,
		`{"event_name":"a.b","payload":{"x":[1,{"y":1e999}]}}`, `{"event_name":"a.b","payload":[-1e999]}`} {
		status, answer := e.postString(t, "/hooks", body)
		want422(t, status, answer)
	}
	minted := e.mint(t, "job")
	for _, body := range []string{"1e999", "-1e999", `{"a":{"b":[1e999]}}`} {
		status, answer := e.postString(t, "/hooks/"+minted, body)
		want422(t, status, answer)
	}
}

// test_deeply_nested_body_is_422 (test_ingest_app.py:74)
func TestDeeplyNestedBodyIs422(t *testing.T) {
	e := newEnv(t, nil)
	status, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":`+strings.Repeat("[", 100_000)+strings.Repeat("]", 100_000)+"}")
	want422(t, status, body)
}

// test_lone_surrogate_is_422 (test_ingest_app.py:80)
func TestLoneSurrogateIs422(t *testing.T) {
	e := newEnv(t, nil)
	status, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":"\ud800"}`)
	want422(t, status, body)
}

// test_payload_stored_compact (test_ingest_app.py:85)
func TestPayloadStoredCompact(t *testing.T) {
	e := newEnv(t, nil)
	_, body := e.postString(t, "/hooks", `{"event_name": "a.b", "payload": {"x": 1, "y": "é"}}`)
	if s := e.row(t, eventID(t, body)); s.Payload != `{"x":1,"y":"é"}` || s.PayloadBytes != int64(len(`{"x":1,"y":"é"}`)) {
		t.Fatalf("stored %+v", s)
	}
}

// test_idempotent_repeat_returns_200_same_id (test_ingest_app.py:93)
func TestIdempotentRepeatReturns200SameID(t *testing.T) {
	e := newEnv(t, nil)
	_, a := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", "k1")
	status, b := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", "k1")
	if want := `{"event_id":"` + eventID(t, a) + `","duplicate":true}`; status != http.StatusOK || b != want {
		t.Fatalf("%d %s, want 200 %s", status, b, want)
	}
}

// test_empty_idempotency_key_is_absent (test_ingest_app.py:101)
func TestEmptyIdempotencyKeyIsAbsent(t *testing.T) {
	e := newEnv(t, nil)
	sa, a := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", "")
	sb, b := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", "")
	if sa != http.StatusCreated || sb != http.StatusCreated || eventID(t, a) == eventID(t, b) {
		t.Fatalf("%d %s; %d %s", sa, a, sb, b)
	}
}

// test_idempotency_key_length_cap (test_ingest_app.py:109); the length counts latin-1 characters, one per byte.
func TestIdempotencyKeyLengthCap(t *testing.T) {
	e := newEnv(t, nil)
	ok, _ := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", strings.Repeat("k", 255))
	bad, _ := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", strings.Repeat("k", 256))
	latin, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", strings.Repeat("\xe9", 255))
	if ok != http.StatusCreated || bad != http.StatusUnprocessableEntity || latin != http.StatusCreated {
		t.Fatalf("255: %d, 256: %d, 255 latin-1: %d", ok, bad, latin)
	}
	if s := e.row(t, eventID(t, body)); *s.IdempotencyKey != strings.Repeat("é", 255) {
		t.Fatalf("stored key %q", *s.IdempotencyKey)
	}
}

// TestIdempotencyKeyIsTheFirstHeader: Starlette's headers.get takes the first of repeated headers.
func TestIdempotencyKeyIsTheFirstHeader(t *testing.T) {
	e := newEnv(t, nil)
	_, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`, "Idempotency-Key", "first", "Idempotency-Key", "second")
	if s := e.row(t, eventID(t, body)); s.IdempotencyKey == nil || *s.IdempotencyKey != "first" {
		t.Fatalf("stored key %v", s.IdempotencyKey)
	}
}

// test_typed_rejects_bad_bodies_with_422 (test_ingest_app.py:130)
func TestTypedRejectsBadBodiesWith422(t *testing.T) {
	e := newEnv(t, nil)
	for _, body := range []string{"not json", "[1,2]", `"x"`, "null", `{"payload":1}`, `{"event_name":"A.b","payload":1}`,
		`{"event_name":"a.b"}`, `{"event_name":"minted.x-aaaaaaaaaaaa","payload":1}`, `{"event_name":5,"payload":1}`} {
		status, answer := e.postString(t, "/hooks", body)
		want422(t, status, answer)
	}
}

// test_error_does_not_echo_body (test_ingest_app.py:135)
func TestErrorDoesNotEchoTheBody(t *testing.T) {
	e := newEnv(t, nil)
	if _, body := e.postString(t, "/hooks", `{"event_name":"A.b","payload":"sekret-value"}`); strings.Contains(body, "sekret-value") {
		t.Fatalf("body %s echoes the payload", body)
	}
}

// test_payload_null_is_accepted (test_ingest_app.py:140)
func TestPayloadNullIsAccepted(t *testing.T) {
	e := newEnv(t, nil)
	if status, body := e.postString(t, "/hooks", `{"event_name":"a.b","payload":null}`); status != http.StatusCreated {
		t.Fatalf("%d %s", status, body)
	}
}

// test_minted_post_stores_whole_body (test_ingest_app.py:145)
func TestMintedPostStoresTheWholeBody(t *testing.T) {
	e := newEnv(t, nil)
	name := e.mint(t, "job")
	status, body := e.postString(t, "/hooks/"+name, `{"event_name": "ignored", "payload": {"y": 2}}`)
	if s := e.row(t, eventID(t, body)); status != http.StatusCreated || s.EventName != name || s.Payload != `{"event_name":"ignored","payload":{"y":2}}` {
		t.Fatalf("%d, stored %+v", status, s)
	}
}

// test_minted_accepts_any_json_value (test_ingest_app.py:158)
func TestMintedAcceptsAnyJSONValue(t *testing.T) {
	e := newEnv(t, nil)
	status, body := e.postString(t, "/hooks/"+e.mint(t, "job"), "[1,2]")
	if s := e.row(t, eventID(t, body)); status != http.StatusCreated || s.Payload != "[1,2]" {
		t.Fatalf("%d, stored %+v", status, s)
	}
}

// test_unknown_minted_name_is_404 (test_ingest_app.py:165)
func TestUnknownMintedNameIs404(t *testing.T) {
	e := newEnv(t, nil)
	if status, _ := e.postString(t, "/hooks/minted.nope-aaaaaaaaaaaa", "{}"); status != http.StatusNotFound {
		t.Fatalf("status %d", status)
	}
}

// test_expired_minted_name_is_404 (test_ingest_app.py:169)
func TestExpiredMintedNameIs404(t *testing.T) {
	e := newEnv(t, nil)
	name := e.mint(t, "job")
	e.clock.advance(wm.EventTTL + time.Second)
	if status, body := e.postString(t, "/hooks/"+name, `{"a":1}`); status != http.StatusNotFound || body != `{"error":"unknown or expired webhook name"}` {
		t.Fatalf("%d %s", status, body)
	}
}

// test_minted_rejects_non_json_with_422 (test_ingest_app.py:176)
func TestMintedRejectsNonJSONWith422(t *testing.T) {
	e := newEnv(t, nil)
	status, body := e.postString(t, "/hooks/"+e.mint(t, "job"), "not json")
	want422(t, status, body)
}

// test_minted_idempotency (test_ingest_app.py:182)
func TestMintedIdempotency(t *testing.T) {
	e := newEnv(t, nil)
	name := e.mint(t, "job")
	a, _ := e.postString(t, "/hooks/"+name, `{"a":1}`, "Idempotency-Key", "k")
	b, _ := e.postString(t, "/hooks/"+name, `{"a":1}`, "Idempotency-Key", "k")
	if a != http.StatusCreated || b != http.StatusOK {
		t.Fatalf("%d then %d", a, b)
	}
}

// test_body_over_cap_is_413 (test_ingest_app.py:190), test_minted_body_over_cap_is_413 (:195) and
// test_chunked_body_over_cap_is_413 (:201); the cap itself is accepted (goldens cap_exact, cap_plus_one).
func TestBodyOverCapIs413(t *testing.T) {
	e := newEnv(t, nil)
	name := e.mint(t, "job")
	over := strings.Repeat("x", wm.MaxBodyBytes+1)
	for _, path := range []string{"/hooks", "/hooks/" + name} {
		if status, body := e.postString(t, path, over); status != http.StatusRequestEntityTooLarge || body != `{"error":"body too large"}` {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	// A client that sends all of a large declared body still reads the 413: the rest is read after the answer.
	if status, _ := e.postString(t, "/hooks", strings.Repeat("x", 8<<20)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("8 MiB declared: %d", status)
	}
	var chunks []io.Reader
	for range 40 { // 320 KiB, no Content-Length
		chunks = append(chunks, strings.NewReader(strings.Repeat("x", 8192)))
	}
	if status, _ := e.post(t, "/hooks", struct{ io.Reader }{io.MultiReader(chunks...)}); status != http.StatusRequestEntityTooLarge {
		t.Errorf("chunked: %d", status)
	}
}

// test_healthz (test_ingest_app.py:209), test_mcp_route_absent (:213) and test_get_hooks_is_405 (:217)
func TestHealthzAndOtherRoutes(t *testing.T) {
	e := newEnv(t, nil)
	get := func(path string) (int, string) {
		res, err := client.Get("http://" + e.addr + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if status, body := get("/healthz"); status != http.StatusOK || body != `{"status":"ok"}` {
		t.Errorf("/healthz: %d %q", status, body)
	}
	if status, _ := e.postString(t, "/mcp", "{}"); status != http.StatusNotFound {
		t.Errorf("POST /mcp: %d", status)
	}
	if status, _ := get("/hooks"); status != http.StatusMethodNotAllowed {
		t.Errorf("GET /hooks: %d", status)
	}
	res, err := client.Head("http://" + e.addr + "/healthz")
	if err != nil || res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "application/json" {
		t.Errorf("HEAD /healthz: %v %v", res, err)
	}
}

// test_minted_flow_end_to_end (test_mcp_app.py:272): mint, post to the URL's path, wait for it, list it, expire it.
func TestMintedFlowEndToEnd(t *testing.T) {
	e := newEnv(t, nil)
	e.svc.Configure(map[string]string{"default": "https://hooks.example"})
	res, err := e.svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String("seam")}))
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimPrefix(res.Msg.Urls["default"], "https://hooks.example")
	body := `{"event_name":"ignored","payload":{"n":1},"extra":[1,2]}`
	if status, answer := e.postString(t, path, body); status != http.StatusCreated {
		t.Fatalf("%s: %d %s", path, status, answer)
	}
	waited, err := e.svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String(res.Msg.EventName), TimeoutS: 1}))
	if err != nil {
		t.Fatal(err)
	}
	listed, err := e.svc.ListEvents(context.Background(), connect.NewRequest(&apiv1.ListEventsRequest{EventName: proto.String(res.Msg.EventName), PageSize: 20}))
	if err != nil {
		t.Fatal(err)
	}
	if waited.Msg.Events[0].GetPayload() != body || listed.Msg.Events[0].GetPayload() != body {
		t.Fatalf("waited %v listed %v", waited.Msg, listed.Msg)
	}
	e.clock.advance(wm.EventTTL + time.Second)
	if status, _ := e.postString(t, path, body); status != http.StatusNotFound {
		t.Fatalf("after expiry: %d", status)
	}
}

// heldEvents holds every Ingest at a gate, counting arrivals, as the legacy tests' held_insert does.
type heldEvents struct {
	Events
	arrived chan struct{}
	gate    chan struct{}
}

func (h heldEvents) Ingest(ctx context.Context, name, payload string, ip, key *string) (store.Event, bool, error) {
	h.arrived <- struct{}{}
	<-h.gate
	return h.Events.Ingest(ctx, name, payload, ip, key)
}

func hold() (func(Events) Events, *heldEvents) {
	held := &heldEvents{arrived: make(chan struct{}, 100), gate: make(chan struct{})}
	return func(e Events) Events { held.Events = e; return held }, held
}

// test_requests_waiting_for_the_writer_hold_no_parsed_tree (test_ingest_app.py:249), both endpoints, WM-03: with 30
// requests held before their insert, the live heap holds no parsed tree (one is ~9 MB here).
func TestRequestsWaitingForTheWriterHoldNoParsedTree(t *testing.T) {
	objects := strings.Repeat("{},", 86_999) + "{}"
	for _, minted := range []bool{false, true} {
		t.Run("minted="+strconv.FormatBool(minted), func(t *testing.T) {
			wrap, held := hold()
			e := newEnv(t, wrap)
			path, body := "/hooks", `{"event_name":"a.b","payload":[`+objects+`]}`
			if minted {
				path, body = "/hooks/"+e.mint(t, "job"), "["+objects+"]"
			}
			if len(body) > wm.MaxBodyBytes {
				t.Fatalf("body %d bytes", len(body))
			}
			if tree := heapAfter(func() any { v, _ := parseJSON([]byte(body)); return v }); tree < 5e6 {
				t.Fatalf("one parsed tree is %d bytes; the test needs it large", tree)
			}
			var wg sync.WaitGroup
			statuses := make(chan int, 30)
			for range 30 {
				wg.Go(func() {
					status, _ := e.postString(t, path, body)
					statuses <- status
				})
			}
			for range 30 {
				<-held.arrived
			}
			peak := heapAfter(func() any { return nil })
			close(held.gate)
			wg.Wait()
			close(statuses)
			for s := range statuses {
				if s != http.StatusCreated {
					t.Fatalf("status %d", s)
				}
			}
			if peak > 60e6 {
				t.Fatalf("live heap %d bytes with 30 requests held", peak)
			}
		})
	}
}

// heapAfter returns the live heap, after a collection, while keep's result is still reachable.
func heapAfter(keep func() any) uint64 {
	var m runtime.MemStats
	v := keep()
	runtime.GC()
	runtime.ReadMemStats(&m)
	runtime.KeepAlive(v)
	return m.HeapAlloc
}

// test_ingest_listener_has_its_own_lower_concurrency_limit (test_main.py:267), with the recorded count: uvicorn's
// limit counts open connections, the requesting one included, so 31 requests are served while held and the next
// gets 503.
func TestAtMost31RequestsInFlight(t *testing.T) {
	wrap, held := hold()
	e := newEnv(t, wrap)
	n := wm.IngestMaxConcurrentRequests + 8
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		done := make(chan struct{})
		wg.Go(func() {
			defer close(done)
			codes[i], _ = e.postString(t, "/hooks", `{"event_name":"a.b","payload":1}`)
		})
		// One at a time, so each request sees the ones already in flight: held at the writer, or answered.
		select {
		case <-held.arrived:
		case <-done:
		}
	}
	close(held.gate)
	wg.Wait()
	served := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			served++
		case http.StatusServiceUnavailable:
		default:
			t.Fatalf("status %d", c)
		}
	}
	if served != wm.IngestMaxConcurrentRequests-1 {
		t.Fatalf("%d served, want %d", served, wm.IngestMaxConcurrentRequests-1)
	}
}

// TestIngestServerTimeouts: uvicorn's keep-alive, a header timeout, and no Server header.
func TestIngestServerTimeouts(t *testing.T) {
	srv := newServer(nil, nil)
	if srv.IdleTimeout != 5*time.Second || srv.ReadHeaderTimeout != wm.IngestReadHeaderSeconds*time.Second {
		t.Fatalf("idle %v, read header %v", srv.IdleTimeout, srv.ReadHeaderTimeout)
	}
	e := newEnv(t, nil)
	res, err := client.Get("http://" + e.addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if s := res.Header.Values("Server"); len(s) != 0 {
		t.Fatalf("Server header %v", s)
	}
}

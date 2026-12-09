package service_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/davcs86/homelab-tenant-kit/go/acl"
	identityv1 "github.com/davcs86/homelab-tenant-kit/go/gen/tenantkit/identity/v1"
	"github.com/davcs86/homelab-tenant-kit/go/gen/tenantkit/identity/v1/identityv1connect"
	"github.com/davcs86/homelab-tenant-kit/go/identity/local"
	"github.com/davcs86/homelab-tenant-kit/go/identity/sessionsvc"
	"github.com/davcs86/homelab-tenant-kit/go/rpc"
	"github.com/davcs86/homelab-tenant-kit/go/session"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"google.golang.org/protobuf/proto"

	aclfiles "github.com/davcs86/webhooks-mcp/api/acl"
	"github.com/davcs86/webhooks-mcp/api/internal/service"
	"github.com/davcs86/webhooks-mcp/api/internal/store/migrations"
	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
	apiv1connect "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1/webhooksmcpv1connect"
)

const internalToken = "test-internal-token-0123456789abcdef"

type env struct {
	db       *kitstore.DB
	sessions identityv1connect.SessionServiceClient
	client   apiv1connect.WebhooksMcpServiceClient
	log      *syncBuffer
}

// syncBuffer collects the service's log lines; the server writes them on its own goroutines.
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

// newEnv serves the service and the kit's session service behind the kit's real chain over a fresh,
// migrated database.
func newEnv(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	roles, err := acl.LoadRoles(aclfiles.FS, "roles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	db, err := kitstore.Open(ctx, kitstore.Config{Driver: "sqlite", DataDir: t.TempDir(), Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Run(ctx, db, roles); err != nil {
		t.Fatal(err)
	}
	internal, err := rpc.InternalTokenAuthenticator(internalToken)
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := session.NewManager(db, internal, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	discard := slog.New(slog.NewJSONHandler(io.Discard, nil))
	signIn, err := sessionsvc.New(db, local.NewSource(db), sessions, roles, sessionsvc.AuthModeLocal, discard)
	if err != nil {
		t.Fatal(err)
	}
	methods := maps.Clone(apiv1.Methods)
	maps.Copy(methods, identityv1.Methods)
	chain := rpc.NewHandler(methods, []rpc.Authenticator{internal, sessions}, acl.NewAuthorizer(db, roles), rpc.WithLogger(discard))
	logs := &syncBuffer{}
	svc := service.New(db, slog.New(slog.NewJSONHandler(logs, nil)))
	if err := svc.Open(ctx, service.Defaults()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(apiv1connect.NewWebhooksMcpServiceHandler(svc, chain))
	mux.Handle(identityv1connect.NewSessionServiceHandler(signIn, chain))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return env{
		db:       db,
		sessions: identityv1connect.NewSessionServiceClient(srv.Client(), srv.URL),
		client:   apiv1connect.NewWebhooksMcpServiceClient(srv.Client(), srv.URL),
		log:      logs,
	}
}

// signIn creates a user holding roles, signs them in as the UI server does, and returns their session token.
func (e env) signIn(t *testing.T, username string, roles ...string) (userID, token string) {
	t.Helper()
	ctx := context.Background()
	const password = "a test password, long enough"
	id, err := local.Create(ctx, e.db, username, password, roles...)
	if err != nil {
		t.Fatal(err)
	}
	req := connect.NewRequest(&identityv1.SignInRequest{Username: username, Password: password, ClientAddress: "192.0.2.1"})
	req.Header().Set("Authorization", "Bearer "+internalToken)
	res, err := e.sessions.SignIn(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	return id, res.Msg.GetSessionToken()
}

func as[T any](token string, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+internalToken)
	req.Header().Set(rpc.SessionHeader, token)
	return req
}

// TestReaderReachesEveryTool: roles.yaml gives reader every tool's permission.
func TestReaderReachesEveryTool(t *testing.T) {
	e := newEnv(t)
	_, token := e.signIn(t, "tester", "reader")
	ctx := context.Background()
	calls := map[string]func() error{
		"ListEvents": func() error {
			_, err := e.client.ListEvents(ctx, as(token, &apiv1.ListEventsRequest{EventName: proto.String("a.b")}))
			return err
		},
		"GetEvent": func() error {
			_, err := e.client.GetEvent(ctx, as(token, &apiv1.GetEventRequest{EventId: proto.String("x")}))
			if connect.CodeOf(err) == connect.CodeNotFound {
				return nil
			}
			return err
		},
		"WaitForEvent": func() error {
			_, err := e.client.WaitForEvent(ctx, as(token, &apiv1.WaitForEventRequest{EventName: proto.String("a.b")}))
			return err
		},
		"MintWebhookUrl": func() error {
			_, err := e.client.MintWebhookUrl(ctx, as(token, &apiv1.MintWebhookUrlRequest{Label: proto.String("x")}))
			return err
		},
		"ListEventNames": func() error {
			_, err := e.client.ListEventNames(ctx, as(token, &apiv1.ListEventNamesRequest{}))
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUserWithoutRoleIsDenied(t *testing.T) {
	e := newEnv(t)
	_, token := e.signIn(t, "tester")
	_, err := e.client.ListEventNames(context.Background(), as(token, &apiv1.ListEventNamesRequest{}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("err %v, want permission_denied", err)
	}
}

// Ports of tests/test_mcp_app.py and the wait tests of tests/test_store.py at webhooks-mcp c425368, each citing its
// Python test. The tools' clamps and errors are the service's; the compat wire renders them (tools_test.go).

func newService(t *testing.T, adjust func(*service.Options)) *service.Service {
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
	svc := service.New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	opts := service.Defaults()
	if adjust != nil {
		adjust(&opts)
	}
	if err := svc.Open(ctx, opts); err != nil {
		t.Fatal(err)
	}
	return svc
}

func ingest(t *testing.T, svc *service.Service, name, payload string) string {
	t.Helper()
	ev, _, err := svc.Ingest(context.Background(), name, payload, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ev.EventID
}

func listEvents(t *testing.T, svc *service.Service, msg *apiv1.ListEventsRequest) *apiv1.ListEventsResponse {
	t.Helper()
	res, err := svc.ListEvents(context.Background(), connect.NewRequest(msg))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

func waitFor(t *testing.T, svc *service.Service, name string, after int64, timeout float64) *apiv1.WaitForEventResponse {
	t.Helper()
	res, err := svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{
		EventName: proto.String(name), AfterSeq: after, TimeoutS: timeout}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg
}

func eventPayloads(evs []*apiv1.Event) []string {
	out := []string{}
	for _, ev := range evs {
		if ev.Payload == nil {
			out = append(out, "<unset>")
		} else {
			out = append(out, ev.GetPayload())
		}
	}
	return out
}

// wantCode fails unless err is a connect error with code and exactly message.
func wantCode(t *testing.T, err error, code connect.Code, message string) {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != code || ce.Message() != message {
		t.Fatalf("err %v, want %s %q", err, code, message)
	}
}

// test_list_events_inlines_small_and_truncates_large (test_mcp_app.py:33)
func TestListEventsInlinesSmallAndTruncatesLarge(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", `{"s":1}`)
	ingest(t, svc, "a.b", `{"big":"`+strings.Repeat("x", 5000)+`"}`)
	r := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), PageSize: 20})
	small, large := r.Events[0], r.Events[1]
	if small.GetPayload() != `{"s":1}` || small.PayloadTruncated {
		t.Fatalf("small event %v", small)
	}
	if large.Payload != nil || !large.PayloadTruncated {
		t.Fatalf("large event %v, want payload unset and payload_truncated", large)
	}
	if r.NextAfterSeq != large.Seq {
		t.Fatalf("next_after_seq %d, want %d", r.NextAfterSeq, large.Seq)
	}
}

// test_get_event_returns_full_large_payload (test_mcp_app.py:42)
func TestGetEventReturnsFullLargePayload(t *testing.T) {
	svc := newService(t, nil)
	big := `{"big":"` + strings.Repeat("x", 5000) + `"}`
	id := ingest(t, svc, "a.b", big)
	res, err := svc.GetEvent(context.Background(), connect.NewRequest(&apiv1.GetEventRequest{EventId: proto.String(id)}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Msg.GetPayload() != big || res.Msg.PayloadTruncated || res.Msg.EventId != id || res.Msg.EventName != "a.b" {
		t.Fatalf("get_event %v", res.Msg)
	}
}

// test_get_event_unknown_raises_not_found (test_mcp_app.py:52); the empty id is the service's own check too.
func TestGetEventUnknownIsNotFound(t *testing.T) {
	svc := newService(t, nil)
	for _, id := range []string{"nope", ""} {
		_, err := svc.GetEvent(context.Background(), connect.NewRequest(&apiv1.GetEventRequest{EventId: proto.String(id)}))
		wantCode(t, err, connect.CodeNotFound, id)
	}
}

// test_list_events_empty_keeps_cursor (test_mcp_app.py:57)
func TestListEventsEmptyKeepsCursor(t *testing.T) {
	svc := newService(t, nil)
	r := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), AfterSeq: 7, PageSize: 20})
	if len(r.Events) != 0 || r.NextAfterSeq != 7 {
		t.Fatalf("got %v, want no events and next_after_seq 7", r)
	}
}

// test_page_size_is_clamped (test_mcp_app.py:61)
func TestPageSizeIsClamped(t *testing.T) {
	svc := newService(t, nil)
	for i := range 105 {
		ingest(t, svc, "a.b", strconv.Itoa(i))
	}
	for _, c := range []struct {
		after, size int64
		want        int
	}{{0, 0, 1}, {0, 10_000, 100}, {-3, 2, 2}, {0, -5, 1}} {
		r := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), AfterSeq: c.after, PageSize: c.size})
		if len(r.Events) != c.want {
			t.Errorf("after_seq %d page_size %d: %d events, want %d", c.after, c.size, len(r.Events), c.want)
		}
	}
}

// test_bad_event_name_is_invalid_argument (test_mcp_app.py:70)
func TestBadEventNameIsInvalidArgument(t *testing.T) {
	svc := newService(t, nil)
	ctx := context.Background()
	for _, bad := range []string{"", "Bad Name", strings.Repeat("a", 129)} {
		_, err := svc.ListEvents(ctx, connect.NewRequest(&apiv1.ListEventsRequest{EventName: proto.String(bad)}))
		wantCode(t, err, connect.CodeInvalidArgument, "event_name")
		_, err = svc.WaitForEvent(ctx, connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String(bad)}))
		wantCode(t, err, connect.CodeInvalidArgument, "event_name")
	}
	// The name is checked before the timeout, as the legacy tool did.
	_, err := svc.WaitForEvent(ctx, connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String("Bad"), TimeoutS: math.NaN()}))
	wantCode(t, err, connect.CodeInvalidArgument, "event_name")
}

// test_wait_clamps_and_never_raises (test_mcp_app.py:77)
func TestWaitClampsAndNeverRaises(t *testing.T) {
	svc := newService(t, nil)
	for _, c := range []struct {
		after   int64
		timeout float64
	}{{1_000_000_000, 0.05}, {-5, 0.05}, {0, -3}} {
		if r := waitFor(t, svc, "a.b", c.after, c.timeout); len(r.Events) != 0 {
			t.Errorf("after_seq %d timeout_s %v: %v", c.after, c.timeout, r)
		}
	}
	if r := waitFor(t, svc, "a.b", -5, 0); r.NextAfterSeq != 0 {
		t.Fatalf("next_after_seq %d, want the clamped cursor 0", r.NextAfterSeq)
	}
}

// test_wait_returns_new_event (test_mcp_app.py:83)
func TestWaitReturnsNewEvent(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", "1")
	r := waitFor(t, svc, "a.b", 0, 1)
	if len(r.Events) != 1 || r.NextAfterSeq != r.Events[0].Seq {
		t.Fatalf("got %v", r)
	}
}

// test_wait_timeout_above_max_is_clamped (test_mcp_app.py:89): the maximum comes from the service's Options.
func TestWaitTimeoutAboveMaxIsClamped(t *testing.T) {
	svc := newService(t, func(o *service.Options) { o.WaitMax = 100 * time.Millisecond })
	done := make(chan error, 1)
	go func() {
		_, err := svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String("a.b"), TimeoutS: 999}))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout_s 999 was not clamped to the maximum")
	}
}

// test_mint_returns_one_url_per_base (test_mcp_app.py:96)
func TestMintReturnsOneURLPerBase(t *testing.T) {
	svc := newService(t, nil)
	bases := map[string]string{"default": "https://hooks.example", "staging": "http://hooks.staging.example:9101"}
	svc.Configure(bases)
	res, err := svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String("backfill")}))
	if err != nil {
		t.Fatal(err)
	}
	m := res.Msg
	want := map[string]string{}
	for k, v := range bases {
		want[k] = v + "/hooks/" + m.EventName
	}
	if !maps.Equal(m.Urls, want) || !strings.HasPrefix(m.EventName, "minted.backfill-") || m.ExpiresAt == "" {
		t.Fatalf("mint %v, want urls %v", m, want)
	}
}

// test_mint_rejects_bad_label (test_mcp_app.py:105)
func TestMintRejectsBadLabel(t *testing.T) {
	svc := newService(t, nil)
	for _, label := range []string{"Bad Label", "", strings.Repeat("a", 33), "-a", "a_b", "a\n"} {
		_, err := svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String(label)}))
		wantCode(t, err, connect.CodeInvalidArgument, "label")
	}
	_, err := svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String(strings.Repeat("a", 32))}))
	if err != nil {
		t.Fatalf("a 32-character label: %v", err)
	}
}

// test_mint_maps_store_value_error (test_mcp_app.py:110): a label whose name the store refuses is INVALID_ARGUMENT.
func TestMintMapsTheStoresInvalidName(t *testing.T) {
	svc := newService(t, func(o *service.Options) { o.Store.MaxEventNameChars = 10 })
	_, err := svc.MintWebhookUrl(context.Background(), connect.NewRequest(&apiv1.MintWebhookUrlRequest{Label: proto.String("ok")}))
	wantCode(t, err, connect.CodeInvalidArgument, "label")
}

// test_list_event_names_counts (test_mcp_app.py:119)
func TestListEventNamesCounts(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", "1")
	ingest(t, svc, "a.b", "2")
	ingest(t, svc, "c.d", "3")
	res, err := svc.ListEventNames(context.Background(), connect.NewRequest(&apiv1.ListEventNamesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	want := &apiv1.ListEventNamesResponse{Names: []*apiv1.NameCount{{EventName: "a.b", Count: 2}, {EventName: "c.d", Count: 1}}}
	if !proto.Equal(res.Msg, want) {
		t.Fatalf("got %v, want %v", res.Msg, want)
	}
}

// test_wait_non_finite_timeout_is_invalid_argument (test_mcp_app.py:201): Connect can carry them; JSON-RPC cannot.
func TestWaitNonFiniteTimeoutIsInvalidArgument(t *testing.T) {
	svc := newService(t, nil)
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		_, err := svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String("a.b"), TimeoutS: bad}))
		wantCode(t, err, connect.CodeInvalidArgument, "timeout_s")
	}
}

// test_huge_after_seq_is_clamped (test_mcp_app.py:218), within int64: beyond it the kit refuses the argument (OQ-4).
func TestLargestAfterSeqFindsNothing(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", "1")
	r := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), AfterSeq: math.MaxInt64, PageSize: 20})
	w := waitFor(t, svc, "a.b", math.MaxInt64, 0)
	if len(r.Events) != 0 || len(w.Events) != 0 || r.NextAfterSeq != math.MaxInt64 {
		t.Fatalf("list %v wait %v", r, w)
	}
}

// test_wait_for_event_truncates_without_loading_large_payloads (test_mcp_app.py:238), the service's half.
func TestWaitForEventTruncatesLargePayloads(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", `{"big":"`+strings.Repeat("x", 5000)+`"}`)
	r := waitFor(t, svc, "a.b", 0, 0)
	if !r.Events[0].PayloadTruncated || r.Events[0].Payload != nil {
		t.Fatalf("got %v", r.Events[0])
	}
}

// test_stored_null_payload_is_returned_not_truncated (test_mcp_app.py:253), the service's half.
func TestStoredNullPayloadIsReturnedNotTruncated(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", "null")
	l := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), PageSize: 20})
	w := waitFor(t, svc, "a.b", 0, 0)
	for _, ev := range []*apiv1.Event{l.Events[0], w.Events[0]} {
		if ev.Payload == nil || ev.GetPayload() != "null" || ev.PayloadTruncated {
			t.Fatalf("got %v, want the payload null and no payload_truncated", ev)
		}
	}
}

// test_payload_truncated_follows_the_threshold_the_store_used (test_mcp_app.py:295), the service's half: the flag
// comes from the limit the list used.
func TestPayloadTruncatedFollowsTheInlineLimit(t *testing.T) {
	svc := newService(t, func(o *service.Options) { o.InlineBytes = 9 })
	ingest(t, svc, "a.b", `"1234567"`)
	ingest(t, svc, "a.b", `"12345678"`)
	l := listEvents(t, svc, &apiv1.ListEventsRequest{EventName: proto.String("a.b"), PageSize: 20})
	w := waitFor(t, svc, "a.b", 0, 0)
	for _, evs := range [][]*apiv1.Event{l.Events, w.Events} {
		if got := eventPayloads(evs); !slices.Equal(got, []string{`"1234567"`, "<unset>"}) || evs[0].PayloadTruncated || !evs[1].PayloadTruncated {
			t.Fatalf("payloads %v, flags %t %t", got, evs[0].PayloadTruncated, evs[1].PayloadTruncated)
		}
	}
}

// test_wait_returns_immediately_when_events_exist (test_store.py:94)
func TestWaitReturnsImmediatelyWhenEventsExist(t *testing.T) {
	svc := newService(t, nil)
	ingest(t, svc, "a.b", "1")
	start := time.Now()
	r := waitFor(t, svc, "a.b", 0, 5)
	if d := time.Since(start); !slices.Equal(eventPayloads(r.Events), []string{"1"}) || d >= 100*time.Millisecond {
		t.Fatalf("got %v after %v", eventPayloads(r.Events), d)
	}
}

// test_wait_wakes_on_insert (test_store.py:102)
func TestWaitWakesOnInsert(t *testing.T) {
	svc := newService(t, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(50 * time.Millisecond)
		_, _, _ = svc.Ingest(context.Background(), "a.b", "7", nil, nil)
	}()
	start := time.Now()
	r := waitFor(t, svc, "a.b", 0, 5)
	<-done
	if d := time.Since(start); !slices.Equal(eventPayloads(r.Events), []string{"7"}) || d >= time.Second {
		t.Fatalf("got %v after %v", eventPayloads(r.Events), d)
	}
}

// test_wait_times_out_empty (test_store.py:115)
func TestWaitTimesOutEmpty(t *testing.T) {
	svc := newService(t, nil)
	if r := waitFor(t, svc, "a.b", 0, 0.05); len(r.Events) != 0 {
		t.Fatalf("got %v", r)
	}
}

// test_wait_ignores_other_names (test_store.py:119)
func TestWaitIgnoresOtherNames(t *testing.T) {
	svc := newService(t, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(20 * time.Millisecond)
		_, _, _ = svc.Ingest(context.Background(), "x.y", "1", nil, nil)
	}()
	r := waitFor(t, svc, "a.b", 0, 0.2)
	<-done
	if len(r.Events) != 0 {
		t.Fatalf("got %v", r)
	}
}

// test_waiter_woken_when_inserting_task_cancelled_after_commit (test_store.py:228): a cancelled caller's insert still
// commits and still wakes the waits.
func TestWaiterWokenWhenTheInsertingCallerIsCancelled(t *testing.T) {
	svc := newService(t, nil)
	got := make(chan *apiv1.WaitForEventResponse, 1)
	go func() {
		res, err := svc.WaitForEvent(context.Background(), connect.NewRequest(&apiv1.WaitForEventRequest{EventName: proto.String("a.b"), TimeoutS: 5}))
		if err != nil {
			got <- nil
			return
		}
		got <- res.Msg
	}()
	time.Sleep(20 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := svc.Ingest(ctx, "a.b", "1", nil, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-got:
		if r == nil || !slices.Equal(eventPayloads(r.Events), []string{"1"}) {
			t.Fatalf("got %v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the wait was not woken")
	}
}

// TestWaitEndsAtShutdown: Close wakes a wait in flight, which answers an empty page at once, as do later waits.
func TestWaitEndsAtShutdown(t *testing.T) {
	svc := newService(t, nil)
	go func() {
		time.Sleep(50 * time.Millisecond)
		svc.Close()
	}()
	start := time.Now()
	r := waitFor(t, svc, "a.b", 3, 25)
	if d := time.Since(start); len(r.Events) != 0 || r.NextAfterSeq != 3 || d >= time.Second {
		t.Fatalf("got %v after %v", r, d)
	}
	start = time.Now()
	if waitFor(t, svc, "a.b", 0, 25); time.Since(start) >= time.Second {
		t.Fatal("a wait after Close blocked")
	}
}

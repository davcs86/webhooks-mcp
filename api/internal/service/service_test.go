package service_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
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
	mux := http.NewServeMux()
	mux.Handle(apiv1connect.NewWebhooksMcpServiceHandler(service.New(db, slog.New(slog.NewJSONHandler(logs, nil))), chain))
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

// TestReaderReachesEveryTool: roles.yaml gives reader every tool's permission; the tools themselves are not written yet.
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
		if err := call(); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Errorf("%s: err %v, want unimplemented", name, err)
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

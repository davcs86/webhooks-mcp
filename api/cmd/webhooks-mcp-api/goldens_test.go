package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/identity"
	"github.com/davcs86/homelab-tenant-kit/go/mcp"
	"github.com/davcs86/homelab-tenant-kit/go/useradmin"

	"github.com/davcs86/webhooks-mcp/api/internal/service"
)

// The http goldens were recorded against this issuer and resource (tools/record-goldens/record.sh); both appear in
// recorded headers and bodies, so the replay serves the issuer at the same address.
const (
	goldenIssuer     = "https://auth.example:8443"
	goldenIssuerHost = "auth.example:8443"
	goldenResource   = "https://wm.example/mcp"
	goldenKID        = "golden-1"
	goldenSubject    = "golden"
)

// goldenSettings are the MCP listener's settings as the edge sets them (platform-tenant.yml): no access tokens.
var goldenSettings = mcp.Settings{OAuthIssuer: goldenIssuer, OAuthResource: goldenResource}

var (
	goldenScopes = []string{"webhooks-mcp", "groups", "openid", "profile"}
	goldenGroups = []string{"webhooks-mcp", "webhooks-mcp-reader"}
)

// goldenTokenChanges are the claims each token kind changes from the ok token, as issuer.py's KINDS: nil drops the
// claim, and exp is relative to now.
var goldenTokenChanges = map[string]map[string]any{
	"ok":              {},
	"noscope":         {"scp": []string{"webhooks-mcp"}},
	"no_groups_scope": {"scp": without(goldenScopes, "groups")},
	"no_openid":       {"scp": without(goldenScopes, "openid")},
	"no_profile":      {"scp": without(goldenScopes, "profile")},
	"scope_string":    {"scp": nil, "scope": strings.Join(goldenScopes, " ")},
	"no_reader_group": {"groups": []string{"webhooks-mcp"}},
	"no_groups_claim": {"groups": nil},
	"wrong_audience":  {"aud": "https://wm.example/other"},
	"expired":         {"exp": int64(-3600)},
	"unknown_kid":     {},
}

// goldenLiteralAuth are the Authorization values record.py sends as they are (LITERAL_AUTH).
var goldenLiteralAuth = map[string][]string{
	"none":         nil,
	"basic":        {"Basic c2FtcGxl"},
	"invalid":      {"Bearer not-a-valid-token"},
	"empty_bearer": {"Bearer "},
	"double_space": {"Bearer  t"},
	"two_words":    {"Bearer a b"},
	"non_ascii":    {"Bearer \xff\xfe"},
}

// noAccountBody is the kit's one answer to a token whose subject has no usable account (mcp/server.go noAccount).
const noAccountBody = `{"error":"no usable account for this identity: sign in once through the web app (holding a role group), ` +
	`or ask an operator to create or link one"}`

// httpException is the kit's answer to an http golden it answers differently, and the Golden exceptions row (Phase 3
// plan) allowing it: served as another golden is, or refused with status and body.
type httpException struct {
	servedAs string
	status   int
	body     string
	basis    string
}

var httpExceptions = map[string]httpException{
	"refused_no_openid":      {servedAs: "served_scope_string", basis: "OQ-9 (owner): advertised scopes are never required"},
	"refused_no_profile":     {servedAs: "served_scope_string", basis: "OQ-9 (owner): advertised scopes are never required"},
	"served_no_groups_claim": {status: http.StatusForbidden, body: noAccountBody, basis: "§4.3.2, no groups claim"},
	"served_no_reader_group": {status: http.StatusForbidden, body: noAccountBody, basis: "§4.3.2, no webhooks-mcp-* role group"},
}

// answer is the response the exception allows, its headers compared as a golden's; a refusal carries no challenge.
func (ex httpException) answer(t *testing.T) (r goldenResponse) {
	t.Helper()
	if ex.servedAs != "" {
		return readGolden(t, filepath.Join(goldensDir, "http", ex.servedAs+".json")).Response
	}
	r.Status, r.Body = ex.status, ex.body
	r.Headers = map[string]string{"content-type": "application/json", "www-authenticate": ""}
	return r
}

// httpReplayedElsewhere are the http goldens another test replays, each with that test.
var httpReplayedElsewhere = map[string]string{"connection_cap": "TestMCPConnectionCapGolden"}

func without(list []string, drop string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == drop })
}

// TestEveryHTTPGoldenReproduced replays testdata/goldens/http on the MCP listener as serve wires it, with a fake
// issuer at the recorded address and the golden subject already a user holding reader, as after a first web sign-in:
// status, the recorded headers and the body, byte for byte.
func TestEveryHTTPGoldenReproduced(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(goldensDir, "http", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no http goldens (%v)", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if _, ok := httpReplayedElsewhere[name]; ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			g := readGolden(t, file)
			iss := startGoldenIssuer(t, g.Request.Auth == "down")
			addr := newGoldenMCP(t)
			status, header, body := rawExchange(t, addr, g, goldenAuth(t, iss, g.Request.Auth))
			want := g.Response
			if ex, ok := httpExceptions[name]; ok {
				want = ex.answer(t)
			}
			if status != want.Status || body != want.Body {
				t.Fatalf("status %d, want %d\n got %s\nwant %s", status, want.Status, body, want.Body)
			}
			for k, v := range want.Headers {
				if got := header.Get(k); got != v {
					t.Errorf("header %s: %q, want %q", k, got, v)
				}
			}
		})
	}
}

// newGoldenMCP serves the MCP listener over a fresh store whose golden subject holds reader; it returns its address.
func newGoldenMCP(t *testing.T) string { return newGoldenMCPLogging(t, io.Discard) }

// newGoldenMCPLogging is newGoldenMCP with the listener's log written to w as JSON lines.
func newGoldenMCPLogging(t *testing.T, w io.Writer) string {
	t.Helper()
	db, roles := openDB(t)
	log := slog.New(slog.NewJSONHandler(w, nil))
	res := identity.Result{Issuer: goldenIssuer, Subject: goldenSubject, Username: goldenSubject, Groups: []string{"webhooks-mcp-reader"}}
	if _, err := useradmin.New(db, roles, log).Admit(context.Background(), res, "webhooks-mcp-", identity.ProvisionAccounts, true); err != nil {
		t.Fatal(err)
	}
	h, err := newMCPHandler(db, roles, service.New(db, log), goldenSettings, identity.ProvisionAccounts, log)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	mcp.ConnectionCap(srv.Config, mcpMaxConnections)
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// rawExchange writes g's request with the auth values as Authorization headers over one connection, as record.py
// does over a raw socket, since net/http's client refuses some of them, and reads one response.
func rawExchange(t *testing.T, addr string, g golden, auth []string) (int, http.Header, string) {
	t.Helper()
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nhost: %s\r\n", g.Request.Method, g.Request.Path, addr)
	for _, k := range slices.Sorted(maps.Keys(g.Request.Headers)) {
		fmt.Fprintf(&b, "%s: %s\r\n", k, g.Request.Headers[k])
	}
	for _, v := range auth {
		fmt.Fprintf(&b, "authorization: %s\r\n", v)
	}
	if g.Request.Body != "" {
		fmt.Fprintf(&b, "content-length: %d\r\n", len(g.Request.Body))
	}
	b.WriteString("\r\n" + g.Request.Body)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := conn.Write(b.Bytes()); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(raw)
}

// goldenAuth returns the Authorization values record.py sends for kind.
func goldenAuth(t *testing.T, iss *goldenIssuerServer, kind string) []string {
	t.Helper()
	if v, ok := goldenLiteralAuth[kind]; ok {
		return v
	}
	ok := "Bearer " + iss.token(t, "ok")
	switch kind {
	case "lowercase":
		return []string{"b" + ok[1:]}
	case "repeated":
		return []string{ok, ok}
	case "ok", "down":
		return []string{ok}
	}
	if _, known := goldenTokenChanges[kind]; !known {
		t.Fatalf("auth %q: not a kind record.py sends", kind)
	}
	return []string{"Bearer " + iss.token(t, kind)}
}

// goldenIssuerServer is issuer.py in-process: discovery and keys over TLS, for auth.example only.
type goldenIssuerServer struct {
	key *rsa.PrivateKey

	mu        sync.Mutex
	requests  []string                             // paths requested, in order
	discovery map[string]any                       // the discovery document, changeable before the first fetch
	jwk       map[string]any                       // the one key in /jwks
	override  map[string]func(http.ResponseWriter) // a path's answer instead of its document
	delay     time.Duration                        // before each answer
}

// requested returns the paths requested so far.
func (i *goldenIssuerServer) requested() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.requests)
}

// set changes the issuer under its lock.
func (i *goldenIssuerServer) set(f func(*goldenIssuerServer)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	f(i)
}

var goldenKey = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

// startGoldenIssuer serves the issuer and, until the test ends, routes the process's default transport, which the
// OAuth verifier's client uses, to it for auth.example:8443 alone; down refuses that address instead. The kit takes no
// client for the verifier through newMCPHandler, so the swap is process-wide: a test using it must not be parallel.
func startGoldenIssuer(t *testing.T, down bool) *goldenIssuerServer {
	t.Helper()
	key, err := goldenKey()
	if err != nil {
		t.Fatal(err)
	}
	iss := &goldenIssuerServer{
		key:       key,
		discovery: map[string]any{"issuer": goldenIssuer, "jwks_uri": goldenIssuer + "/jwks"},
		jwk: map[string]any{
			"kty": "RSA", "kid": goldenKID, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		},
		override: map[string]func(http.ResponseWriter){},
	}
	cert, pool := selfSignedCert(t, "auth.example")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		iss.mu.Lock()
		iss.requests = append(iss.requests, r.URL.Path)
		delay, answer := iss.delay, iss.override[r.URL.Path]
		var doc any
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			doc = maps.Clone(iss.discovery)
		case "/jwks":
			doc = map[string]any{"keys": []any{maps.Clone(iss.jwk)}}
		}
		iss.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		switch {
		case answer != nil:
			answer(w)
		case doc == nil:
			http.NotFound(w, r)
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(doc)
		}
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	base := http.DefaultTransport
	tr := base.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	tr.Proxy = nil // the issuer is in-process; an HTTPS_PROXY in the environment must not carry it
	var dialer net.Dialer
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.EqualFold(addr, goldenIssuerHost) { // host names are case-insensitive
			if down {
				return nil, errors.New("golden issuer down")
			}
			addr = srv.Listener.Addr().String()
		}
		return dialer.DialContext(ctx, network, addr)
	}
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = base })
	return iss
}

// token signs the kind's claims as issuer.py does: RS256, typ at+jwt, kid golden-1 (golden-unknown for unknown_kid).
func (i *goldenIssuerServer) token(t *testing.T, kind string) string {
	t.Helper()
	kid := goldenKID
	if kind == "unknown_kid" {
		kid = "golden-unknown"
	}
	return i.tokenWith(t, kid, goldenTokenChanges[kind])
}

// tokenWith signs the ok token's claims changed by changes (nil drops a claim; an int64 exp, nbf or iat is relative to
// now) under kid.
func (i *goldenIssuerServer) tokenWith(t *testing.T, kid string, changes map[string]any) string {
	t.Helper()
	return i.tokenWithHeader(t, map[string]any{"kid": kid}, changes)
}

// tokenWithHeader is tokenWith with the header {"alg":"RS256","typ":"at+jwt","kid":"golden-1"} changed by header
// (nil drops a field).
func (i *goldenIssuerServer) tokenWithHeader(t *testing.T, header, changes map[string]any) string {
	t.Helper()
	now := time.Now().Unix()
	claims := map[string]any{
		"iss": goldenIssuer, "aud": goldenResource, "sub": goldenSubject, "exp": now + 3600,
		"scp": goldenScopes, "groups": goldenGroups,
	}
	for name, value := range changes {
		switch {
		case value == nil:
			delete(claims, name)
		case (name == "exp" || name == "nbf" || name == "iat") && isInt64(value):
			claims[name] = now + value.(int64)
		default:
			claims[name] = value
		}
	}
	segment := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	head := map[string]any{"alg": "RS256", "typ": "at+jwt", "kid": goldenKID}
	for name, value := range header {
		if value == nil {
			delete(head, name)
		} else {
			head[name] = value
		}
	}
	input := segment(head) + "." + segment(claims)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, i.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func isInt64(v any) bool { _, ok := v.(int64); return ok }

// selfSignedCert is a certificate for host and a pool that trusts it alone.
func selfSignedCert(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}, pool
}

// TestEveryGoldenIsReplayed: every directory under testdata/goldens is one a test replays in full, so a golden added
// to a new directory cannot go unreplayed.
func TestEveryGoldenIsReplayed(t *testing.T) {
	entries, err := os.ReadDir(goldensDir)
	if err != nil {
		t.Fatal(err)
	}
	replayed := append(slices.Clone(protocolVersions), "http") // and ingest, by api/internal/ingest's TestIngestGoldens
	replayed = append(replayed, "ingest")
	for _, e := range entries {
		switch {
		case !e.IsDir() && e.Name() == "SOURCE":
		case e.IsDir() && slices.Contains(replayed, e.Name()):
		default:
			t.Errorf("testdata/goldens/%s: no test replays it", e.Name())
		}
	}
	for name, test := range httpReplayedElsewhere {
		if _, err := os.Stat(filepath.Join(goldensDir, "http", name+".json")); err != nil {
			t.Errorf("%s names http/%s.json, which is gone", test, name)
		}
	}
}

// TestTokenShapesAndRefusalLogs: token shapes no golden recorded, each with its answer and the one refusal line the
// listener logs, which names the reason and never the subject or the token (tests/test_mcp_auth.py and
// tests/test_token_verifier.py; the 401s for no sub, a string scp and a malformed groups claim are Golden exceptions
// accepted by the owner on 2026-12-09).
func TestTokenShapesAndRefusalLogs(t *testing.T) {
	const secretSub = "sub-secret-7"
	cases := []struct {
		name    string
		changes map[string]any // nil: no Authorization header
		down    bool
		status  int
		body    string
		reason  string
	}{
		{name: "no token", status: 401, body: `{"error":"unauthorized"}`, reason: "missing"},
		{name: "wrong audience", changes: map[string]any{"sub": secretSub, "aud": "https://x.example"}, status: 401,
			body: `{"error":"unauthorized"}`, reason: "invalid"},
		{name: "another scope only", changes: map[string]any{"sub": secretSub, "scp": []string{"other"}}, status: 403,
			body: `{"error":"insufficient_scope"}`, reason: "scope"},
		{name: "no scp", changes: map[string]any{"sub": secretSub, "scp": nil}, status: 403,
			body: `{"error":"insufficient_scope"}`, reason: "scope"},
		{name: "no sub", changes: map[string]any{"sub": nil}, status: 401, body: `{"error":"unauthorized"}`, reason: "invalid"},
		{name: "scp a string", changes: map[string]any{"sub": secretSub, "scp": "webhooks-mcp"}, status: 401,
			body: `{"error":"unauthorized"}`, reason: "invalid"},
		{name: "groups a string", changes: map[string]any{"sub": secretSub, "groups": "webhooks-mcp-reader"}, status: 401,
			body: `{"error":"unauthorized"}`, reason: "invalid"},
		{name: "issuer down", changes: map[string]any{"sub": secretSub}, down: true, status: 503,
			body: `{"error":"issuer unavailable"}`, reason: "issuer_unavailable"},
	}
	init := golden{}
	init.Request.Method, init.Request.Path = http.MethodPost, "/mcp"
	init.Request.Headers = map[string]string{"accept": "application/json, text/event-stream", "content-type": "application/json"}
	init.Request.Body = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"golden","version":"1"}}}`
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			iss := startGoldenIssuer(t, c.down)
			var log syncWriter
			addr := newGoldenMCPLogging(t, &log)
			var auth []string
			token := ""
			if c.changes != nil {
				token = iss.tokenWith(t, goldenKID, c.changes)
				auth = []string{"Bearer " + token}
			}
			status, _, body := rawExchange(t, addr, init, auth)
			if status != c.status || body != c.body {
				t.Fatalf("status %d body %s, want %d %s", status, body, c.status, c.body)
			}
			var refusals []string
			for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
				var l struct{ Msg, Reason string }
				if line == "" || json.Unmarshal([]byte(line), &l) != nil {
					continue
				}
				if l.Msg == "mcp: request refused" {
					refusals = append(refusals, l.Reason)
				}
			}
			if len(refusals) != 1 || refusals[0] != c.reason {
				t.Errorf("refusal lines %v, want one with reason %s", refusals, c.reason)
			}
			if strings.Contains(log.String(), secretSub) || (token != "" && strings.Contains(log.String(), token)) {
				t.Errorf("the log holds the subject or the token:\n%s", log.String())
			}
		})
	}
}

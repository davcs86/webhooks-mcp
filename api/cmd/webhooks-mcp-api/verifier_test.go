package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The legacy JWKS and token-verifier cases that need no clock, through the MCP listener as serve wires it and the
// in-process issuer (tests/test_jwks.py, tests/test_token_verifier.py). The cases that move the clock are the kit's
// own (mcp/oauth_test.go): its verifier's clock is not reachable from here.

const discovery = "/.well-known/openid-configuration"

// goldenInit is an initialize request on /mcp, the request every case here sends.
func goldenInit() golden {
	var g golden
	g.Request.Method, g.Request.Path = http.MethodPost, "/mcp"
	g.Request.Headers = map[string]string{"accept": "application/json, text/event-stream", "content-type": "application/json"}
	g.Request.Body = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25",` +
		`"capabilities":{},"clientInfo":{"name":"golden","version":"1"}}}`
	return g
}

// bearer sends goldenInit with token and returns the status and body.
func bearer(t *testing.T, addr, token string) (int, string) {
	t.Helper()
	status, _, body := rawExchange(t, addr, goldenInit(), []string{"Bearer " + token})
	return status, body
}

const unavailableBody = `{"error":"issuer unavailable"}`

// TestCachedKeyNeedsNoFetch: a second token with a held kid makes no request (test_cached_key_needs_no_fetch).
func TestCachedKeyNeedsNoFetch(t *testing.T) {
	iss := startGoldenIssuer(t, false)
	addr := newGoldenMCP(t)
	for range 2 {
		if status, body := bearer(t, addr, iss.token(t, "ok")); status != http.StatusOK {
			t.Fatalf("status %d %s, want 200", status, body)
		}
	}
	if got := iss.requested(); !slices.Equal(got, []string{discovery, "/jwks"}) {
		t.Fatalf("issuer requests %v, want discovery then /jwks once", got)
	}
}

// TestBadIssuerResponsesAreFailedFetches: each broken issuer answer is a failed fetch, 503 with no key held
// (test_bad_issuer_responses_are_failed_fetches).
func TestBadIssuerResponsesAreFailedFetches(t *testing.T) {
	status := func(code int) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { w.WriteHeader(code) }
	}
	body := func(b string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, b)
		}
	}
	cases := map[string]func(*goldenIssuerServer){
		"issuer with a trailing slash": func(i *goldenIssuerServer) { i.discovery["issuer"] = goldenIssuer + "/" },
		"plain http jwks_uri":          func(i *goldenIssuerServer) { i.discovery["jwks_uri"] = "http://auth.example:8443/jwks" },
		"jwks_uri on another host":     func(i *goldenIssuerServer) { i.discovery["jwks_uri"] = "https://other.example/jwks" },
		"discovery 500":                func(i *goldenIssuerServer) { i.override[discovery] = status(http.StatusInternalServerError) },
		"jwks redirect": func(i *goldenIssuerServer) {
			i.override["/jwks"] = func(w http.ResponseWriter) {
				w.Header().Set("Location", "/jwks2")
				w.WriteHeader(http.StatusFound)
			}
		},
		"discovery not JSON":   func(i *goldenIssuerServer) { i.override[discovery] = body("{not json") },
		"discovery not object": func(i *goldenIssuerServer) { i.override[discovery] = body(`["not","an","obj"]`) },
		"no keys":              func(i *goldenIssuerServer) { i.override["/jwks"] = body(`{"keys":[]}`) },
		"key without kid":      func(i *goldenIssuerServer) { delete(i.jwk, "kid") },
		"control in jwks_uri":  func(i *goldenIssuerServer) { i.discovery["jwks_uri"] = "https://auth.example:8443/j\u0001" },
		"discovery deeply nested": func(i *goldenIssuerServer) {
			i.override[discovery] = body(strings.Repeat("[", 30000) + strings.Repeat("]", 30000))
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			iss := startGoldenIssuer(t, false)
			iss.set(breakIt)
			addr := newGoldenMCP(t)
			if status, body := bearer(t, addr, iss.token(t, "ok")); status != http.StatusServiceUnavailable || body != unavailableBody {
				t.Fatalf("status %d %s, want 503 %s", status, body, unavailableBody)
			}
		})
	}
}

// TestIssuerBodyOverTheCapIsAFailedFetch: a key set streamed without a length past 64 KiB is a failed fetch, and the
// verifier stops reading it (test_streamed_response_over_the_cap_stops_reading).
func TestIssuerBodyOverTheCapIsAFailedFetch(t *testing.T) {
	iss := startGoldenIssuer(t, false)
	done := make(chan int, 1)
	iss.set(func(i *goldenIssuerServer) {
		i.override["/jwks"] = func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			chunk := []byte(`{"keys":[` + strings.Repeat(" ", 8192))
			sent := 0
			for sent < 64<<20 {
				if _, err := w.Write(chunk); err != nil {
					break
				}
				w.(http.Flusher).Flush()
				sent += len(chunk)
				chunk = []byte(strings.Repeat(" ", 8192))
			}
			done <- sent
		}
	})
	addr := newGoldenMCP(t)
	if status, body := bearer(t, addr, iss.token(t, "ok")); status != http.StatusServiceUnavailable || body != unavailableBody {
		t.Fatalf("status %d %s, want 503 %s", status, body, unavailableBody)
	}
	select {
	case sent := <-done:
		if sent >= 64<<20 {
			t.Fatalf("the verifier read all %d bytes", sent)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the issuer kept writing: the verifier did not stop reading")
	}
}

// TestFetchTimeoutIsAFailedFetch: an issuer slower than the 5 s fetch timeout is a failed fetch
// (test_fetch_timeout_is_a_failed_fetch).
func TestFetchTimeoutIsAFailedFetch(t *testing.T) {
	iss := startGoldenIssuer(t, false)
	iss.set(func(i *goldenIssuerServer) { i.delay = 20 * time.Second })
	addr := newGoldenMCP(t)
	start := time.Now()
	if status, body := bearer(t, addr, iss.token(t, "ok")); status != http.StatusServiceUnavailable || body != unavailableBody {
		t.Fatalf("status %d %s, want 503 %s", status, body, unavailableBody)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("answered after %s, want the 5 s fetch timeout", elapsed)
	}
}

// TestJWKSURIOnTheSameOriginIsAccepted: a jwks_uri naming the issuer's origin in another case is the same origin
// (test_jwks_uri_on_the_same_origin_is_accepted; the :443 case needs an issuer on 443).
func TestJWKSURIOnTheSameOriginIsAccepted(t *testing.T) {
	iss := startGoldenIssuer(t, false)
	iss.set(func(i *goldenIssuerServer) { i.discovery["jwks_uri"] = "https://AUTH.example:8443/jwks" })
	addr := newGoldenMCP(t)
	if status, body := bearer(t, addr, iss.token(t, "ok")); status != http.StatusOK {
		t.Fatalf("status %d %s, want 200", status, body)
	}
}

// TestRefusedTokens: each token test_refused_tokens_are_none refused gets 401 (skew 60 s).
func TestRefusedTokens(t *testing.T) {
	const skew = int64(60)
	cases := map[string]struct{ header, claims map[string]any }{
		"another issuer":           {claims: map[string]any{"iss": "https://other.example"}},
		"issuer with a slash":      {claims: map[string]any{"iss": goldenIssuer + "/"}},
		"another audience":         {claims: map[string]any{"aud": "https://wm.example/other"}},
		"audience list without us": {claims: map[string]any{"aud": []string{"https://wm.example/other"}}},
		"no aud":                   {claims: map[string]any{"aud": nil}},
		"no exp":                   {claims: map[string]any{"exp": nil}},
		"no iss":                   {claims: map[string]any{"iss": nil}},
		"expired past skew":        {claims: map[string]any{"exp": -skew - 1}},
		"nbf past skew":            {claims: map[string]any{"nbf": skew + 1}},
		"iat past skew":            {claims: map[string]any{"iat": skew + 1}},
		"exp a string":             {claims: map[string]any{"exp": "soon"}},
		"exp a boolean":            {claims: map[string]any{"exp": true}},
		"exp not finite":           {claims: map[string]any{"exp": json.RawMessage("1e400")}},
		"nbf a string":             {claims: map[string]any{"nbf": "x"}},
		"iat a boolean":            {claims: map[string]any{"iat": false}},
		"typ JWT":                  {header: map[string]any{"typ": "JWT"}},
		"no typ":                   {header: map[string]any{"typ": nil}},
		"typ a number":             {header: map[string]any{"typ": 1}},
	}
	iss := startGoldenIssuer(t, false)
	addr := newGoldenMCP(t)
	for name, c := range cases {
		if status, body := bearer(t, addr, iss.tokenWithHeader(t, c.header, c.claims)); status != http.StatusUnauthorized {
			t.Errorf("%s: status %d %s, want 401", name, status, body)
		}
	}
}

// TestAcceptedTokenShapes: both typ spellings in any case, claims within the 60 s skew, and an aud list holding the
// resource are served (test_both_typ_spellings_accepted, test_clock_skew_is_tolerated,
// test_aud_list_containing_the_resource_is_accepted).
func TestAcceptedTokenShapes(t *testing.T) {
	const skew = int64(60)
	cases := map[string]struct{ header, claims map[string]any }{
		"typ at+jwt":             {header: map[string]any{"typ": "at+jwt"}},
		"typ AT+JWT":             {header: map[string]any{"typ": "AT+JWT"}},
		"typ application/at+jwt": {header: map[string]any{"typ": "application/at+jwt"}},
		"within the skew":        {claims: map[string]any{"exp": -skew + 1, "nbf": skew - 1, "iat": skew - 1}},
		"aud list holding us":    {claims: map[string]any{"aud": []string{"https://x.example", goldenResource}}},
	}
	iss := startGoldenIssuer(t, false)
	addr := newGoldenMCP(t)
	for name, c := range cases {
		if status, body := bearer(t, addr, iss.tokenWithHeader(t, c.header, c.claims)); status != http.StatusOK {
			t.Errorf("%s: status %d %s, want 200", name, status, body)
		}
	}
}

// TestRefusedBeforeAnyFetch: with no key held and the issuer down, each malformed token is refused 401 without a
// fetch, since a fetch would answer 503 (test_refused_before_any_fetch).
func TestRefusedBeforeAnyFetch(t *testing.T) {
	seg := func(v string) string { return base64.RawURLEncoding.EncodeToString([]byte(v)) }
	claims := seg(`{"iss":"` + goldenIssuer + `"}`)
	iss := startGoldenIssuer(t, true)
	tokens := map[string]string{
		"alg none":  seg(`{"alg":"none","typ":"at+jwt","kid":"golden-1"}`) + "." + claims + ".",
		"HS256":     seg(`{"alg":"HS256","typ":"at+jwt","kid":"golden-1"}`) + "." + claims + "." + seg(strings.Repeat("s", 32)),
		"no kid":    iss.tokenWithHeader(t, map[string]any{"kid": nil}, nil),
		"opaque":    strings.Repeat("k", 40),
		"not.a.jwt": "not.a.jwt",
	}
	addr := newGoldenMCP(t)
	for name, token := range tokens {
		if status, body := bearer(t, addr, token); status != http.StatusUnauthorized {
			t.Errorf("%s: status %d %s, want 401 without a fetch", name, status, body)
		}
	}
	// The empty token is goldens/http/refused_empty_bearer.json.
}

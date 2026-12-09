// Package ingest serves the ingest listener (9101): webhooks POSTed to /hooks and /hooks/{name}, with the legacy
// Starlette app's statuses and bodies and uvicorn's connection limit (docs/contracts.md C2, C3, C5, C6).
package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/davcs86/webhooks-mcp/api/internal/store"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// Events is what the listener needs from the service.
type Events interface {
	ValidName(name string) bool
	MintedActive(ctx context.Context, name string) (bool, error)
	Ingest(ctx context.Context, name, payload string, sourceIP, idemKey *string) (store.Event, bool, error)
}

// Serve is the ingest listener's app.Listener Serve: it serves until ctx ends, then stops within
// wm.GracefulShutdownSeconds, waiting for requests in flight.
func Serve(events Events, log *slog.Logger) func(context.Context, net.Listener) error {
	return func(ctx context.Context, ln net.Listener) error {
		srv := newServer(events, log)
		served := make(chan error, 1)
		go func() { served <- srv.Serve(ln) }()
		var err error
		select {
		case err = <-served:
			if ctx.Err() == nil {
				return err
			}
		case <-ctx.Done():
		}
		stop, cancel := context.WithTimeout(context.Background(), wm.GracefulShutdownSeconds*time.Second)
		defer cancel()
		if srv.Shutdown(stop) != nil {
			_ = srv.Close()
		}
		if err == nil {
			<-served
		}
		return nil
	}
}

// newServer is uvicorn's: keep-alive wm.KeepAliveSeconds, no Server header, and wm.IngestMaxConcurrentRequests
// open connections at most, the requesting one included.
func newServer(events Events, log *slog.Logger) *http.Server {
	h := &handler{events: events, log: log}
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: wm.IngestReadHeaderSeconds * time.Second,
		IdleTimeout:       wm.KeepAliveSeconds * time.Second,
		ConnState: func(_ net.Conn, s http.ConnState) {
			switch s {
			case http.StateNew:
				h.conns.Add(1)
			case http.StateClosed, http.StateHijacked:
				h.conns.Add(-1)
			}
		},
	}
}

type handler struct {
	events Events
	log    *slog.Logger
	conns  atomic.Int64
}

type route struct {
	allow string // the Allow header of a 405
	serve func(h *handler, w http.ResponseWriter, r *http.Request, name string)
}

var (
	typedRoute  = route{"POST", (*handler).typed}
	mintedRoute = route{"POST", (*handler).minted}
	healthRoute = route{"GET, HEAD", (*handler).healthz}
)

// match is Starlette's routing on the decoded path; as Python's "$" does, a final "\n" may follow a fixed path.
func match(path string) (route, string, bool) {
	switch strings.TrimSuffix(path, "\n") {
	case "/hooks":
		return typedRoute, "", true
	case "/healthz":
		return healthRoute, "", true
	}
	if name, ok := strings.CutPrefix(path, "/hooks/"); ok && name != "" && !strings.Contains(name, "/") {
		return mintedRoute, name, true
	}
	return route{}, "", false
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.conns.Load() >= wm.IngestMaxConcurrentRequests {
		w.Header().Set("Connection", "close")
		text(w, http.StatusServiceUnavailable, "Service Unavailable")
		return
	}
	// As uvicorn does, a refusal is answered first and the rest of the body read and dropped after it, so the
	// answer carries no Connection: close and the client can finish sending.
	rc := http.NewResponseController(w)
	_ = rc.EnableFullDuplex()
	h.route(w, r)
	_ = rc.Flush()
	_, _ = io.Copy(io.Discard, r.Body)
}

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	rt, name, ok := match(r.URL.Path)
	if ok {
		if !slices.Contains(strings.Split(rt.allow, ", "), r.Method) {
			w.Header().Set("Allow", rt.allow)
			text(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
		rt.serve(h, w, r, name)
		return
	}
	if alt := toggleSlash(r.URL.Path); r.URL.Path != "/" {
		if _, _, ok := match(alt); ok {
			redirect(w, r, alt)
			return
		}
	}
	text(w, http.StatusNotFound, "Not Found")
}

// toggleSlash is Starlette's redirect_slashes path: every trailing "/" removed, or one added.
func toggleSlash(path string) string {
	if strings.HasSuffix(path, "/") {
		return strings.TrimRight(path, "/")
	}
	return path + "/"
}

// redirect answers Starlette's 307 to path on the Host the client named, quoted as RedirectResponse quotes it.
func redirect(w http.ResponseWriter, r *http.Request, path string) {
	host := r.Host
	if host == "" {
		if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			host = a.String()
		}
	}
	url := "http://" + latin1(host) + path
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	w.Header().Set("Location", quote(url))
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusTemporaryRedirect)
}

// quote is urllib.parse.quote(url, safe=":/%#?=@[]!$&'()*+,;").
func quote(s string) string {
	const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-~:/%#?=@[]!$&'()*+,;"
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; strings.IndexByte(safe, c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + string(hex[c>>4]) + string(hex[c&0xf]))
		}
	}
	return b.String()
}

// latin1 is the header bytes s decoded as latin-1, as Starlette decodes every header value.
func latin1(s string) string {
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

func text(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func jsonAnswer(w http.ResponseWriter, status int, body any) {
	b, _ := json.Marshal(body)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// refusal is a status and its fixed reason, answered as {"error": reason}.
type refusal struct {
	status int
	reason string
}

func (e *refusal) Error() string { return e.reason }

func refuse(status int, reason string) error { return &refusal{status, reason} }

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request, _ string) {
	jsonAnswer(w, http.StatusOK, map[string]string{"status": "ok"})
}

// typed is POST /hooks: {"event_name": <name>, "payload": <any>}, with the legacy order of checks.
func (h *handler) typed(w http.ResponseWriter, r *http.Request, _ string) {
	body, err := readBody(r)
	if err != nil {
		h.answer(w, err)
		return
	}
	name, payload, err := typedEnvelope(body, h.events.ValidName)
	if err != nil {
		h.answer(w, err)
		return
	}
	h.store(w, r, name, payload)
}

// typedEnvelope parses body and returns its event name and compact payload; the parsed tree ends with it (WM-03).
func typedEnvelope(body []byte, validName func(string) bool) (string, string, error) {
	v, err := parseJSON(body)
	if err != nil {
		return "", "", refuse(http.StatusUnprocessableEntity, err.Error())
	}
	o, ok := v.(*object)
	if !ok {
		return "", "", refuse(http.StatusUnprocessableEntity, "body must be a JSON object")
	}
	n, _ := o.get("event_name")
	name, ok := n.(string)
	if !ok || !validName(name) {
		return "", "", refuse(http.StatusUnprocessableEntity, "event_name is missing or invalid")
	}
	if strings.HasPrefix(name, wm.MintedPrefix) {
		return "", "", refuse(http.StatusUnprocessableEntity, "event_name may not use the "+wm.MintedPrefix+" prefix")
	}
	p, ok := o.get("payload")
	if !ok {
		return "", "", refuse(http.StatusUnprocessableEntity, "payload is required")
	}
	payload, err := compactJSON(p)
	if err != nil {
		return "", "", refuse(http.StatusUnprocessableEntity, err.Error())
	}
	return name, payload, nil
}

// minted is POST /hooks/{name}: the whole body is the payload. An unknown name is refused before the body is read.
func (h *handler) minted(w http.ResponseWriter, r *http.Request, name string) {
	if !h.events.ValidName(name) {
		h.answer(w, refuse(http.StatusNotFound, "unknown or expired webhook name"))
		return
	}
	active, err := h.events.MintedActive(r.Context(), name)
	if err != nil {
		h.answer(w, err)
		return
	}
	if !active {
		h.answer(w, refuse(http.StatusNotFound, "unknown or expired webhook name"))
		return
	}
	body, err := readBody(r)
	if err != nil {
		h.answer(w, err)
		return
	}
	payload, err := compactBody(body)
	if err != nil {
		h.answer(w, err)
		return
	}
	h.store(w, r, name, payload)
}

func compactBody(body []byte) (string, error) {
	v, err := parseJSON(body)
	if err != nil {
		return "", refuse(http.StatusUnprocessableEntity, err.Error())
	}
	payload, err := compactJSON(v)
	if err != nil {
		return "", refuse(http.StatusUnprocessableEntity, err.Error())
	}
	return payload, nil
}

// store reads the Idempotency-Key, stores the event and answers 201, or 200 with the original for a duplicate.
func (h *handler) store(w http.ResponseWriter, r *http.Request, name, payload string) {
	ip := sourceIP(r)
	key, err := idempotencyKey(r)
	if err != nil {
		h.answer(w, err)
		return
	}
	ev, dup, err := h.events.Ingest(r.Context(), name, payload, ip, key)
	if err != nil {
		h.answer(w, err)
		return
	}
	status := http.StatusCreated
	if dup {
		status = http.StatusOK
	}
	jsonAnswer(w, status, struct {
		EventID   string `json:"event_id"`
		Duplicate bool   `json:"duplicate"`
	}{ev.EventID, dup})
}

// answer writes a refusal as {"error": reason}, and any other error as Starlette's 500.
func (h *handler) answer(w http.ResponseWriter, err error) {
	if r := (*refusal)(nil); errors.As(err, &r) {
		jsonAnswer(w, r.status, map[string]string{"error": r.reason})
		return
	}
	h.log.Error("ingest failed", slog.String("error", err.Error()))
	text(w, http.StatusInternalServerError, "Internal Server Error")
}

// readBody refuses a declared length over wm.MaxBodyBytes before reading, and any body that grows past it.
func readBody(r *http.Request) ([]byte, error) {
	if r.ContentLength > wm.MaxBodyBytes {
		return nil, refuse(http.StatusRequestEntityTooLarge, "body too large")
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, wm.MaxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > wm.MaxBodyBytes {
		return nil, refuse(http.StatusRequestEntityTooLarge, "body too large")
	}
	return b, nil
}

// idempotencyKey is the first Idempotency-Key value as latin-1 text; empty means none, over
// wm.MaxIdempotencyKeyChars characters is refused.
func idempotencyKey(r *http.Request) (*string, error) {
	vals := r.Header.Values("Idempotency-Key")
	if len(vals) == 0 || vals[0] == "" {
		return nil, nil
	}
	if len(vals[0]) > wm.MaxIdempotencyKeyChars {
		return nil, refuse(http.StatusUnprocessableEntity, "Idempotency-Key is too long")
	}
	key := latin1(vals[0])
	return &key, nil
}

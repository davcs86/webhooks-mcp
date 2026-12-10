// Package service implements WebhooksMcpService, one method per MCP tool. The kit's interceptor chain has
// authenticated, validated and authorized every call before a method runs.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"time"

	"connectrpc.com/connect"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"

	"github.com/davcs86/webhooks-mcp/api/internal/store"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
	apiv1connect "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1/webhooksmcpv1connect"
)

var labelPattern = regexp.MustCompile(fmt.Sprintf(`^[a-z0-9][a-z0-9-]{0,%d}$`, wm.MaxLabelChars-1))

// Options are the service's limits and its store's; tests set their own.
type Options struct {
	Store       store.Options
	WaitMax     time.Duration
	InlineBytes int64
}

// Defaults are the wm limits and the store's defaults.
func Defaults() Options {
	return Options{Store: store.Defaults(), WaitMax: wm.WaitMaxSeconds * time.Second, InlineBytes: wm.InlinePayloadBytes}
}

// Service implements apiv1connect.WebhooksMcpServiceHandler.
type Service struct {
	db     *kitstore.DB
	log    *slog.Logger
	opts   Options
	events *store.Events
	bases  map[string]string
	wait   *waiter
}

var _ apiv1connect.WebhooksMcpServiceHandler = (*Service)(nil)

// New returns the service over db; log receives the causes of internal errors. Open must run before any call.
func New(db *kitstore.DB, log *slog.Logger) *Service {
	return &Service{db: db, log: log, wait: newWaiter()}
}

// Open opens the event store with opts; serve calls it from tasks.List, before any listener starts.
func (s *Service) Open(ctx context.Context, opts Options) error {
	events, err := store.Open(ctx, s.db, opts.Store)
	if err != nil {
		return err
	}
	s.opts, s.events = opts, events
	return nil
}

// Configure sets the ingest base URLs, label to base without a trailing "/", that mint_webhook_url answers with.
func (s *Service) Configure(bases map[string]string) { s.bases = bases }

// Sweep deletes expired events and minted names and trims every name to its cap.
func (s *Service) Sweep(ctx context.Context) error { return s.events.Sweep(ctx) }

// Close wakes every wait in flight and every later one at once; the sweeper calls it at shutdown.
func (s *Service) Close() { s.wait.Close() }

// Ingest stores an event and, unless it is a duplicate, wakes every wait.
func (s *Service) Ingest(ctx context.Context, name, payload string, sourceIP, idemKey *string) (store.Event, bool, error) {
	ev, dup, err := s.events.Insert(ctx, name, payload, sourceIP, idemKey)
	if err == nil && !dup {
		s.wait.notify()
	}
	return ev, dup, err
}

// ValidName reports whether name is a valid event name.
func (s *Service) ValidName(name string) bool { return s.events.ValidName(name) }

// MintedActive reports whether name was minted and has not expired.
func (s *Service) MintedActive(ctx context.Context, name string) (bool, error) {
	return s.events.IsMintedActive(ctx, name)
}

func invalidArgument(arg string) error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New(arg))
}

// internal logs err and returns an error the compat wire renders as "Error executing tool <name>".
func (s *Service) internal(ctx context.Context, tool string, err error) error {
	s.log.ErrorContext(ctx, "tool failed", slog.String("tool", tool), slog.String("error", err.Error()))
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}

// cursor clamps after_seq to 0..2^63-1, int64's upper end.
func cursor(after int64) int64 { return max(after, 0) }

func event(ev store.Event) *apiv1.Event {
	return &apiv1.Event{EventId: ev.EventID, Seq: ev.Seq, EventName: ev.EventName, ReceivedAt: ev.ReceivedAt,
		SourceIp: ev.SourceIP, PayloadBytes: ev.PayloadBytes, Payload: ev.Payload, PayloadTruncated: ev.Truncated}
}

// page is the events and the cursor to pass back: the last seq, or after on an empty page.
func page(evs []store.Event, after int64) ([]*apiv1.Event, int64) {
	out := make([]*apiv1.Event, 0, len(evs))
	for _, ev := range evs {
		out = append(out, event(ev))
	}
	if len(evs) > 0 {
		after = evs[len(evs)-1].Seq
	}
	return out, after
}

func (s *Service) ListEvents(ctx context.Context, req *connect.Request[apiv1.ListEventsRequest]) (*connect.Response[apiv1.ListEventsResponse], error) {
	name := req.Msg.GetEventName()
	if !s.events.ValidName(name) {
		return nil, invalidArgument("event_name")
	}
	after := cursor(req.Msg.GetAfterSeq())
	size := min(max(req.Msg.GetPageSize(), 1), wm.ListMaxLimit)
	evs, err := s.events.List(ctx, name, after, size, s.opts.InlineBytes)
	if err != nil {
		return nil, s.internal(ctx, "list_events", err)
	}
	out, next := page(evs, after)
	return connect.NewResponse(&apiv1.ListEventsResponse{Events: out, NextAfterSeq: next}), nil
}

func (s *Service) GetEvent(ctx context.Context, req *connect.Request[apiv1.GetEventRequest]) (*connect.Response[apiv1.GetEventResponse], error) {
	id := req.Msg.GetEventId()
	ev, ok, err := s.events.Get(ctx, id)
	if err != nil {
		return nil, s.internal(ctx, "get_event", err)
	}
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New(id))
	}
	return connect.NewResponse(&apiv1.GetEventResponse{EventId: ev.EventID, Seq: ev.Seq, EventName: ev.EventName,
		ReceivedAt: ev.ReceivedAt, SourceIp: ev.SourceIP, PayloadBytes: ev.PayloadBytes, Payload: ev.Payload}), nil
}

func (s *Service) WaitForEvent(ctx context.Context, req *connect.Request[apiv1.WaitForEventRequest]) (*connect.Response[apiv1.WaitForEventResponse], error) {
	name := req.Msg.GetEventName()
	if !s.events.ValidName(name) {
		return nil, invalidArgument("event_name")
	}
	after := cursor(req.Msg.GetAfterSeq())
	timeout := req.Msg.GetTimeoutS()
	if math.IsNaN(timeout) || math.IsInf(timeout, 0) {
		return nil, invalidArgument("timeout_s")
	}
	timeout = min(max(timeout, 0), s.opts.WaitMax.Seconds())
	evs, err := s.wait.wait(ctx, time.Duration(timeout*float64(time.Second)), func() ([]store.Event, error) {
		return s.events.List(ctx, name, after, wm.WaitResultLimit, s.opts.InlineBytes)
	})
	if err != nil {
		return nil, s.internal(ctx, "wait_for_event", err)
	}
	out, next := page(evs, after)
	return connect.NewResponse(&apiv1.WaitForEventResponse{Events: out, NextAfterSeq: next}), nil
}

func (s *Service) MintWebhookUrl(ctx context.Context, req *connect.Request[apiv1.MintWebhookUrlRequest]) (*connect.Response[apiv1.MintWebhookUrlResponse], error) {
	label := req.Msg.GetLabel()
	if !labelPattern.MatchString(label) {
		return nil, invalidArgument("label")
	}
	m, err := s.events.Mint(ctx, label)
	if errors.Is(err, store.ErrInvalidName) {
		return nil, invalidArgument("label")
	}
	if err != nil {
		return nil, s.internal(ctx, "mint_webhook_url", err)
	}
	urls := make(map[string]string, len(s.bases))
	for k, base := range s.bases {
		urls[k] = base + "/hooks/" + m.EventName
	}
	return connect.NewResponse(&apiv1.MintWebhookUrlResponse{EventName: m.EventName, Urls: urls, ExpiresAt: m.ExpiresAt}), nil
}

func (s *Service) ListEventNames(ctx context.Context, _ *connect.Request[apiv1.ListEventNamesRequest]) (*connect.Response[apiv1.ListEventNamesResponse], error) {
	names, truncated, err := s.events.Names(ctx)
	if err != nil {
		return nil, s.internal(ctx, "list_event_names", err)
	}
	out := make([]*apiv1.NameCount, 0, len(names))
	for _, n := range names {
		out = append(out, &apiv1.NameCount{EventName: n.EventName, Count: n.Count})
	}
	return connect.NewResponse(&apiv1.ListEventNamesResponse{Names: out, Truncated: truncated}), nil
}

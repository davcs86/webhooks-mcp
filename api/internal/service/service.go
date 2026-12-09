// Package service implements WebhooksMcpService, one method per MCP tool. The kit's interceptor chain has
// authenticated, validated and authorized every call before a method runs.
package service

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"

	apiv1 "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1"
	apiv1connect "github.com/davcs86/webhooks-mcp/gen/webhooks_mcp/v1/webhooksmcpv1connect"
)

// Service implements apiv1connect.WebhooksMcpServiceHandler.
type Service struct{}

var _ apiv1connect.WebhooksMcpServiceHandler = (*Service)(nil)

// New returns the service over db; log receives the causes of internal errors.
func New(*kitstore.DB, *slog.Logger) *Service { return &Service{} }

var errNotYet = connect.NewError(connect.CodeUnimplemented, errors.New("not implemented"))

func (s *Service) ListEvents(context.Context, *connect.Request[apiv1.ListEventsRequest]) (*connect.Response[apiv1.ListEventsResponse], error) {
	return nil, errNotYet
}

func (s *Service) GetEvent(context.Context, *connect.Request[apiv1.GetEventRequest]) (*connect.Response[apiv1.GetEventResponse], error) {
	return nil, errNotYet
}

func (s *Service) WaitForEvent(context.Context, *connect.Request[apiv1.WaitForEventRequest]) (*connect.Response[apiv1.WaitForEventResponse], error) {
	return nil, errNotYet
}

func (s *Service) MintWebhookUrl(context.Context, *connect.Request[apiv1.MintWebhookUrlRequest]) (*connect.Response[apiv1.MintWebhookUrlResponse], error) {
	return nil, errNotYet
}

func (s *Service) ListEventNames(context.Context, *connect.Request[apiv1.ListEventNamesRequest]) (*connect.Response[apiv1.ListEventNamesResponse], error) {
	return nil, errNotYet
}

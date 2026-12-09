// Package tasks holds webhooks-mcp's background tasks and health checks, which serve starts after migrations.
package tasks

import (
	"context"

	"github.com/davcs86/homelab-tenant-kit/go/app"
	"github.com/davcs86/homelab-tenant-kit/go/health"

	"github.com/davcs86/webhooks-mcp/api/internal/service"
)

// List returns the tasks serve runs until shutdown and the checks /healthz adds after the store's. A task that
// returns or panics before shutdown stops serve.
func List(svc *service.Service, d app.Deps) ([]app.Task, []health.Check, error) {
	if err := svc.Open(context.Background(), service.Defaults()); err != nil {
		return nil, nil, err
	}
	return nil, nil, nil
}

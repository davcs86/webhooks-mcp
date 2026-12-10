// Package tasks holds webhooks-mcp's background tasks and health checks, which serve starts after migrations.
package tasks

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/app"
	"github.com/davcs86/homelab-tenant-kit/go/health"

	"github.com/davcs86/webhooks-mcp/api/internal/service"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// List returns the tasks serve runs until shutdown and the checks /healthz adds after the store's. A task that
// returns or panics before shutdown stops serve. It opens the service's store and sweeps once first: a failed sweep
// refuses start-up.
func List(svc *service.Service, d app.Deps) ([]app.Task, []health.Check, error) {
	ctx := context.Background()
	if err := svc.Open(ctx, service.Defaults()); err != nil {
		return nil, nil, err
	}
	if err := svc.Sweep(ctx); err != nil {
		return nil, nil, fmt.Errorf("startup sweep failed: %w", err)
	}
	return []app.Task{{Name: "sweeper", Run: sweeper(svc, wm.SweepIntervalSeconds*time.Second, d.Log)}}, nil, nil
}

// sweeper sweeps every interval, logging a failure, and at shutdown closes the service, which ends every wait.
func sweeper(svc *service.Service, every time.Duration, log *slog.Logger) func(context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				svc.Close()
				return nil
			case <-tick.C:
				if err := svc.Sweep(ctx); err != nil {
					log.ErrorContext(ctx, "retention sweep failed", slog.String("error", err.Error()))
				}
			}
		}
	}
}

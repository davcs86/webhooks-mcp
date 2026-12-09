// Package listeners holds webhooks-mcp's own listeners, which serve starts after migrations beside the kit's.
package listeners

import (
	"github.com/davcs86/homelab-tenant-kit/go/app"

	"github.com/davcs86/webhooks-mcp/api/internal/ingest"
	"github.com/davcs86/webhooks-mcp/api/internal/service"
)

// List returns the listeners serve starts: their names and ports must equal tenantkit.yaml's listeners, or serve
// refuses to start. Each sets Handler (HTTP) or Serve (any other protocol), not both.
func List(svc *service.Service, d app.Deps) ([]app.Listener, error) {
	return []app.Listener{
		{Name: "ingest", Port: 9101, Serve: ingest.Serve(svc, d.Log)},
	}, nil
}

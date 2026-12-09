// Package legacy holds webhooks-mcp's one-time import from the database it replaces; serve runs it when IMPORT_FROM
// is set.
package legacy

import "github.com/davcs86/homelab-tenant-kit/go/importer"

// New returns the importer serve and migrate --import run. The default imports nothing: an import refuses with
// no_importer.
func New() importer.Source {
	return importer.NoSource{}
}

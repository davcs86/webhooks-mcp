package main

import (
	"os"
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestManifestKeepsRoutesOIDCAndProbes pins the edge's view of webhooks-mcp: the routes, OIDC client, role, service
// and probes that docs/contracts.md names (C1, C2, C4, C6, C7).
func TestManifestKeepsRoutesOIDCAndProbes(t *testing.T) {
	b, err := os.ReadFile("../../../platform-tenant.yml")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := yaml.Unmarshal([]byte(`
roles: [reader]
images:
  api: {repository: ghcr.io/davcs86/webhooks-mcp}
routes:
  mcp: {service: api, port: 9100, kind: mcp, path: /mcp, body_limit: 1048576, flush: true, rate_limits: [{name: mcp}]}
  ingest: {service: api, port: 9101, staging_vm: allow, body_limit: 262144}
oidc:
  - {client: mcp, name: claude, route: mcp, scopes: [webhooks-mcp, offline_access, openid, profile], groups: true, access_token: 5m, refresh_token: 720h}
services:
  api:
    image: api
    env:
      INTERNAL_API_TOKEN: "${secret.internal_api_token}"
      OIDC_ISSUER: "${platform.sso_issuer}"
      MCP_OAUTH_ISSUER: "${platform.sso_issuer}"
      MCP_OAUTH_RESOURCE: "${route.mcp.origin}/mcp"
      INGEST_BASE_URLS: {json: {default: "${route.ingest.origin}"}}
      IMPORT_FROM: /legacy
      IMPORT_FILE: events.db
    volumes: {data: /data, legacy: {path: /legacy, read_only: true}}
    needs_sso_issuer: true
    mem_limit: 192m
probes:
  - {name: portal-requires-auth, route: mcp, path: /mcp, method: POST, status: 401, interval: 2m}
  - {name: ingest-private, route: ingest, path: /healthz, status: 200}
`), &want); err != nil {
		t.Fatal(err)
	}
	for key, w := range want {
		if !reflect.DeepEqual(got[key], w) {
			t.Errorf("platform-tenant.yml %s:\n got %v\nwant %v", key, got[key], w)
		}
	}
	if _, ok := got["backup"]; ok {
		t.Error("platform-tenant.yml declares backup; webhooks-mcp has none (tenantkit.yaml backup: false)")
	}
}

#!/usr/bin/env bash
# What scripts/smoke.sh calls of webhooks-mcp's own contract. Yours: written once, never rewritten by tenantkit upgrade.
# shellcheck disable=SC2034 # scripts/smoke.sh reads these

# A method the smoke's signed-in person may call (package.v1.Service/Method), and its JSON request. That person holds
# reader, the first role that `webhooks-mcp-api admin roles` lists; reader holds event:read.
SMOKE_GUARDED_METHOD=webhooks_mcp.v1.WebhooksMcpService/ListEventNames
SMOKE_GUARDED_BODY='{}'

# The scope every MCP client asks for (api/acl/roles.yaml), and a tool it may call that succeeds on an empty store.
SMOKE_MCP_SCOPE=webhooks-mcp
SMOKE_MCP_TOOL=list_event_names
SMOKE_MCP_TOOL_ARGS='{}'

# serve refuses to start without INGEST_BASE_URLS (README, Configuration); the smoke mints no URL, so any default does.
SMOKE_ENV=('INGEST_BASE_URLS={"default":"http://127.0.0.1:9101"}')

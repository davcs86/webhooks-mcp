---
# tenantkit: generated, do not edit
name: add-mcp-tool
description: Expose an RPC of a tenant-kit tenant as an MCP tool, write the description the model reads, and test it through MCP. Use when a tenant with the mcp part needs a new tool, or an existing RPC should be callable by an MCP client.
---

# Add an MCP tool

A tenant with `mcp` in `tenantkit.yaml`'s parts serves its MCP tools on `/mcp`, on the API's second listener
(`ports.mcp` in `tenantkit.yaml`, 8081 by default), the only listener the manifest routes. A tool is an RPC with one more option. A tool call runs the same
service method through the same interceptor chain as a Connect call: authentication, validation and authorization
happen once, in the chain. There is no tool handler to write, and never write one.

## Rules

- Only a method whose access is a `permission` can be a tool; `public`, `service` and `authenticated` methods
  cannot (`tenantkit gen` fails).
- The caller is a person: their current roles, narrowed by the scopes of their token (`scopes:` in
  `api/acl/roles.yaml`). A scope is a coarse tier such as `items.read`; make sure one covers the tool's permission.
- The kit's user-administration and token services are never tools and never reachable over MCP.
- A tool returns the RPC's response as JSON. A refused or failed call is a tool error with the code and the
  chain's message, as a Connect client would see it; an internal failure says only `internal error`.
- Arguments are checked against the tool's input schema before the call reaches the chain: an unknown argument or a
  wrong type (a quoted integer, say) is a tool error and the method never runs. The connect wire reads
  `invalid_argument: unknown argument "<argument>"`; the compat wire, `Error executing tool <tool>: INVALID_ARGUMENT: ...`.
- The listener answers `GET /healthz` without a credential, from the store check only (yours belong to the API's
  `/healthz`): `{"status":"ok"}`, or 503 with `{"status":"failing",...}`.

## The listener's options

In `tenantkit.yaml`'s `mcp:`; each needs the `mcp` part, and `go tool tenantkit upgrade` applies a change.

- `max_connections` (default 0, no cap): the requests in flight on the listener, `/healthz` and the metadata
  included; under `wire: compat`, also the open connections, the requesting one included, as uvicorn counts them. Above it the listener answers a plain-text 503, `Service Unavailable`, as uvicorn's `limit_concurrency`
  does.
- `advertised_scopes` (default none; needs `sso`): scopes added after the others in the protected-resource
  metadata's `scopes_supported` (after the role set's scopes) and in the `insufficient_scope` challenge (after the
  tenant's scope and `groups`), so a client asks for them; no token is required to hold them. A scope the role set
  declares, the tenant's name or `groups` is refused.
- `wire: compat` with `server_name` (default `connect`; `server_name` is required with `compat` and refused
  otherwise): the MCP Python SDK 2.3.0's wire, byte for byte as the kit's goldens pin it. Input schemas use proto field
  names with pydantic's `title` and `default`; a result is `structuredContent` with an `outputSchema` plus one text
  item holding the same JSON indented by two spaces; a deliberate error reads `Error executing tool <tool>:
  <UPPER_CODE>: <message>` and an unexpected one `Error executing tool <tool>`; serverInfo is `server_name` with an
  empty version; `/healthz` has no trailing newline. Two field options shape a result's fields under compat:

  ```proto
  message Event {
    // The body as stored: written as JSON, not as a string. Left out when unset.
    string payload = 1 [(tenantkit.auth.v1.raw_json) = true, (tenantkit.auth.v1.presence) = PRESENCE_OMIT_UNSET];
    // null when unset.
    string source_ip = 2 [(tenantkit.auth.v1.presence) = PRESENCE_NULL_UNSET];
  }
  ```

  `PRESENCE_ALWAYS`, the default, writes an unset field as its zero value. `tenantkit gen` refuses either option on a
  field no tool's result reaches, and `raw_json` on anything but a string.

  Three more options give a tool the schemas a Python function of your own shape declares, under compat only:

  ```proto
  rpc ListEvents(ListEventsRequest) returns (ListEventsResponse) {
    option (tenantkit.auth.v1.access) = {permission: "event:read"};
    option (tenantkit.auth.v1.mcp_tool) = {
      description: "List events after a cursor."
      py_function: "_list_events"
      untyped_result: true
    };
  }

  message ListEventsRequest {
    int32 page_size = 1 [(tenantkit.auth.v1.py_default) = "20"]; // Absent: 20. An explicit 0 stays 0.
  }
  ```

  - `py_function` (default: the tool's name): the function name pydantic's titles carry, `<py_function>Arguments`
    and, with `untyped_result`, `<py_function>DictOutput`.
  - `untyped_result` (default false): the result is a `dict[str, Any]`, so `outputSchema` is
    `{"additionalProperties": true, "title": "<py_function>DictOutput", "type": "object"}`. The result itself is
    still the response message, written as above.
  - `py_default` (default: the proto zero value): on a top-level field of a tool's request, a JSON literal of the
    field's type (a bool, string, number or enum value's name). It is the schema's `default`, and an absent argument
    takes it before validation and the call, so the method still sees an explicit `0` as 0. `tenantkit gen` refuses
    it under the connect wire, on any other field, on a required, repeated, map, message or bytes field, and with a
    literal of another type.

  The connect wire ignores `py_function` and `untyped_result`. Under compat, too, the protected-resource metadata is
  pydantic's (`resource`, `authorization_servers`, `scopes_supported`, `bearer_methods_supported` in that order, with
  `Cache-Control: public, max-age=3600` and `Vary: Origin`), and only an exact `Bearer ` credential is checked:
  the scheme in any other casing is refused as no credential is. `go tool tenantkit gen` proves the options, writing them into
  `gen/<pkg>/v1/mcp_tools.gen.json` or refusing them; a test through MCP that leaves the argument out (step 4) proves
  the default with `go test -race ./...`.

## Steps

1. **Mark the RPC.** In `proto/<pkg>/v1/<pkg>.proto`:

   ```proto
   // Finds the items whose title contains the text.
   rpc FindItems(FindItemsRequest) returns (FindItemsResponse) {
     option (tenantkit.auth.v1.access) = {permission: "item:read"};
     option (tenantkit.auth.v1.mcp_tool) = {description: "Find items by text in their title. Returns at most `limit` items, newest first."};
   }

   message FindItemsRequest {
     // Text the title must contain.
     string text = 1 [(buf.validate.field).string = {min_len: 1, max_len: 200}];
     // Maximum number of items to return.
     int32 limit = 2 [(buf.validate.field).int32 = {gte: 1, lte: 50}];
   }
   ```

   The tool is named after the method in snake case (`find_items`). Write the description for the model that
   will call it: what it does, what it returns, any limit. Comment every request field: the comment becomes the
   field's description in the tool's input schema. Bound every field with protovalidate rules; the schema states
   them, and the chain enforces them.

2. **Generate and implement.** Run `go tool tenantkit gen`. It writes `gen/<pkg>/v1/mcp_tools.gen.json`, which the
   API embeds. Implement the method in `api/internal/service/` as for any RPC.

3. **Give a scope the permission,** if none does, in `api/acl/roles.yaml`:

   ```yaml
   scopes:
     items.read: [item:read]
   ```

4. **Test it through MCP** in `api/cmd/<name>-api/` beside the kit's tests, with your own file (for example
   `tools_test.go`); the helpers `openDB`, `newMCPServer`, `accessToken` and `mcpCall` come from the kit's
   `main_test.go`:

   ```go
   func TestFindItemsTool(t *testing.T) {
   	db, roles := openDB(t)
   	srv := newMCPServer(t, db, roles)
   	token := accessToken(t, db, roles, apiv1.PermItemRead)
   	args := map[string]any{"text": "report", "limit": 5}
   	status, result := mcpCall(t, srv, token, "tools/call", map[string]any{"name": "find_items", "arguments": args})
   	var r struct {
   		IsError bool `json:"isError"`
   	}
   	if status != http.StatusOK || json.Unmarshal(result, &r) != nil || r.IsError {
   		t.Fatalf("find_items: status %d, result %s", status, result)
   	}
   }
   ```

   Also test a refusal: a token whose scope lacks the permission gets a tool error starting `permission_denied`.

5. **Try it with a client.** A person creates a personal access token on the account screen or an operator runs
   `<name>-api admin token create <username> --name <name> --scope items.read --ttl 720h`. The client sends it as
   `Authorization: Bearer <token>` to `https://<route>/mcp`.

## Check

```sh
go tool tenantkit gen
go test -race ./...
go tool tenantkit check
```

All pass, including your test through MCP and its refusal, and `gen/<pkg>/v1/mcp_tools.gen.json` lists the tool with
its description. `scripts/smoke.sh <image>` then calls a tool, sends it an unknown argument and reads `/healthz`
through the image, on the configured port and wire. The tool, its arguments and the token's scope are yours, in
`scripts/smoke-contract.sh` (the sample's `list_items` until you change them); when you remove the sample, name a tool
of your own there, as the `setup-tenant` skill describes.

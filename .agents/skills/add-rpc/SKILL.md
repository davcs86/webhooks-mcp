---
# tenantkit: generated, do not edit
name: add-rpc
description: Add a method to a tenant-kit tenant's contract - the RPC with its access rule and validation, its one implementation in the service, and a test through the kit's real interceptor chain. Use when a tenant needs a new API operation or a change to an existing one.
---

# Add an RPC

A tenant's API is its protobuf contract in `proto/<pkg>/v1/<pkg>.proto`. The kit's interceptor chain authenticates,
validates and authorizes every call from that contract before the service method runs, so a method is written once
and serves Connect, gRPC, gRPC-Web and, when marked, MCP alike. Files whose first line says
`tenantkit: generated, do not edit` belong to the kit; change only the files this skill names.

## Rules

- Every method sets exactly one access rule, `option (tenantkit.auth.v1.access)`: `{permission: "<resource>:<action>"}`
  (lowercase, for example `report:read`), `{public: true}` (anyone, also anonymous), `{authenticated: true}` (any
  signed-in person, no permission) or `{service: true}` (the tenant's internal caller only). A method without one
  fails code generation.
- Bound every request field with protovalidate rules (`buf.validate.field`); the chain refuses an invalid request
  with `invalid_argument` before the method runs. Never re-check them in the method.
- Changes are additive: add methods, messages and fields; never renumber, rename or remove one. CI runs
  `buf breaking` against the base branch. A breaking change is a new `v2` package.
- Never check permissions in the method and never write a second handler for the same operation: the chain decided.
- An internal failure returns `internal error` to the caller and logs the cause; never log request content.
- A method an offline screen's outbox sends (`ui: {offline: true}`) is also replay-marked,
  `(tenantkit.auth.v1.replay) = {}`, and does all its work inside `rpc.ReplayTx`; code generation refuses the mark on
  a streaming method and beside `public` or `service`. The `add-offline-screen` skill shows the method and its test.
- The chain refuses any other call carrying an `Idempotency-Key` header (`idempotency_key_not_supported`). A method
  that reads that header itself, for its own deduplication, is marked `(tenantkit.auth.v1.own_idempotency_key) = {}`:
  its handler gets the header as sent and nothing is replayed. Code generation refuses it beside `replay`.

## Steps

1. **Contract.** In `proto/<pkg>/v1/<pkg>.proto`, add the method and its messages:

   ```proto
   // Renames an item.
   rpc RenameItem(RenameItemRequest) returns (RenameItemResponse) {
     option (tenantkit.auth.v1.access) = {permission: "item:write"};
   }

   message RenameItemRequest {
     string id = 1 [(buf.validate.field).string = {min_len: 1, max_len: 64}];
     string title = 2 [(buf.validate.field).string = {min_len: 1, max_len: 200}];
   }

   message RenameItemResponse {
     Item item = 1;
   }
   ```

   With `acl: {resource_grants: true}` in `tenantkit.yaml`, mark the field that carries the resource's id with
   `[(tenantkit.auth.v1.resource) = {type: "item"}]` so a grant on that one item can allow the call, and give a list
   method `resource_type: "item"` beside its permission; it then reads `rpc.VisibleFromContext(ctx)` to filter. Only a
   top-level field of the request counts, a singular string or integer, one per request and never beside
   `resource_type` (code generation refuses the others; an option on a nested message's field is ignored). It is
   validated before any authorization: bound every id with the same rule, so an invalid id is `invalid_argument`
   whether the item exists or not.

   When `api/acl/roles.yaml` marks the type `resource_types: {item: {deny_as_not_found: true}}` (the
   `add-role-or-permission` skill), a caller who could hold grants on items but holds none on this one, or names one
   that does not exist, gets `not_found` with the fixed message "not found" before the method runs, and their list
   that shows nothing succeeds empty; every other refusal stays `permission_denied`. When the method itself finds no
   row of that type, return the same bytes, `connect.NewError(connect.CodeNotFound, errors.New("not found"))`, never a
   message that tells a missing item from a hidden one.

2. **Generate.** Run `go tool tenantkit gen`. It rewrites `gen/` (Go stubs, the access table, permission constants
   such as `apiv1.PermItemWrite`) and, with a UI, `ui/src/lib/gen/`. Commit both.

3. **Grant the permission.** A new permission does nothing until a role holds it: add it in `api/acl/roles.yaml`
   (the `add-role-or-permission` skill).

4. **Implement once,** in `api/internal/service/`, beside the generated methods. The build fails until the service
   implements every method of the generated handler interface. Put queries in `api/internal/store/` (here a
   `RenameItem` you write, returning `sql.ErrNoRows` when no row matched); a new table needs a migration (the
   `add-migration` skill).

   ```go
   func (s *Service) RenameItem(ctx context.Context, req *connect.Request[apiv1.RenameItemRequest]) (*connect.Response[apiv1.RenameItemResponse], error) {
   	it, err := store.RenameItem(ctx, s.db, req.Msg.GetId(), req.Msg.GetTitle())
   	if errors.Is(err, sql.ErrNoRows) {
   		return nil, connect.NewError(connect.CodeNotFound, errors.New("item not found"))
   	}
   	if err != nil {
   		return nil, s.internal(ctx, "rename item", err)
   	}
   	return connect.NewResponse(&apiv1.RenameItemResponse{Item: &apiv1.Item{Id: it.ID, Title: it.Title}}), nil
   }
   ```

   A refusal the caller acts on (a taken title, a limit, try again later) is `rpc.Refuse(code, "title_taken",
   ...)`: its message is exactly that lower_snake name, which the UI matches on, and `rpc.WithField("title")`,
   `rpc.WithRetryAfter(d)` and `rpc.WithQuota(subject)` add google.rpc `BadRequest`, `RetryInfo` and `QuotaFailure`
   details. The UI server reads them with `refusalOf(err)` from `@hom3lab/tenant-kit-server`: `{code, name, field,
   retryAfterSeconds, quota}`.

5. **Test through the chain,** in `api/internal/service/service_test.go`, with its `newEnv`, `signIn` and `as`
   helpers: the call succeeds for a role holding the permission, is `permission_denied` for a person without it and
   `invalid_argument` for a request that breaks a rule. On a `deny_as_not_found` type, also test that an item the
   caller holds no grant on and an item that does not exist give the same code and message.

   ```go
   func TestMemberCannotRenameItem(t *testing.T) {
   	e := newEnv(t)
   	_, token := e.signIn(t, "tester", "member")
   	_, err := e.client.RenameItem(context.Background(), as(token, &apiv1.RenameItemRequest{Id: "x", Title: "new"}))
   	if connect.CodeOf(err) != connect.CodePermissionDenied {
   		t.Fatalf("err %v, want permission_denied", err)
   	}
   }
   ```

   Usernames and passwords exist only in tests; never write one anywhere else.

6. **Expose it** where it is needed: as an MCP tool with the `add-mcp-tool` skill, on a screen with `add-screen`.

## Check

```sh
go tool tenantkit gen
go vet ./...
go test -race ./...
go tool tenantkit check
```

All pass, and `gen/` (and `ui/src/lib/gen/`) has no change left to commit after `go tool tenantkit gen`.

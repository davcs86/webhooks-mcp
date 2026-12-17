---
# tenantkit: generated, do not edit
name: add-offline-screen
description: Add a screen that keeps working with no connection to a tenant-kit tenant generated with ui.offline - a page under the (offline) route group, the collection it keeps on the device, the replay-marked RPC its outbox sends, a JSON endpoint for its reads, and their checks. Use when a tenant generated with ui.offline needs a screen that saves on the device and sends later, or a new command for its outbox.
---

# Add an offline screen

A tenant generated with `ui: {offline: true}` has a second kind of screen. A page under
`ui/src/routes/(offline)/` loads from the kit's service worker with no network, keeps what it shows in the
browser (a local store, one IndexedDB database per signed-in person) and queues its writes in the outbox, which
uploads them in order, through the kit's `/offline/outbox` route, whenever the network and a session allow. The API
applies each queued write exactly once: the RPC it calls is replay-marked, and its handler does all its work inside
`rpc.ReplayTx`. Everything else in the UI follows the `add-screen` skill; this skill covers only what differs.
Files whose first line says `tenantkit: generated, do not edit` belong to the kit; change only the files this skill
names.

`ui.offline` is set when the tenant is generated (`tenantkit new`). `tenantkit check` and `tenantkit upgrade` refuse
it in a tenant generated without it: the kit's offline files import tenant files that such a tenant lacks.

## Where things go

| What | Where | Owner |
|---|---|---|
| Pages that work offline | `ui/src/routes/(offline)/<screen>/+page.svelte` | you |
| The group's layout (client-rendered, the shell from the cached identity) and the sync page `/offline/sync` | `ui/src/routes/(offline)/+layout.svelte`, `+layout.ts`, `(offline)/offline/` | kit |
| What the device keeps: collections, schema version and migration, the sync sheet's names, the applied handlers | `ui/src/lib/offline/collections.ts` | you |
| The app's name on the device (web manifest) | `ui/src/lib/offline/app.ts` | you |
| The store and outbox, opened once per page | `ui/src/lib/offline/client.ts` (`offline()`) | kit |
| JSON endpoints an offline page reads | `ui/src/routes/api/<name>/+server.ts` | you |
| Worker code of your own (push messages, say); it must not answer `fetch` | `ui/src/lib/slots/worker.ts` | you |
| The service worker | `ui/src/service-worker/` | kit |
| Its end-to-end test | `ui/e2e/<screen>.spec.ts`, as the sample's `ui/e2e/offline-items.spec.ts` | you |

The generated sample is one of each: `CreateItem` is replay-marked, `(app)/items` is the server-rendered list,
`(offline)/items/new` adds an item offline, and `collections.ts` keeps `items`. Replace it with your own, or keep it.

## Rules

- **A page under `(offline)` is client-rendered** (the kit's `+layout.ts` turns server rendering off) and takes no
  data from the server: no `+page.server.ts`, `+layout.server.ts` or `+server.ts` under the group, so no load function
  and no form action. `tenantkit check` names each one. With JavaScript off the page shows "This screen needs
  JavaScript" and nothing else (`DESIGN.md` principle 4's exception). The sample's Add item is therefore a page of its
  own, not a sheet over the list.
- **Reads** come from the local store, or from your own JSON endpoints under `/api/`, outside the group. Without a
  session the kit answers 401 there (and at `/offline/identity` and `/offline/outbox`), never the redirect to
  `/login` that every other path gets, so client code can tell. The worker never caches them: what a page keeps, it
  puts in the local store.
- **A write is one `store.write`**: the local change and `tx.enqueue(...)` of the command that carries it, so both are
  kept or neither. An entry is refused at enqueue above 48 000 bytes encoded (`OfflineError` `too_large`): split the
  data across entries. Storage the browser refuses (full, private mode) rejects with `storage_unavailable`; say so to
  the person, nothing was kept.
- **The RPC is replay-marked**, `(tenantkit.auth.v1.replay) = {}` beside its access rule. Code generation refuses
  it on a streaming method and on one whose access is `public` or `service`.
- **The handler does everything inside `rpc.ReplayTx`** and nothing outside the callback: no write, no message, no
  call to another service. A repeated upload returns the first answer without running the callback, but code outside
  it runs again. Store functions called inside take the transaction, `XxxTx(ctx, tx, …)`. A replay-marked method
  that succeeds for a keyed call without calling `rpc.ReplayTx` is answered `internal` (the call's log line says
  `replay_tx_not_used`), and so is a keyed call that calls it a second time (`replay_tx_used_twice`): one call, one
  `rpc.ReplayTx`. Only a success is stored: a refused call runs again when retried, and is refused again.
- **A record created offline carries its id from the client**, validated in the proto (the sample:
  `^[A-Za-z0-9_-]{22,64}$`). An id that exists is answered `already_exists`, never overwritten.
- **Answers are acknowledgements**, not data sets: a stored answer is at most 64 KiB, and a larger one fails the
  call. Keys are kept 90 days; the upload route refuses an entry created more than 89 days ago (`refused: expired`).
- An upload is at most 50 entries and 56 000 bytes, so the UI's route in `platform-tenant.yml` keeps `body_limit:
  64KB` or more (the `platform-manifest` skill).
- An entry the API refuses stays on the device, shown in the sync sheet until the person discards it; one that fails
  on the server 5 times in a row is stuck and blocks the entries behind it. Network failures, timeouts and
  `unavailable` never count: an outage of any length loses nothing. The words are fixed (`PATTERNS.md` P15,
  `DESIGN.md` §8.2's second table): saved offline, "Saved on this phone. It will be sent when you're back online."

## Steps

1. **Contract.** In `proto/<pkg>/v1/<pkg>.proto`, mark the method and let the client name the record (the `add-rpc`
   skill has the rest):

   ```proto
   // Adds an item. The UI's outbox may send it again: it answers the first call's response.
   rpc CreateItem(CreateItemRequest) returns (CreateItemResponse) {
     option (tenantkit.auth.v1.access) = {permission: "item:write"};
     option (tenantkit.auth.v1.replay) = {};
   }

   message CreateItemRequest {
     string title = 1 [(buf.validate.field).string = {min_len: 1, max_len: 200}];
     // Chosen by the client, which may be offline. A taken id is refused (already_exists), never replaced.
     string id = 2 [
       (buf.validate.field).required = true,
       (buf.validate.field).string.pattern = "^[A-Za-z0-9_-]{22,64}$"
     ];
   }
   ```

   Run `go tool tenantkit gen`: it marks the method in the generated `Methods` table and lists its procedure in
   `ui/src/lib/gen/<pkg>/v1/permissions.gen.ts` as `replayProcedures`, the list `/offline/outbox` replays. A method
   outside it is answered `refused: not_replayable`.

2. **Implement inside `rpc.ReplayTx`,** in `api/internal/service/`, with a store function that takes the transaction
   and returns `ErrItemExists` when the id is taken (its own unique-violation check, `kitstore.IsUniqueViolation`):

   ```go
   func (s *Service) CreateItem(ctx context.Context, req *connect.Request[apiv1.CreateItemRequest]) (*connect.Response[apiv1.CreateItemResponse], error) {
   	// Replay-marked: every write goes through tx, and nothing outside it may happen here, or a replay repeats it.
   	res, err := rpc.ReplayTx(ctx, func(tx *sql.Tx) (*apiv1.CreateItemResponse, error) {
   		it, err := store.CreateItemTx(ctx, tx, req.Msg.GetId(), req.Msg.GetTitle())
   		if err != nil {
   			return nil, err
   		}
   		return &apiv1.CreateItemResponse{Item: &apiv1.Item{Id: it.ID, Title: it.Title}}, nil
   	})
   	var refusal *connect.Error
   	switch {
   	case errors.Is(err, store.ErrItemExists):
   		return nil, rpc.Refuse(connect.CodeAlreadyExists, "item_exists", rpc.WithField("id"))
   	case errors.As(err, &refusal):
   		return nil, refusal
   	case err != nil:
   		return nil, s.internal(ctx, "create item", err)
   	}
   	return connect.NewResponse(res), nil
   }
   ```

   Without an `Idempotency-Key` the same handler runs as any other (`rpc.ReplayTx` is then a plain transaction), so
   a server-rendered form may call the same RPC.

3. **Test it twice with one key,** in `api/internal/service/service_test.go` (the generated `newEnv`, `signIn`, `as`
   and, with the key, `newID`): the second call answers the first call's response, marked `x-replayed: true`, and the
   table holds one row. Count the rows of every table the handler writes. Also test that a taken id is
   `already_exists`, and that an id outside the pattern is `invalid_argument`.

   ```go
   func TestCreateItemTwiceWithOneKeyMakesOneRow(t *testing.T) {
   	e := newEnv(t)
   	_, token := e.signIn(t, "tester", "admin")
   	ctx := context.Background()
   	msg, key := &apiv1.CreateItemRequest{Id: newID(t), Title: "first"}, newID(t)
   	var answers []*connect.Response[apiv1.CreateItemResponse]
   	for range 2 {
   		req := as(token, msg)
   		req.Header().Set("Idempotency-Key", key)
   		res, err := e.client.CreateItem(ctx, req)
   		if err != nil {
   			t.Fatal(err)
   		}
   		answers = append(answers, res)
   	}
   	if !proto.Equal(answers[0].Msg, answers[1].Msg) || answers[1].Header().Get("x-replayed") != "true" {
   		t.Fatal("the second call ran the method again instead of answering the stored response")
   	}
   	var rows int
   	if err := e.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM items`).Scan(&rows); err != nil {
   		t.Fatal(err)
   	}
   	if rows != 1 {
   		t.Fatalf("%d rows, want 1", rows)
   	}
   }
   ```

4. **The collection, its name and its applied handler,** in `ui/src/lib/offline/collections.ts`. Add the object
   store (key path, indexes) and raise `version`; `migrate(db, from)` runs in the upgrade. `names` gives the sync
   sheet's words for the method; a method without one shows its procedure. `applied` runs, for each entry of that
   procedure the server applied, in the transaction that deletes the entry (`lib/offline/client.ts` registers each
   before the outbox starts): reconcile or prune the local row there, now that the server has it. A handler that
   throws keeps the entry and counts as a server error.

   ```ts
   export const collections: Collections = { items: { keyPath: 'id' } };
   export const version = 1;

   export const names: Record<string, string> = {
   	'/reports.v1.ReportsService/CreateItem': 'Add item'
   };

   export const applied: Record<string, Parameters<Outbox['onApplied']>[1]> = {
   	// The server's list is the truth once the item is applied: the device's copy goes.
   	'/reports.v1.ReportsService/CreateItem': (tx, entry) => {
   		if (entry.group !== undefined) tx.delete('items', entry.group);
   	}
   };
   ```

   The handler also gets the server's answer as its third argument, for a field only the server sets.

5. **The page,** `ui/src/routes/(offline)/items/new/+page.svelte`, with the design system's components as in
   `add-screen`. It gets the store from `offline()`, which answers `{reason: 'no_identity'}` when no one has signed in
   on this device (the group's layout then shows "Sign in needs a connection"). One `store.write` keeps the row and
   queues the command, with `group` naming the record so the sync sheet shows its entries as one row:

   ```ts
   import { create } from '@bufbuild/protobuf';
   import { CreateItemRequestSchema, ReportsService } from '../../../../lib/gen/reports/v1/reports_pb.js';
   import { offline } from '../../../../lib/offline/client.js';

   const createItem = {
   	procedure: `/${ReportsService.typeName}/${ReportsService.method.createItem.name}`,
   	input: CreateItemRequestSchema
   };

   async function save(title: string): Promise<boolean> {
   	const o = await offline();
   	if ('reason' in o) return false;
   	const id = newId(); // 16 random bytes, base64url: the pattern CreateItem's id takes
   	await o.store.write((tx) => {
   		tx.put('items', { id, title });
   		tx.enqueue(createItem, create(CreateItemRequestSchema, { id, title }), { group: id });
   	});
   	return true;
   }
   ```

   On success the page says "Saved on this phone. It will be sent when you're back online."; a rejected write
   (`storage_unavailable`) says the device's storage is not available, and nothing was kept. The sample's page is the
   whole of it, with its form, its checks and `newId`. Add the page to `ui/src/lib/nav.ts`: the kit's "You are
   offline" page lists the sync page and then the group's entries there.

6. **Reads from the server,** when a page needs more than the device holds: a tenant-owned endpoint under `/api/`,
   `ui/src/routes/api/items/+server.ts`, calling the API as any server code does:

   ```ts
   import { toHttpError } from '@hom3lab/tenant-kit-server';
   import { json } from '@sveltejs/kit';
   import { ReportsService } from '../../../lib/gen/reports/v1/reports_pb.js';
   import { server } from '../../../lib/server/api.js';
   import type { RequestHandler } from './$types';

   export const GET: RequestHandler = async (event) => {
   	try {
   		const res = await server().api.forRequest(event).service(ReportsService).listItems({});
   		return json({ items: res.items.map(({ id, title }) => ({ id, title })) });
   	} catch (err) {
   		throw toHttpError(err);
   	}
   };
   ```

   The page fetches it, treats 401 as "sign in", and puts what it keeps in the store. Offline the fetch fails: show
   what the store has.

7. **Test the screen end to end,** as `ui/e2e/offline-items.spec.ts` does: wait for the worker to be active, cut the
   network with `context.setOffline(true)`, save, see "Offline · 1 waiting" in the header, restore the network, see
   "Synced" and the record on the server's list exactly once. Check what the device holds through IndexedDB (the
   sample's `onDevice`). Run axe on the page at 390, 980 and 1280 px in both themes, and check that with JavaScript
   off it shows "This screen needs JavaScript" and nothing else, as the kit's `nojs.spec.ts` does for `/offline/sync`.

## Check

```sh
go tool tenantkit gen
go tool tenantkit check
go test -race ./...
scripts/ui-e2e.sh
```

All pass: `go test` runs the handler's twice-with-one-key test, and `scripts/ui-e2e.sh` (`pnpm test:e2e` in `ui/`)
starts the API and the UI and runs every end-to-end test, the kit's offline specs and yours. `gen/` and
`ui/src/lib/gen/` have no change left to commit after `go tool tenantkit gen`. The pull request says "Deviations from
the design: none", or lists each with the owner decision that allows it (`AGENTS.md`).

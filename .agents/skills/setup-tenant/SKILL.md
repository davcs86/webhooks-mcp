---
# tenantkit: generated, do not edit
name: setup-tenant
description: Start a tenant-kit tenant repository - fill tenantkit.yaml, run the tenantkit scaffolder, check what it generated and make the first commit. Use when a repository holds no generated tenant yet, for example one just created from the tenant template or an empty one.
---

# Set up a tenant

`tenantkit` generates a whole tenant (contracts, API, optional UI and MCP, CI, the edge manifest) from one answers
file, `tenantkit.yaml`. Files whose first line says `tenantkit: generated, do not edit` belong to the kit; everything else
is written once and is the tenant's.

You need Go, Docker (code generation runs in the kit's codegen image) and, with the `ui` part, Node 24 and pnpm
(`corepack enable`).

## Steps

1. **Fill `tenantkit.yaml`** at the repository root. Ask the owner for every value they have not stated; never guess
   a name, repository or registry.

   ```yaml
   kit: v1.4.0                           # the kit version; every kit artifact is used at this one
   name: reports                         # the tenant's name
   repository: github.com/<owner>/<repo> # also the Go module path, unless module: is given
   image: {registry: ghcr.io/<owner>}    # images <registry>/<name>-api and <registry>/<name>-ui, unless image.repositories names one
   parts: [api, ui, mcp]                 # api always; ui and mcp optional
   store: sqlite                         # sqlite | postgres
   identity: [local]                     # non-empty subset of local, sso, ldap
   acl: {resource_grants: false}         # true adds per-resource grants to roles
   service_auth: token
   exposure: private                     # private | public: the zone the manifest suggests
   external_accounts: provision          # provision | existing: who an external identity source may create
   ```

   `name` is lowercase letters, digits and single hyphens, at most 32 characters. It names the API binary
   (`<name>-api`), the proto package (`proto/<pkg>/v1/`, `<pkg>` being the name with `_` for `-`) and, with `sso` or `ldap`, the directory
   groups (`<name>` and `<name>-<role>`). `tenantkit` refuses a name the edge platform reserves and says why. The
   `configure-identity` skill helps choose `identity`. The keys under "Optional keys" below are optional; leave each
   out unless the owner asks for it.

2. **Generate.** From the repository root, with `<version>` equal to `kit:`:

   ```sh
   go run github.com/davcs86/homelab-tenant-kit/go/cmd/tenantkit@<version> new
   ```

   It reads `./tenantkit.yaml`, writes the tree, runs code generation and tidies `go.mod`. It refuses to write over any
   file it generates and names each one that exists (for example `AGENTS.md` or `CLAUDE.md` from a template): move
   those aside, run it again, then copy your own rules back into the generated `AGENTS.md`. From now on the
   scaffolder runs as `go tool tenantkit`, pinned by `go.mod`.

3. **The UI's lockfile** (with `ui`): CI and the image install with `--frozen-lockfile`, so write it now and commit it.

   ```sh
   cd ui && pnpm install
   ```

4. **The palette** (with `ui`): the one visual choice a tenant makes. Ask the owner for the tenant's colours, or keep
   the kit's neutral default. Write them in `ui/src/routes/layout.css`, after its two imports, as palette tokens
   only (`--primary`, `--primary-ink`, `--background`, …), each with a light value and the same dark value in all
   three dark blocks; never a fixed token (sizes, radii, type) or a component class. `.agents/design-system/PALETTE.md`
   lists the tokens, the contrast pairs and the default, with an example:

   ```css
   :root {
   	--primary: oklch(0.53 0.17 38);
   }
   :root[data-theme='dark'] {
   	--primary: oklch(0.78 0.13 55);
   }
   :root[data-resolved='dark'] {
   	--primary: oklch(0.78 0.13 55);
   }
   @media (prefers-color-scheme: dark) {
   	:root:not([data-theme='light']) {
   		--primary: oklch(0.78 0.13 55);
   	}
   }
   ```

   The kit-owned `ui/e2e/palette.spec.ts`, part of `pnpm test:e2e`, fails naming the token when a pair falls under
   WCAG AA contrast in either theme or a fixed token is overridden. The rest of the design system is the kit's
   (`.agents/design-system/`; the `add-screen` skill builds screens on it).

5. **Names.** The generated contract is an example: an `items` resource with `item:read` and `item:write`, and the
   roles `admin` and `member` in `api/acl/roles.yaml`. Rename it to the tenant's own resource now, with the `add-rpc`,
   `add-migration` and `add-role-or-permission` skills, or keep it. Before the first merge `0001_items.sql` may still
   change; after it, never.

6. **First commit.**

   ```sh
   git add --all
   git commit -m "Generate the tenant from tenantkit.yaml"
   ```

7. **The first administrator,** once the platform runs the tenant: with `local` in `identity`, run
   `<name>-api admin create <username> --role admin` on the running service (the password on stdin). With only `sso`
   or `ldap`, the first person to sign in holding the groups `<name>` and `<name>-admin` is the administrator. No
   migration and no code ever creates a user.

## Optional keys

Left out, each key keeps the tenant kit v1.0.0 generated. Changing one in an existing tenant takes
`go tool tenantkit upgrade`, which rewrites only kit-owned files: `go tool tenantkit check` then names each
`platform-tenant.yml` entry to change by hand, and the generated tests fail until your own files agree.

| Key | Default | What it changes | What proves it |
|---|---|---|---|
| `ports: {api, mcp, ui}` | 8080, 8081, 3000 | The API's internal listener, the MCP listener (`mcp` part) and the UI's port (`ui` part) in `main.go`, `EXPOSE`, the manifest's routes and `API_BASE_URL`, and the smoke and end-to-end scripts. Each is 1024 to 65535, all differ, and `mcp` and `ui` need their part. | `go tool tenantkit check`, `scripts/smoke.sh <image>` |
| `listeners: {<name>: <port>}` | none | The tenant's own listeners: `EXPOSE` lists their ports, and `serve` refuses to start unless `api/internal/listeners/listeners.go` returns exactly these names and ports, naming each difference. A name follows the tenant-name pattern; a port follows the `ports` rules and differs from them. | `go test -race ./...` (`TestListenersMatchTenantkitYAML`), `scripts/smoke.sh <image>` (one `listening` line per listener) |
| `mcp: {max_connections, advertised_scopes, wire, server_name}` | 0 (no cap), none, `connect`, none | The MCP listener's cap, the scopes it advertises and its wire profile; each needs the `mcp` part, and the `add-mcp-tool` skill describes them. | `go tool tenantkit check`, `scripts/smoke.sh <image>` |
| `image.repositories: {api, ui}` | `<registry>/<name>-api`, `<registry>/<name>-ui` | The repository CI pushes the image to and the manifest names: a host and path, no tag or digest. `ui` needs the part; `image.registry` stays required. | `go tool tenantkit check`, `scripts/platform-manifest-test.sh` |
| `backup` | `true` | `false` leaves the SQLite `backup` entry out of the manifest; refused with `store: postgres`. | `scripts/platform-manifest-test.sh` |
| `bind: {<listener>: <VARIABLE>}` | none: every listener on all interfaces | Names, per listener (`api`, `mcp` or a `listeners` name), the variable holding its bind address: unset or empty means all interfaces, as before; an IP address, or `<IP>:<port>` with the listener's own port, binds there; a host name, or another port, stops `serve`, naming the variable, never its value. An entry `{env: <VARIABLE>, when_unset: off}` (a tenant listener only) leaves that listener unstarted while the variable is unset, logged once; `when_unset: all` is the plain entry without the manifest needing the variable. The manifest passes each variable to the API (`go tool tenantkit check` names it) and `scripts/smoke-contract.sh`'s default `SMOKE_ENV` binds each listener that starts unset to `0.0.0.0:<port>`. The kit's own variables (`DATA_DIR`, `AUTH_MODE`, `SERVICE_KEYS`, `AUDIT_KEY`, `LDAP_*`, `DATABASE_*` and the rest) cannot be named. | `go test -race ./...`, `scripts/smoke.sh <image>` |
| `store_options: {secure_delete: true}` | off | SQLite overwrites deleted content instead of leaving it in free pages until reused; refused with `store: postgres`. | `go test -race ./...` |
| `audit: {usernames: hashed}` | `plain` | Refused sign-ins are audited with a keyed hash of the username, never the username (the `configure-identity` skill); needs `local` or `ldap`. The manifest gains the secret `audit_key` and `AUDIT_KEY`. | `go tool tenantkit check`, `go test -race ./...` |
| `directory: {ldap: true}` | off | Role refresh from the platform's directory, the delayed role-loss cleanup and the directory's admin verbs (the `configure-identity` skill); needs `sso` or `ldap`, refused with `mcp`. | `go tool tenantkit check`, `go test -race ./...` |
| `ui: {user_screens, token_screen}` | both `true` | `false` leaves out the kit's users and roles screens (with their Add user, Reset password and Change single sign-on pages), or its access-token screen: their routes, navigation entries and end-to-end tests are not generated, and `go tool tenantkit upgrade` removes them. The API's RPCs and the admin CLI stay. Needs the `ui` part. | `cd ui && pnpm test:e2e` (`shell.spec.ts` checks their pages answer 404) |
| `ui: {public_paths}` | none | The app's own paths an anonymous visitor reaches besides the kit's: an exact path, or a pattern ending in `/*` for every path below it (the `add-screen` skill). Needs the `ui` part. | `go tool tenantkit check`, `cd ui && pnpm test:e2e` (`auth.spec.ts` reaches each without a session) |
| `ui: {e2e_role}` | the first role without `tenantkit_users:manage` | The role `scripts/ui-e2e.sh` gives the people the kit's end-to-end tests sign in (v1.4.2): the member's, and the test person's too when no role manages users, so you can confine the first such role (an admin running the app but not its users, say) to an area of its own without turning the kit's specs red. It must be a role of `api/acl/roles.yaml` without `tenantkit_users:manage`; the script stops, naming it, otherwise. Needs the `ui` part. | `go tool tenantkit check`, `cd ui && pnpm test:e2e` |
| `ui: {offline: true}` | `false` | Screens that work with no connection: the kit's service worker and offline shell, the `(offline)` route group, the local store and outbox, `/offline/identity` and `/offline/outbox`, and the generated sample's offline Add item (the `add-offline-screen` skill). Needs the `ui` part, and is set at `tenantkit new` only: `check` and `upgrade` refuse it in a tenant generated without it. The UI's route in `platform-tenant.yml` needs `body_limit: 64KB` or more. | `go tool tenantkit check`, `cd ui && pnpm test:e2e` (`offline.spec.ts`, `offline-items.spec.ts`) |
| `sessions: {ttl, sliding, touch_interval, roles}` | `12h`, `false`, `1h`, none | How long a session lasts, whether each use extends it, and per role (the `configure-identity` skill); a role under `roles` must be one `api/acl/roles.yaml` defines. | `go tool tenantkit check`, `go test -race ./...` |
| `acl: {one_role_per_resource: true}` | off | A user holds at most one role on a resource: the kit's own migration stream adds a unique index on grants, and a second role is refused (the `add-role-or-permission` skill). | `go tool tenantkit check`, `go test -race ./...` |
| `admin_cli: {unlink: false}` | `true` | `<name>-api admin unlink` refuses and changes nothing, for a tenant that unlinks people only through its own path (the `configure-identity` skill); `admin relink` and the API's RPCs stay. | `go tool tenantkit check` |

## Listeners, tasks and health checks

Three files are yours, written once with a default that does nothing; `tenantkit upgrade` writes each only when it is
absent and newer than the kit the tenant last upgraded from, so a file you deleted is not written back:

- `api/internal/listeners/listeners.go`: `List` returns an `app.Listener` per entry of `listeners`, with a `Handler`
  (HTTP) or a `Serve` func given the socket (any other protocol). `serve` starts them after migrations beside the
  kit's servers, logs each as `{"msg":"listening",...,"listener":"<name>"}` and stops them within the kit's 8 s
  shutdown budget. A `Serve` that returns before shutdown, `nil` included, stops the process.
- `api/internal/tasks/tasks.go`: `List` returns `app.Task`s (`Name`, `Run`) and `health.Check`s. Tasks start after
  migrations and before any listener; their context ends at shutdown and they are waited for within the same
  budget. A task that returns before shutdown, `nil` included, or panics stops `serve` with an error. The checks join
  the store's on the API's `/healthz`; a listener answers its own health from `Deps.Checks` with `health.Evaluate`.
- `api/internal/legacy/import.go`: the one-time import (the `add-migration` skill).

## The smoke test's contract

`scripts/smoke.sh` is the kit's, but what it calls of your contract is yours: `scripts/smoke-contract.sh`, written
with the generated sample's values, and by `tenantkit upgrade` only when it is absent and newer than the tenant's previous kit. When your proto replaces the
sample service, set its variables to your own:

- `SMOKE_GUARDED_METHOD` and `SMOKE_GUARDED_BODY`: a method the smoke's signed-in person may call
  (`<pkg>.v1.<Service>/<Method>`) and its JSON request. That person holds the role that manages users, or else the
  first role.
- With `mcp`: `SMOKE_MCP_SCOPE`, a scope in `api/acl/roles.yaml` for that person's access token, and `SMOKE_MCP_TOOL`
  and `SMOKE_MCP_TOOL_ARGS`, a tool the token may call and arguments it succeeds with: a JSON object on one line. The
  smoke adds the argument `smokeUnknown` to them and expects the tool to refuse it.
- `SMOKE_ENV` (default none, or with `bind` the bind address of each listener that starts while its variable is
  unset, `<VARIABLE>=0.0.0.0:<port>`): settings of your own that `serve` needs to start, a bash array of `NAME=value`
  entries, such as `SMOKE_ENV=(REGION=eu)`. The smoke passes each with `-e` to every container it runs from the
  API image; with `ui`, `scripts/ui-e2e.sh` exports each to the API it starts unless the environment sets it. A
  contract written before `SMOKE_ENV` existed sets none, and the smoke runs as before. When
  `api/acl/roles.yaml` declares `service_classes`, the smoke gives `serve` a throwaway `SERVICE_KEYS` itself, a key of
  each class; a `SERVICE_KEYS` entry here is used instead (the `add-role-or-permission` skill).

The smoke runs the API image at the `mem_limit` that `platform-tenant.yml` gives the service `api` (and
`scripts/ui-smoke.sh` the UI's at the `ui` one), read with tenantkit's manifest subcommand; a manifest it cannot read
stops it before any container starts. `go tool tenantkit check` accepts a tenant's own `ui` `mem_limit`.

`scripts/smoke.sh <image>` stops before it starts a container when the file is missing, a variable is empty or an
entry of `SMOKE_ENV` is not `NAME=value`.

## Check

```sh
go tool tenantkit check
gofmt -l .
go vet ./...
go test -race ./...
scripts/platform-manifest-test.sh
```

`gofmt -l .` prints nothing and the rest pass. With `ui`, also:

```sh
cd ui && pnpm check && pnpm test:e2e
```

Then push: the repository's CI (contracts, API, UI, image and smoke test) is green.

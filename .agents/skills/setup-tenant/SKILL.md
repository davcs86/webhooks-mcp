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

4. **Names.** The generated contract is an example: an `items` resource with `item:read` and `item:write`, and the
   roles `admin` and `member` in `api/acl/roles.yaml`. Rename it to the tenant's own resource now, with the `add-rpc`,
   `add-migration` and `add-role-or-permission` skills, or keep it. Before the first merge `0001_items.sql` may still
   change; after it, never.

5. **First commit.**

   ```sh
   git add --all
   git commit -m "Generate the tenant from tenantkit.yaml"
   ```

6. **The first administrator,** once the platform runs the tenant: with `local` in `identity`, run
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
- `SMOKE_ENV` (default none): settings of your own that `serve` needs to start, a bash array of `NAME=value`
  entries, such as `SMOKE_ENV=(REGION=eu)`. The smoke passes each with `-e` to every container it runs from the
  API image. A contract written before `SMOKE_ENV` existed sets none, and the smoke runs as before.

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

---
# tenantkit: generated, do not edit
name: add-part
description: Add the UI or MCP part to an existing tenant-kit tenant with tenantkit add, merge the manifest entries it prints into platform-tenant.yml, and bring the new part's checks to green. Use when a tenant generated without ui or mcp in tenantkit.yaml's parts needs a web UI or MCP tools.
---

# Add a part

`tenantkit.yaml`'s `parts` decide what a tenant has: `api` always, `ui` (a SvelteKit app on the kit's design system)
and `mcp` (the contract's marked RPCs as MCP tools). Adding a part later gives the same tree as generating with it
from the start.

## Rules

- `tenantkit add` writes the part's kit-owned files and only creates tenant files that are absent; it never changes a
  file you own. It stops, changing nothing, when a kit-owned file was edited: undo that edit first.
- It never edits `platform-tenant.yml`. It prints the entries the part needs, and `tenantkit check` fails until they are
  merged.
- Add one part per change, and never edit `parts` in `tenantkit.yaml` by hand: `tenantkit add` does it.

## Steps

1. **Add it** from the repository root, on a clean work tree:

   ```sh
   go tool tenantkit add ui
   ```

   or `go tool tenantkit add mcp`. It adds the part to `tenantkit.yaml`, writes its files, regenerates code and prints
   `Merge into platform-tenant.yml; tenantkit check fails until it holds these entries:` followed by YAML.

2. **Merge the printed entries** into `platform-tenant.yml` by hand, beside what is there (the `platform-manifest` skill):
   for `ui` the `ui` image, route and service; for `mcp` the `mcp` route on the API's MCP listener and, with `sso`,
   its OIDC client and the API's `MCP_OAUTH_*` settings.

3. **For `ui`:** write and commit the lockfile, which CI and the image install from:

   ```sh
   cd ui && pnpm install
   ```

   Screens are added with the `add-screen` skill; `ui/README.md` lists the UI's own tests.

4. **For `mcp`:** the RPCs already marked `option (tenantkit.auth.v1.mcp_tool)` become tools at once (the generated
   `ListItems` is one). Mark more with the `add-mcp-tool` skill, and give a scope in `api/acl/roles.yaml` the
   permissions MCP clients need.

5. **Commit** `tenantkit.yaml`, `tenantkit.sum`, the new files, `gen/` and the manifest together.

## Check

```sh
go tool tenantkit check
go test -race ./...
scripts/platform-manifest-test.sh
```

`tenantkit check` prints `kit-owned files match tenantkit.yaml` and the rest pass. For `ui`, also:

```sh
cd ui && pnpm check && pnpm test:e2e
```

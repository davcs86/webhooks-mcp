---
# tenantkit: generated, do not edit
name: platform-manifest
description: Edit a tenant-kit tenant's platform-tenant.yml - the manifest the edge platform runs the tenant from - and prove it with the contract test against the platform's schema and tenantkit check. Use when a tenant changes what it asks of the platform - images, secrets, settings, routes, OIDC clients, roles, resources - or after tenantkit add or a new identity source prints entries to merge.
---

# Edit the edge manifest

`platform-tenant.yml` tells the edge platform what the tenant is and needs: its images, services and their
environment, secrets, settings, routes, OIDC clients, role groups and backups. It is the tenant's file: tenantkit
writes it once and never rewrites it. The platform's owner copies it into the platform when registering or
updating the tenant; the platform decides where it runs and under which host names.

## Rules

- Values are data. Reference what the platform provides with `${...}`: `${secret.<key>}`, `${setting.<key>}`,
  `${route.<key>.origin}`, `${service.<key>.host}`, `${oidc.<client>.id}` and `${oidc.<client>.secret}`,
  `${platform.sso_issuer}`. Never write a host name, an address or a secret value.
- Every service has a `mem_limit`. Host ports, host paths, capabilities and running as root cannot be written.
- A secret the tenant generates is `{source: generated, kind: token}` with the `min_length` (and `pattern`) the
  service checks at start; one the platform's owner supplies is `{source: owner, type: string}`.
- The API's internal listener (`ports.api` in `tenantkit.yaml`, 8080 by default) is never routed. Only the UI
  (`ports.ui`, 3000) and, with `mcp`, the API's MCP listener (`ports.mcp`, 8081) are, each route on that port. A
  tenant listener (`listeners`) is routed only by a route you add (`service: api`, its port); tenantkit writes none.
- `images.<key>.repository` is `<registry>/<name>-<key>` unless `image.repositories` names the image's repository.
  With `store: sqlite`, `backup:` lists `{volume: data, sqlite: <name>.db, uid: 10001}` unless `backup: false`, which
  leaves it out (remove it by hand from an existing manifest). `tenantkit check` names each route port, repository or
  backup entry that `tenantkit.yaml` needs and the manifest lacks.
- A declared `pattern` must read alike in the platform's regular expressions and in JavaScript: no inline flags, no
  `{,`, at most 256 characters, and no repeated group holding an alternation or a variable count; tenantkit names a
  pattern the platform would refuse.
- With `ldap: true` the platform sets every `LDAP_*` setting on the service keyed `api` and mounts the directory's
  CA itself: the manifest must not set or mount them.
- With `sso` or `ldap`, `roles:` lists every role in `api/acl/roles.yaml` (the `add-role-or-permission` skill).
- `AUTH_MODE: "${setting.auth_mode}"` goes to every service that reads it: `api` and `ui` as generated, and any service
  of your own that runs the API image's admin CLI (a profile service such as `admin`), so the CLI refuses and allows
  what the API does. `check` accepts env beyond the generated entries.
- Each `bind` variable of `tenantkit.yaml` (but a `when_unset: all` one) is passed to `api`: a new manifest writes it
  empty (all interfaces, or an off listener unstarted); give it an address or a setting such as
  `API_ADDR: "${setting.api_addr}"`. `check` names a missing one.
- With `audit: {usernames: hashed}`, `secrets:` declares the generated `audit_key` and `api` gets
  `AUDIT_KEY: "${secret.audit_key}"`; `check` names both.
- `SERVICE_KEYS`, needed when `api/acl/roles.yaml` declares `service_classes`, is an object setting whose value the
  platform's registry gives (adding a caller is instance configuration), passed whole as JSON:

  ```yaml
  settings:
    service_keys:
      type: object
      schema:
        type: object
        additionalProperties:
          type: object
          additionalProperties: false
          required: [key, class]
          properties:
            key: {type: string, minLength: 32}
            class: {type: string, enum: [app]}
  services:
    api:
      env:
        SERVICE_KEYS: {json: "${setting.service_keys}"}
  ```

  Each entry is `{"<name>": {"key": "<at least 32 characters>", "class": "<a service_classes class>"}}`; `serve`
  refuses an unknown class or field, a name given twice, the name `internal` and a short key, naming the service and
  never a key. A setting with no default needs its registry value before the first deploy. The manifest is the one
  place a tenant sets it: the kit's smoke and end-to-end scripts give the API they start a throwaway key of each
  class.
- With `ui: {offline: true}` the UI's route keeps `body_limit: 64KB` or more (generated so): the outbox uploads up to
  56 KB at once. `check` names a route below it.
- The UI's `mem_limit` is yours (128m as generated); `check` accepts any value the platform's schema does, and the UI
  smoke runs at it.

## Steps

1. **Edit `platform-tenant.yml`.** When `tenantkit add` or `tenantkit check` printed entries, merge them in as printed,
   beside what is there. For a new setting, declare it under `settings:` and pass it to the service that reads it:

   ```yaml
   settings:
     page_size: {type: integer, default: 50}
   services:
     api:
       env:
         PAGE_SIZE: "${setting.page_size}"
   ```

2. **Make the service read it** with the same name and bounds the manifest declares, and test that it refuses a
   value outside them at start.

3. **Validate** against the platform's schema, which tenantkit vendors at the version the kit pins:
   `scripts/platform-manifest-test.sh` (it runs `go tool tenantkit check --manifest`).

4. **Hand it over.** A change to the manifest reaches the platform only when its owner copies it into the
   platform's repository and deploys; say in the pull request what changed and what the owner must supply (a new
   owner secret, a new route's zone and host name).

## Check

```sh
scripts/platform-manifest-test.sh
go tool tenantkit check
```

The first prints `platform-tenant.yml passes the edge platform's schema`; the second prints
`kit-owned files match tenantkit.yaml`, meaning the manifest holds every entry the configured parts need.

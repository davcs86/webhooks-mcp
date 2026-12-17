---
# tenantkit: generated, do not edit
name: add-role-or-permission
description: Change a tenant-kit tenant's roles, permissions, token scopes, service classes, grant-only and exclusive roles or resource types in api/acl/roles.yaml, let the kit's role migration apply them, keep the edge manifest's role list and SERVICE_KEYS equal, and write the tenant's pre-change hook. Use when a tenant adds, renames or removes a role, gives a role a permission, adds a scope for personal access tokens and MCP, lets keyed services call its own listeners, gives a role only by per-resource grants, forbids two roles together, hides resources a caller holds no grant on, or checks a change to someone's access before it is made.
---

# Add a role or a permission

Who may call what is declared in one tenant-owned file, `api/acl/roles.yaml`. A permission is a string
`<resource>:<action>` that a method names in the contract; a role is a set of permissions; a scope is a set of
permissions a personal access token or MCP token can carry, narrowing its holder's roles.

```yaml
roles:
  admin: [item:read, item:write, tenantkit_users:read, tenantkit_users:manage]
  member: [item:read]
scopes:
  items.read: [item:read]
```

## Rules

- The role migration is the kit's, generated from `roles.yaml`: at every start (and in every test that runs
  `migrations.Run`) the role and permission tables are made equal to the file, after the migration files. Never
  write SQL for roles and never insert a user or an assignment in a migration.
- Removing or renaming a role that still has grants, assignments or directory roles stops the next start (`serve`,
  `admin` and `migrate` alike): the role migration refuses, naming the role and its row counts, never a person. To
  delete it with its rows, list it under `retired_roles` (default none): people holding it lose it. A retired name may
  not also be under `roles`. A role nobody holds is removed without it.

  ```yaml
  roles:
    admin: [item:read, item:write, tenantkit_users:read, tenantkit_users:manage]
  retired_roles: [member]
  ```
- Role and scope names match `^[a-z][a-z0-9_.-]{0,63}$`, permissions `^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`. With `sso` or
  `ldap` in `identity`, people's roles come from directory groups `<name>-<role>`, so each role must also be a valid
  group name: `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, at most 32 characters (no `_` or `.`). `tenantkit check` fails and names
  a role that is not. A grant-only role (below) is exempt: no group gives it.
- `tenantkit_users:read` and `tenantkit_users:manage` are the kit's: they open user administration. A role set where no
  role holds either is valid, but then nobody can use user administration; `tenantkit check` prints a notice naming
  the lines to add.
- A permission no method names grants nothing, and a method whose permission no role holds is refused to everyone.

## Service classes and keys

A caller of the tenant's own listeners (`listeners` in `tenantkit.yaml`), such as another app posting to an ingest
endpoint, is a keyed service: it sends a name and a key, and its class gives it permissions.

```yaml
service_classes:
  app: [message:enqueue]
```

- Class names follow the role-name pattern; `internal` is the kit's own caller and is refused. `services:` keeps its
  meaning (permissions by principal name, for mTLS peers).
- `SERVICE_KEYS` is then required at `serve` (and refused while no class is declared): a JSON object
  `{"<name>": {"key": "<at least 32 characters>", "class": "<class>"}}`. A tenant listener gets the keys from
  `app.Deps.ServiceKeys`: it calls `ServiceKeys.Authenticate(name, key)`, which compares SHA-256 digests in constant
  time, an unknown name included, then `Deps.Authorizer.Allow` with a permission. No Connect listener accepts a
  service key: the contract's RPCs stay with sessions, access tokens and the internal caller.
- Put `SERVICE_KEYS` in the manifest's `api` env, as an object setting (the `platform-manifest` skill): that is the
  one place a tenant sets it. The kit's smoke (`scripts/smoke.sh`) and, with `ui`, its end-to-end script
  (`scripts/ui-e2e.sh`, which `pnpm test:e2e` and the generated CI workflow's end-to-end step run) read the classes
  from `api/acl/roles.yaml` when they run, with tenantkit's roles subcommand, and give the API they start a throwaway
  key of each class, under the class's name; they print no key. A `SERVICE_KEYS` entry in `SMOKE_ENV`
  (`scripts/smoke-contract.sh`), or a `SERVICE_KEYS` in the environment `scripts/ui-e2e.sh` runs in, is used instead,
  for a test of your listener that needs a key it knows. The generated Go tests make their own.
- With `audit: {usernames: hashed}`, `AUDIT_KEY` is needed too, and the kit's files carry it the same way: the
  manifest skeleton declares `audit_key`, and the smoke and end-to-end scripts make a throwaway key. A tenant that
  turns it on later merges the manifest entries `go tool tenantkit check` names.

## Grant-only roles, exclusive roles and resource types

With per-resource grants (`acl: {resource_grants: true}` in `tenantkit.yaml`), three more sections of `roles.yaml`
decide which roles count (each default none; without them nothing changes):

```yaml
roles:
  admin: [tenantkit_users:read, tenantkit_users:manage]
  member: []
  editor: [item:read, item:write]
grant_only:
  editor: {holders: [member]}
exclusive:
  - [admin, member]
resource_types:
  item: {deny_as_not_found: true}
```

- **`grant_only`**: the role is given only by a grant on one resource
  (`<name>-api admin grant <username> <resource-type> <resource-id> <role>`), and only to a user holding one of its
  `holders`, roles held without a grant. It cannot be assigned or given at a user's creation (`acl.ErrGrantOnly`:
  `invalid_argument` over the RPCs, audit outcome `invalid`), and a directory group named after it is ignored, so it
  never goes in `platform-tenant.yml`'s `roles` (`tenantkit check` refuses it there). Its grants count only while
  their holder holds a holder role; it never counts as a role on its own.
- **`exclusive`**: pairs of roles, neither grant-only, that no one holds together. Holding both counts as holding
  neither: `WhoAmI`, the methods and MCP see neither role. A role that can never hold grants (no holder role, and
  exclusive with every holder role, as `admin` above) counts as not held while its holder holds any grant. The kit
  refuses to create a conflict: an assignment or a user's creation (RPCs, CLI and `RoleSet.Assign`) with
  `acl.ErrRoleConflict` (`failed_precondition`, audit outcome `role_conflict`); a grant with `acl.ErrNoTarget`,
  answered exactly as an unknown user; a sign-in by password, single sign-on or linking with "this account may not
  sign in here", audited by user id as `role_conflict`. The package-level `acl.Assign` applies no rule: assign through
  `RoleSet.Assign`, as the kit does. With `directory`, a conflict the directory's groups create ends the person's
  sessions at the next refresh without a cleanup or the role-loss hook, their next session use is refused,
  `<name>-api admin recheck` applies the directory's answer to every conflicted person, and the import's directory
  pre-flight refuses a conflicted person (`directory_mismatch`).
- **The lock-out guard still counts recorded roles.** A person holding both roles of a pair, one of which holds
  `tenantkit_users:manage`, still counts as a manager, though they count as holding neither elsewhere and cannot sign
  in. Before disabling or demoting a manager, make sure another one can sign in.
- **`resource_types`**: `deny_as_not_found: true` hides the type's resources (a method names its type with the
  `resource` field option or `resource_type`; the `add-rpc` skill) from a caller who could hold grants on it: without
  `grant_only`, anyone holding a role; with it, a holder of a holder role. Such a caller holding no grant on the
  resource, or naming one that does not exist, gets `not_found` with the fixed message "not found", the same bytes
  either way, and a list that shows them nothing succeeds empty. A grant holder whose role lacks the permission, and a
  caller who could hold no grant (`admin` above), still get `permission_denied`, lists included. `tenantkit check`
  refuses a role that is not grant-only holding a permission a method of such a type uses: only a grant may give it.
- **`acl: {one_role_per_resource: true}`** in `tenantkit.yaml` (default off) lets a user hold one role per resource:
  the kit's migration stream `kit_one_role_per_resource` adds a unique index on grants, and a second role on the same
  resource is `acl.ErrOneRolePerResource` (audit outcome `exists`); granting the same role again is not an error. The
  index cannot be built while someone already holds two roles on one resource, and turning the option off keeps it.

## The pre-change hook

`api/internal/hooks/prechange.go` is yours, written once (by `tenantkit upgrade` too, when it is absent) with a body
that allows every change. `PreChange(ctx, tx, c acl.Change)` sees a change to someone's access before it is made, for
the tenant's own rules, such as "every item keeps an editor". `c.Op` is `acl.OpDisable`, `acl.OpAssign`,
`acl.OpRevoke`, `acl.OpGrant`, `acl.OpUngrant` or `acl.OpUnlink` (the user's last single sign-on or directory
identity); `c.UserID` is the person, `c.Role` the role (assign, revoke, grant, ungrant) and `c.ResourceType` and
`c.ResourceID` the resource (grant, ungrant). In one transaction, in this order:

1. The kit takes its lock and refuses an unknown user (a grant refuses one at step 3).
2. `PreChange` runs, before any write, so it sees the state before the change. Write through `tx` only.
3. The change is made; the kit's refusals that read inside the transaction (a grant-only role assigned, a grant to a
   non-holder) come here.
4. On a disable or a last-identity unlink, the person's sessions end and the role-loss hook runs
   (`api/internal/hooks/roleloss.go`, the `configure-identity` skill).
5. The lock-out guard refuses a change that leaves nobody able to manage users.

An error from any step, `PreChange`'s included, aborts the change and rolls back everything, the hooks' writes too.
The admin RPCs and the admin CLI run it. It does not run on enable, relink, an unlink that leaves another such
identity, or a role change a sign-in or the directory makes. Nor does it run when your code calls `acl.GrantTx`,
`acl.UngrantTx` or `RoleSet.Assign` itself: call `hooks.PreChange` first in that transaction, or make the change
through a `useradmin.Admin` built with `useradmin.WithPreChangeHook(hooks.PreChange)`.

`acl.ActiveHolders(ctx, tx, roles, resourceType, resourceID, role, now)` returns, sorted, the users who count as
holding a grant: enabled, without a conflict, holding a holder role when the role is grant-only and, for a user with a
single sign-on or directory identity, within 24 hours (`acl.DirectoryBound`) of their last successful directory
check, else their last sign-in, else the import. Two things to know:

- Inside `PreChange` it still sees the person being changed: leave out `c.UserID` when you ask who will remain.
- The 24-hour bound applies to every user with a single sign-on or directory identity, with or without `directory`.
  Without it nothing checks the directory, so such a user counts only within 24 hours of their last sign-in, and a
  rule built on `ActiveHolders` stops counting holders who have not signed in for a day. A local user has no bound.

## The user-created hook

`api/internal/hooks/usercreated.go` (v1.4.2) is yours too, written once with a body that does nothing.
`UserCreated(ctx, tx, u identity.CreatedUser)` runs once for each user the kit creates, last, inside the creating
transaction, for the rows every user of yours needs, such as a profile. `u.ID` is the new user, `u.Username` their
folded username and `u.Roles` the roles they hold at creation, sorted: the `--role` values of the admin CLI's
`create`, the roles of the `CreateUser` RPC or of your own `identity.CreateUserTx`, or the roles a first sign-in's
groups give under `external_accounts: provision`. For a user made with `create-external` it runs at their first
sign-in through the provider or directory (v1.5.2), in that sign-in's transaction, with the roles their groups give;
an error there fails that sign-in, and the next one runs it again. Write through `tx` only; an error fails the
creation and rolls back everything, the user included. Assigning a role later does not call it. The generated
`main.go` installs it with `identity.SetUserCreatedHook(hooks.UserCreated)`, so your own `identity.CreateUserTx` runs
it too: move a row your code writes after `CreateUserTx` into the hook, or it is written twice.

For example, a profile for every `parent`:

```go
func UserCreated(ctx context.Context, tx *sql.Tx, u identity.CreatedUser) error {
	if !slices.Contains(u.Roles, "parent") {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO profiles (user_id) VALUES ($1)`, u.ID)
	return err
}
```

## Steps

1. **A new permission** starts in the contract: name it on the method (the `add-rpc` skill), then run
   `go tool tenantkit gen` for its constants.

2. **Edit `api/acl/roles.yaml`:** add the permission to the roles that need it, add or remove roles, or add a scope
   for tokens. A token scope should be coarse (`items.read`, not one per method).

3. **The edge manifest.** If `platform-tenant.yml` has a top-level `roles:` list (tenants with `sso` or `ldap`), keep it
   equal to the roles in `roles.yaml` but the grant-only ones: the platform creates one directory group `<name>-<role>`
   per entry, and a person outside every role group is refused. `go tool tenantkit check` prints a notice naming a
   missing role and fails on a grant-only one.

4. **Test** the change through the chain in `api/internal/service/service_test.go`: a person holding the role can
   call, a person without it gets `permission_denied` (the `add-rpc` skill shows the helpers).

5. **People.** With `local`, an operator assigns the role on the running service with
   `<name>-api admin assign <username> <role>` (and `admin revoke` to take it away). With `sso` or `ldap`, the platform's
   owner puts the person in the group `<name>-<role>`; it takes effect at their next sign-in. A grant-only role is
   given on one resource with `<name>-api admin grant <username> <resource-type> <resource-id> <role>`, to a holder
   only.

## Check

```sh
go tool tenantkit check
go test -race ./...
scripts/platform-manifest-test.sh
```

All pass (the generated `TestServeRefusesWhenAHeldRoleIsRenamed` among them) and `tenantkit check` prints no notice about
roles. After a deploy, `<name>-api admin roles` on the running
service lists each role with the permissions in the file.

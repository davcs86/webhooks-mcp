---
# tenantkit: generated, do not edit
name: configure-identity
description: Choose and configure how people sign in to a tenant-kit tenant - local passwords, single sign-on through the edge platform's OpenID provider, the platform's LDAP directory, or several - including AUTH_MODE, role groups, external_accounts, linking, unlinking and relinking an account, role refresh from the directory with its role-loss hook and verbs, audit hashing, session lifetimes, a tenant page's own single sign-on step and the transaction-scoped identity calls, and what the platform must provide. Use when a tenant adds or changes sso, ldap or directory, AUTH_MODE, roles for directory users, who may get an account, how refused sign-ins are audited, how long sessions last, or an invitation that a person redeems through single sign-on.
---

# Configure identity

A tenant's `tenantkit.yaml` lists its identity sources in `identity`: `local` (passwords the API keeps), `sso` (the
edge platform's OpenID provider) and `ldap` (passwords the platform's LDAP directory keeps). The list decides what is compiled in; the run-time setting `AUTH_MODE` chooses among
it. Files whose first line says `tenantkit: generated, do not edit` belong to the kit; change only the files this skill
names.

## Choose the sources

| `identity` | `AUTH_MODE` values | Default | What people see |
|---|---|---|---|
| `[local]` | `local` | `local` | The password form |
| `[sso]` | `oidc` | `oidc` | The "Sign in with SSO" button only; no password change, user creation or password reset |
| `[local, sso]` | `local`, `oidc`, `both` | `both` | Both; `both` also offers linking on `/account` |
| `[ldap]` | `local` | `local` | The password form, proved by the directory; no password change, user creation or password reset |
| `[local, ldap]` | `local` | `local` | The password form: the local password first, then the directory's |

`AUTH_MODE` `local` means password sign-in, whichever password sources are compiled in; with `ldap` and `sso` the
modes are those of `[local, sso]`.

To add `sso` to an existing tenant: add it to `identity` in `tenantkit.yaml`, run `go tool tenantkit upgrade`, then merge
the manifest entries `go tool tenantkit check` names into `platform-tenant.yml` (it is yours and never rewritten). With both
sources, the manifest declares the setting `auth_mode` and passes it to both services as `AUTH_MODE`.

## Steps

1. Choose the sources (the table above) and, with `sso` or `ldap`, who gets an account (`external_accounts`, below),
   and write them in `tenantkit.yaml`. Ask the owner when they have not said which.
2. Run `go tool tenantkit upgrade`: it rewrites the kit-owned files for the new sources.
3. Run `go tool tenantkit check` and merge the manifest entries it names into `platform-tenant.yml` (the `platform-manifest`
   skill): the `auth_mode` setting with both kinds, `ldap: true`, `roles:` and `groups: true`.
4. With `sso` or `ldap`, make every role a valid group name (Roles come from groups, below).
5. Tell the platform's owner what only they can do: put people in the groups `<name>` and `<name>-<role>`, and with
   `ldap` add the tenant's directory link in the platform's registry.

## Sign-in through the directory (`ldap`)

The API proves a password by binding to the directory as the person, on a connection of its own, after finding the
one entry `uid=<username>` under `ou=people` as the tenant's service account. The platform sets `LDAP_URL`,
`LDAP_BASE_DN`, `LDAP_BIND_DN`, `LDAP_BIND_PASSWORD` (a secret) and `LDAP_CA_FILE`; the API refuses to start, naming the
setting, when one breaks the transport rule:

- `LDAP_URL` is `ldaps://<host>[:<port>]`, and the directory's certificate is verified against `LDAP_CA_FILE`, host name
  included. Nothing turns verification off.
- `ldap://` is accepted only to `localhost`, `127.x.y.z` or `[::1]`, as written (tests). StartTLS is never used: the
  platform's directory refuses it.

The service account can read every person and every group in the directory, not only this tenant's (it changes
nothing); treat `LDAP_BIND_PASSWORD` accordingly; its own entry is never taken for a person. Membership in the
tenant's group is read before the person is bound as: someone outside it gets the wrong-password answer, right
password or not, and an account linked to them loses its roles (with nothing linked, nothing is written). An entry
without `memberOf` reads as outside the group: right for the platform's directory, whose service account sees
`memberOf`; on a directory that hides it, every sign-in is refused and linked accounts lose their roles. Wrong password, unknown username, a username held by
several entries and a person outside the tenant all get the same answer, never sooner than 500 ms after the attempt
began: the floor hides how long the directory took (an unknown name costs one bind fewer), not a directory slower than
that. A directory that cannot answer (down, a TLS failure, the service account refused, a failed read) is not "no
groups": sign-in is refused with "sign-in is unavailable", distinct from a wrong password, nothing is recorded or
cleared, existing sessions run to their expiry, and the API logs `sessionsvc: directory unavailable` with the kit's
reason and the kind of failure, never the directory's text. Failed attempts are limited per address and username as for
local passwords; an attempt leaves the count only when no password was checked for it (with `[local, ldap]` the local
one always is). Each refused sign-in is audited with the attempted username, its first 64 bytes escaped, so a password
typed into the username field is recorded; a throttled key is audited once per minute.

With `[local, ldap]` the local password is tried first. A directory person whose username a local user holds creates
nothing until an operator links them: `<tenant>-api admin link <username> --issuer ldap --subject <entryUUID>` (the
directory's issuer is `ldap`, the subject the person's `entryUUID`).

`platform-tenant.yml` sets the top-level `ldap: true` and nothing else for the directory: the platform gives the service
keyed `api` its account and sets the five `LDAP_*` settings itself (the CA at `/etc/ssl/ldap-ca.pem`), and refuses a
manifest that sets one or mounts that file. After adding `ldap` to an existing tenant, `go tool tenantkit check` fails
until `ldap: true` is merged into `platform-tenant.yml`. The platform's owner adds the tenant's directory link in the
platform's registry.

## Roles come from groups

With `sso` or `ldap`, a person's roles are the provider's groups named `<tenant>-<role>` for a role in `api/acl/roles.yaml`;
every other group is ignored. So:

1. Every role must be a valid group name: `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, at most 32 characters (no `_` or `.`).
   `go tool tenantkit check` fails and names the role otherwise. Rename it in `roles.yaml` (and in the contracts'
   permissions only if they named it). A grant-only role is exempt: no group gives it (the `add-role-or-permission`
   skill).
2. `platform-tenant.yml` lists every role but the grant-only ones under `roles` and, with `sso`, sets `groups: true` on
   each `oidc` client; the platform then creates the groups and releases the `groups` claim. `tenantkit check` prints
   a notice naming a missing one. If the tenant's `.agents/tenantkit.md` says the vendored schema lacks the keys, add
   them by hand once the platform has them.
3. An operator puts people in the groups in the platform's directory, and also in the group named after the tenant:
   the provider admits nobody to the tenant without it, and with `ldap` the kit counts no role group without it.

Groups are read at each sign-in (with `ldap`, by the service account from the person's `memberOf`). Without
`directory` (below), sessions are never refreshed from the directory or the provider, so no API call reaches either.
After a change, every session and personal access token of that person keeps the roles of their last sign-in until
they try to sign in again, or until they are disabled in the tenant; nothing syncs in the background. A person removed
from the directory keeps working sessions and tokens until then. A sign-in whose groups give no role here is refused, and it clears the roles
recorded before. A sign-in or MCP token that carries no `groups` at all is refused and changes nothing: the
provider must release the claim (`groups: true` on the client). Disabling a user in the tenant refuses their sign-in whatever their groups.

## Who gets an account

`external_accounts` in `tenantkit.yaml` (`provision`, the default, or `existing`) governs every external source, web
sign-in and MCP alike:

- `provision`: a person with no account gets one at first sign-in only if they hold at least one role group;
  otherwise the sign-in is refused and nothing is written. The username is the provider's `preferred_username`,
  lowercased (with `ldap`, the entry's `uid`); it must match the local username pattern. The platform's provider sends no username to MCP, so MCP
  never creates an account there: the person signs in once through the web app, or an operator runs
  `admin create-external`. A provider that puts `preferred_username` in the access token provisions on first MCP use.
- `existing`: only someone an operator created (`<tenant>-api admin create-external <username> --issuer <url>
  --subject <subject>`) or linked (`admin link`) may sign in.

A first sign-in whose username a local user already holds creates nothing. Under `AUTH_MODE=both` the login page
asks the person to sign in with their password and link single sign-on on `/account`; under `oidc` it asks them to
have an administrator run `admin link`. Linking on `/account` asks the provider for a fresh sign-in
(`prompt=login`, `max_age=1`) and attaches it to the signed-in user. From then on that user's roles come from the
groups only.

## Lock-out

The guard that refuses leaving nobody able to manage users counts a directory user as a manager when the groups of
their last sign-in gave a role with `tenantkit_users:manage`. A sign-in is never refused for it: a manager who loses the
group stops counting at their next sign-in. Where nobody signs in with a local password (no `local` source, or
`AUTH_MODE=oidc`), a local user's assigned roles count for nothing, and `admin create` and `admin reset-password` are
refused. Recover by putting someone in the managing role's group, or with `admin enable` for a disabled manager. The
guard counts recorded roles: someone holding both roles of an `exclusive` pair still counts as a manager, though they
cannot sign in.

## Role refresh from the directory (`directory`)

`directory: {ldap: true}` in `tenantkit.yaml` has the API re-read each directory user's roles from the platform's LDAP
directory, so removing someone there reaches their sessions within minutes. It needs `sso` or `ldap` among `identity`
and is refused with the `mcp` part in this kit version. The API reads the same `LDAP_*` settings as the `ldap` source,
in every `AUTH_MODE`, and refuses to start without them; `platform-tenant.yml` sets `ldap: true` (`go tool tenantkit
check` names it).

- **Who is who.** A person is resolved by the stored `entryUUID`; when that finds nothing, by `sso-sub` (the platform's
  copy of their OpenID subject) for single sign-on; then by the directory user id recorded at their last sign-in or
  resolution. Never by the app's username. An `ldap` identity's subject is its `entryUUID`. An entry found under a new
  `entryUUID` (people recreated in a rebuilt directory) is stored and checked like any other.
- **When.** On each session use (an answer stands for 2 minutes, never capped) and in the kit task
  `tenantkit-directory`, a pass over every enabled directory user every 5 minutes. A person out of `sso_people`, out of
  the group named after the tenant or in no role group loses every role; a once-resolved entry that is gone loses them
  only when the sanity probe (the tenant's group exists and has a member, and the service account reads its own entry)
  passes in the same pass. Any change to a person's roles ends their sessions; their access tokens read the new roles
  at once.
- **The cap.** A pass that would revoke more than max(2, 10% of the enabled directory users) revokes no one and is held
  (logged with counts). The owner reviews and applies it with `<name>-api admin held-pass list` and
  `<name>-api admin held-pass apply`, which re-checks each held person and applies only the losses still confirmed.
- **The 24-hour bound.** While a person has no successful check (the directory cannot answer, they were never
  resolved, or a held pass holds them), their last roles stand for 24 hours counted from their last successful
  directory check, or else their last sign-in or the import; then their sessions end and they sign in again. An
  ambiguous, failing or cancelled lookup decides nothing.
- **Logs** carry counts and user ids only where the kit already logs them, never a username, subject, `sso-sub`,
  `entryUUID` or key.

Limits to know:

- LLDAP's `isVisible: false` does not hide `sso-sub` over LDAP: the read-only service account reads it (the kit relies
  on that), and so does anyone holding that account's password.
- The 24-hour bound counts from the last successful directory check, not from the last sign-in: a person checked an
  hour before the directory went down keeps their roles for 23 more hours.
- A person outside `sso_people` who signs in with their directory password (the `ldap` source) is admitted at sign-in
  as before, but loses their roles at the next check, which requires `sso_people`: put every person of an LDAP tenant
  with `directory` in `sso_people`.

## The role-loss hook and its delayed cleanup

`api/internal/hooks/roleloss.go` is yours, written once with a body that does nothing: `RoleLoss(ctx, tx, userID,
oldRoles, newRoles)` deletes or changes the tenant's own data a person must not keep once they lose a role, through
`tx` only, safe to run twice. The kit calls it:

- **a day after a loss the directory found** (with `directory`), once a fresh check with a passing probe still
  confirms it; a role held again by then cancels it, and an unreachable directory postpones it. Its error cannot undo
  the loss (roles and sessions changed when the loss was found): it is logged and retried, and after three failed runs
  the record is held. More cleanups due within 24 hours than the cap holds them all. A held record runs only when the
  owner applies it. The kit task `tenantkit-cleanup` runs the due ones every minute;
- **at once, on disable and on unlinking a user's last single sign-on or directory identity,** in the same
  transaction, after the pre-change hook (`api/internal/hooks/prechange.go`, the `add-role-or-permission` skill), with
  every role the user held (and a pending record's) as `oldRoles` and none as `newRoles`; an error from either hook
  aborts the change. A pending record is then dropped.

The verbs, in the running API container:

| Command | What it does |
|---|---|
| `<name>-api admin pending-cleanup list --ids` | Counts the pending cleanups (with `--ids`, one user id per line, for the host terminal only) |
| `<name>-api admin pending-cleanup apply <username>` | Runs one now, after a fresh check (`--all` for every one) |
| `<name>-api admin pending-cleanup cancel <username>` | Drops one without running it (`--all` for every one) |
| `<name>-api admin pending-cleanup suspend` | Stops the runner, across restarts, until `admin pending-cleanup resume` |

## Unlink and relink

An administrator removes a person's single sign-on or directory identity, or points it at a new subject, on the users
screen (with `ui` and the user screens on: "Unlink single sign-on for {user}", which asks first, and "Change single
sign-on for {user}", a form in a sheet) or with the CLI:

- `<name>-api admin unlink <username> --issuer <issuer>` removes the user's identity from that issuer (the provider's
  URL as the service is configured with it, or `ldap` for the directory; with `directory`, `--issuer` defaults to the
  service's single sign-on issuer, or `ldap` without `sso`) and ends the user's sessions. The users screen unlinks the
  identity from the UI's `OIDC_ISSUER`. Removing their last single sign-on or directory identity also
  clears their roles and runs the pre-change and role-loss hooks in the same transaction; leaving another, or removing
  nothing, keeps their roles. It is refused, like disable, when nobody would be left able to manage users. With
  `admin_cli: {unlink: false}` in `tenantkit.yaml`, `<name>-api admin unlink` refuses and changes nothing, for a
  tenant that unlinks people only through its own path, which also removes what it keeps for them; `admin relink`
  and the `UnlinkIdentity` RPC, which the users screen uses, are unchanged.
- `<name>-api admin relink <username> --issuer <issuer> --subject <subject>` replaces the identity from that issuer
  with the new subject in one change, keeping the roles and the last-check time and running no hook. The new
  identity has no recorded directory ids, so the next check resolves the person afresh by the new `sso-sub` (for the
  platform's runbook: create the new person in the directory, deploy, relink with the new `sso-sub`, then remove the
  old person).

## Where the directory's verbs run

`admin recheck` (every directory user past the 24-hour bound, checked and applied, no cap; it exits non-zero when the
directory cannot answer or the probe fails), `admin held-pass list` and `admin held-pass apply`, the pending-cleanup
verbs above and the `admin enable` of a directory user (resolved first; it must hold a role) need the directory. A
process without its settings, such as a network-less admin service, refuses them and names where to run them: inside
the running API container, with docker compose exec into the service `<name>-api`, as `<name>-api admin recheck`.
Every other verb runs anywhere.

## Audit hashing

Each refused password sign-in is audited with the username tried. `audit: {usernames: hashed}` in `tenantkit.yaml` writes
`username_hmac` instead, the lowercase hex HMAC-SHA256 of the folded username (first 64 bytes), keyed by `AUDIT_KEY`,
and no username in any form. It needs a password source (`local` or `ldap`). The manifest declares the generated
secret `audit_key` and passes `AUDIT_KEY: "${secret.audit_key}"` to the API (`go tool tenantkit check` names both);
serve refuses to start without it or with one shorter than 32 characters. The kit's smoke and end-to-end scripts give
the API a throwaway key of their own.

## Sessions

`sessions` in `tenantkit.yaml` sets how long a session lasts; left out, 12 hours and fixed, as before:

```yaml
sessions: {ttl: 720h, sliding: true, touch_interval: 1h, roles: {admin: {ttl: 12h, sliding: false}}}
```

- `ttl` (default `12h`), `sliding` (default `false`) and `touch_interval` (default `1h`) are every role's policy, and
  `roles` overrides them per role, a field left out taking the top level's. Each duration is positive whole seconds,
  a sliding policy's touch interval is shorter than its lifetime, and `go tool tenantkit check` refuses a role
  `api/acl/roles.yaml` does not define.
- A session follows the shortest policy among its person's roles (a role `roles` does not name has the top level's),
  read at sign-in and at each use. A grant-only role never sets one: nobody holds it but by a grant.
- A fixed session ends its lifetime after sign-in. A sliding one moves its expiry to a full lifetime from now on a use
  once less than its lifetime minus its touch interval remains, so it is written at most once per touch interval; a
  failed write keeps the old expiry and is logged. `WhoAmI` answers `expires_at` and `sliding`, and the UI server
  re-sets its cookie to a sliding session's new expiry, so the cookie follows the slide; a fixed session's cookie is
  set once, at sign-in.
- Each session has an id, a device label the UI server names from the browser ("Firefox on Linux", never the browser's
  own text), and its creation and last-use times (kit migration 0006 keeps existing sessions). A signed-in person
  lists their own with `ListSessions` and ends one, the calling one included, with `RevokeSession`, in the kit's
  `SessionService`; another person's id answers `not_found`, as an unknown one does. The kit draws no screen for
  them: an account section of your own can (the `add-screen` skill).

## A tenant page's own single sign-on step

With `sso` and `ui`, a page of yours can have a person prove who they are at the provider without signing them in,
for example to redeem an invitation:

1. A server route of the page calls `oidc.start(event, { tenant: 'invite' }, returnTo)`, `oidc` being `server().oidc`
   (`ui/src/lib/server/api.ts`), and redirects to the URL it returns. The name is 1 to 32 of `a-z`, `0-9` and `-`,
   starting with a letter; `returnTo` is required, a same-origin path outside `/auth/`; otherwise it returns null. The
   provider is asked for a fresh sign-in, as for linking: an ID token whose `auth_time` is missing, or more than 30 s
   before the flow started, is refused back to `returnTo` with `sso=failed`, so a provider session left open cannot
   redeem without signing in again. In end-to-end tests, `atProvider({ ...ssoPerson(), authTimeAgo: 120 })` (the
   stub provider, `ui/e2e/env.ts`) signs that person in 120 s earlier.
2. The kit's `/auth/callback` creates no session and asks the API nothing: it seals the provider's `iss`, `sub`,
   `preferred_username`, `groups` and `auth_time` into a cookie for that path only, for 300 s, and sends the person
   back there. A refusal comes back to `returnTo` with `sso=<reason>`.
3. On that page, `oidc.claims(event, 'invite')` clears the cookie and returns the claims, or null when they are
   absent, expired, tampered with, another purpose's or another path's, or already opened.
4. The page hands them, with what it redeems, to a service-only RPC of yours, which decides.

Make the page reachable without a session with `ui.public_paths` (for example `/invite/*`; the `add-screen` skill),
or the kit sends an anonymous visitor to `/login`.

**"Once" is one UI process's memory.** The process that opens a value remembers it and opens it no more, but after
a restart of the UI, or on another UI process, a value someone kept opens again within its 300 s. The claims prove who
signed in at the provider, not what that person may do. The replay guard is your RPC: it spends what the page redeems
(the invitation's token) atomically, in the transaction that links and admits the person, so a second redemption
finds it spent and changes nothing.

Each call below writes only inside the caller's `tx`, so the RPC can spend the invitation, `identity.Link` the claims'
identity to the user it names, admit them and start their session in one transaction, and any refusal or later
failure leaves nothing behind, the invitation still usable:

- `(*useradmin.Admin).AdmitTx(ctx, tx, res, groupPrefix)`: the admission a sign-in through the provider makes, with
  the roles of the groups `<groupPrefix><role>`, `roles.yaml`'s rules and the sign-in record filled in. It never
  creates a user: an identity linked to nobody is `identity.ErrNotLinked`. It writes no audit line: run it in
  `Guarded`, or audit the redemption yourself.
- `identity.AdmitTx(ctx, tx, a)`: the same decision with every field yours to fill. Unlike `identity.Admit`, it does
  not retry a lost race to a first use: `identity.ErrLinkRequired` or `identity.ErrIdentityTaken` then leaves the
  transaction unusable on PostgreSQL, so run the whole transaction again in a new one.
- `session.Manager.CreateTx(ctx, tx, userID, source, meta)`: the session, with the lifetime of the roles written
  earlier in the same transaction.
- `identity.CreateUserTx(ctx, tx, username, roles...)`: a user with no identity, password or session, the roles
  assigned. It applies no `grant_only` or `exclusive` rule: call `RoleSet.CheckRoles` on the roles first.
- `local.SetPasswordTx(ctx, tx, userID, password, keepSession)`: sets the password and ends the person's access tokens
  and every session but `keepSession`; it hashes inside the transaction.
- `(*useradmin.Admin).Guarded(ctx, actor, action, target, change)`: runs `change` in one transaction behind the
  lock-out guard and writes one audit line for it. Inside it, `UnlinkTx`, `SetDisabledTx` and `RelinkTx` are
  `Unlink`, `SetDisabled` and `Relink` with the hooks they run, without a guard or audit line of their own.

## MCP

With `mcp` and `sso`, MCP clients use OAuth access tokens from the provider (`MCP_OAUTH_ISSUER`,
`MCP_OAUTH_RESOURCE`, the manifest's `mcp` client). A token must carry the tenant's scope and `groups`; the API's
protected-resource metadata lists both, so a client that reads it asks for them. Personal access tokens are accepted
beside them only with `MCP_ACCEPT_ACCESS_TOKENS=true`. `OIDC_ISSUER` and `MCP_OAUTH_ISSUER` must name the same issuer.
A person with no account gets 403 telling them to sign in once through the web app or ask an operator.

## Check

```sh
go tool tenantkit check
go test ./...
cd ui && pnpm check && pnpm test:e2e
```

`pnpm test:e2e` starts a stub provider (`ui/e2e/stub-issuer.ts`) and signs in through it; with `ldap`, `scripts/ui-e2e.sh`
starts a throwaway directory from the platform's image (`scripts/directory.sh`, Docker), signs people in through it,
then stops it to check the "sign-in is unavailable" answer; with `directory` it puts every person the tests sign in as
in that directory, as the platform keeps them. With `sso` and the user screens, `admin.spec.ts` unlinks and relinks
people with and without JavaScript.

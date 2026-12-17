---
# tenantkit: generated, do not edit
name: release
description: What merging a tenant-kit tenant's change to main publishes, and how the edge platform picks it up - images pushed by commit with their digests, the platform's pin bump and deploy, and what to hand the platform's owner. Use when a tenant change is ready to ship, or someone asks how a merged change reaches the running service.
---

# Release a tenant change

Merging to `main` deploys nothing. The tenant's CI builds and tests its images; on `main` it also pushes them. The
edge platform runs a tenant only at image digests pinned in the platform's own repository, so a release reaches
the running service when the platform's pin moves to the new digest and the platform deploys.

## What merging publishes

The `image` job of `.github/workflows/ci.yml` (kit-owned) runs after the contracts, API and UI jobs pass. It builds
`api/Dockerfile` (and `ui/` with the `ui` part) labelled with the commit, runs `scripts/smoke.sh` (and
`scripts/ui-smoke.sh`) against them hardened as the platform runs them, and on a push to `main` pushes
`<registry>/<name>-api:<commit>` (and `<registry>/<name>-ui:<commit>`), `<registry>` being `image.registry` in
`tenantkit.yaml` (an image listed under `image.repositories` goes to that repository instead). Once every image is
pushed by commit, and only if the commit is still `main`'s head, it also moves each image's `:main` to the same digest;
a re-run of an older commit leaves `:main` alone and says so in the summary. Each pushed digest is printed in the run's
summary. Nothing else is published: no other tag, no release.

The last job, `CI Gate` (v1.4.2), needs every other job of `ci.yml` and passes only when each of them succeeded (a
skipped one fails it). It is the one status check `main`'s ruleset requires, from GitHub Actions: its name stays the
same whatever jobs your configuration renders. Your own CI jobs (a contract test, an import smoke) go in
`.github/workflows/tenant.yml`, a reusable workflow of yours that `ci.yml` calls with `contents: read` and no secret, so
the gate covers them too; move a workflow file of your own there, or call it from there
(`uses: ./.github/workflows/<file>.yml`, itself `on: workflow_call`). A workflow file that `tenant.yml` does not call
is not part of the gate. `go tool tenantkit check` refuses a `tenant.yml` that is missing or not `on: workflow_call`.

## Steps

1. **Before merging,** run the core of what CI runs, so `main` stays releasable:

   ```sh
   go tool tenantkit check
   go test -race ./...
   scripts/platform-manifest-test.sh
   ```

   and, with `ui`, `cd ui && pnpm check && pnpm test:e2e`.

2. **Say what the platform must do** in the pull request: whether the image content changed (sources, Dockerfiles,
   dependencies, the kit version) and whether `platform-tenant.yml` changed. A changed manifest, a new owner secret or a
   new route needs the platform's owner, not only a new digest (the `platform-manifest` skill).

3. **Merge.** Then open the CI run of the merge commit on `main` and read the digests from its summary.

4. **The platform picks it up.** For a tenant the platform has registered with its source repository and image
   repositories, the platform's bump workflow opens a pull request moving each pin to the newest digest; its owner
   merges it and deploys. Before the first release, the owner registers the tenant: copies `platform-tenant.yml`, adds the
   registry entry and the first pins. A bad release is rolled back on the platform by reverting that bump, never by
   pushing over a digest.

5. **Moving to a newer kit** is its own pull request: `go get github.com/davcs86/homelab-tenant-kit/go@<version>`, then
   `go tool tenantkit upgrade`, which changes `kit:` in `tenantkit.yaml`, `go.mod`, the kit packages in `ui/package.json`
   and only kit-owned files. It then ships like any other change.
   A kit version is released once its tags exist. A kit release that stopped partway can already have pushed the
   codegen image and published the npm packages without tagging: the Go module version then does not resolve. Do not
   work around it; the kit's release run, re-run on the same commit, skips what exists and finishes.

## Check

```sh
go tool tenantkit check
scripts/platform-manifest-test.sh
```

Both pass before merging. After it, the merge commit's CI run on `main` is green and its summary lists one digest
per image; once the platform has deployed, the running service reports healthy on the platform's status page for
the tenant.

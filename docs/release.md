# Release — from a merge here to a running edge

Merging to `main` deploys **nothing**. The tenant kit's CI (`.github/workflows/ci.yml`, kit-owned) checks the
contracts and the API, builds and smoke-tests the image, pushes `ghcr.io/davcs86/webhooks-mcp:<sha>`, moves the tag
`main` to it when the commit is still `main`'s head, and prints `ghcr.io/davcs86/webhooks-mcp@sha256:…` in the
`image` job's summary. The edge keeps running the digest pinned in
the owner's private config repo until that pin is changed.

A change is live only after a second PR, in that config repo, that pins the new digest:

1. The platform's `bump-tenants` workflow opens it: daily, or at once with **Actions → bump-tenants → Run
   workflow** there, `tenant` set to `webhooks-mcp`. It keeps one branch (`bump/webhooks-mcp`) and one open PR,
   updated to the newest digest, and carries this repo's `platform-tenant.yml` as it was at the image's commit (the
   edge's manifest for this app; a commit without the file is not bumped).
2. Only if it has not: replace the digest of `webhooks_mcp_image` in
   `inventory/group_vars/all/tenant-versions.yml` and update its row in `docs/tenant-versions.md` (same PR), using
   the digest from the `image` job of the `main` run here.
3. After that PR merges, the owner runs **Actions → deploy** (`tailnet`) there. Stored events survive: the
   data volume is kept.

Every merge to `main` publishes a new digest, so the bump PR also appears after a docs-, test- or CI-only
merge; that one changes nothing on the edge and can wait for the next real change.

## `release/legacy`

Since the kit rewrite merged to `main`, a fix to the legacy (Python) image goes on the branch `release/legacy`, created
from `main`'s head before that merge; its own `.github/workflows/ci.yml`, the Python one, runs there. CI pushes `ghcr.io/davcs86/webhooks-mcp:<sha>` from it and prints the digest in
the `image` job's summary, but never moves `:main`, which stays with `main`'s builds. So the daily bump does not pick
a legacy build: pin it explicitly in the config repo with **Actions → bump-tenants → Run workflow**, `tenant` set to
`webhooks-mcp` and `digests` set to `<image key>=sha256:<digest>`, where the image key is the one the registry gives
webhooks-mcp's image (`app` today) and the digest is the one from that `release/legacy` run. The bump carries
`platform-tenant.yml` as it was at that commit. The owner then deploys as above.

GHCR creates the package private on first push. The repo owner must set it to public once, because the edge
pulls it without a credential (contract C7, `docs/contracts.md`).

The Go and base images, the actions and the codegen image are pinned by the kit in its own files (`api/Dockerfile`,
`.github/workflows/ci.yml`); they move with the kit version in `tenantkit.yaml` and `go.mod`, through
`go tool tenantkit upgrade`, in one PR, with the image check (`docker build -f api/Dockerfile .` +
`scripts/smoke.sh`).

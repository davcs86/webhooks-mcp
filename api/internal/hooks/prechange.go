package hooks

import (
	"context"
	"database/sql"

	"github.com/davcs86/homelab-tenant-kit/go/acl"
)

// PreChange is the pre-change hook (spec 2026-12-09 §6.9, G19): the place for the tenant's own checks on a change to
// a person's access, such as a rule that every resource keeps a holder (acl.ActiveHolders). The kit calls it first,
// inside the change's transaction tx and before writing anything, with what is about to change; it commits tx only when
// the hook and the change succeed. An error aborts the change and rolls back everything, the hook's writes included.
// Write through tx only.
//
// It runs before:
//   - acl.OpDisable: a user is disabled (then the role-loss hook runs, in the same transaction);
//   - acl.OpAssign and acl.OpRevoke: a role is assigned to or revoked from a user (c.Role);
//   - acl.OpGrant and acl.OpUngrant: a grant of c.Role on c.ResourceType's c.ResourceID is given or removed, from the
//     admin CLI's grant and ungrant or the tenant's own calls of the kit's user operations;
//   - acl.OpUnlink: a user's last single sign-on or directory identity is unlinked (then the role-loss hook runs).
//
// This default allows every change.
func PreChange(ctx context.Context, tx *sql.Tx, c acl.Change) error {
	return nil
}

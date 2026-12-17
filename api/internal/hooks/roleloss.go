// Package hooks holds webhooks-mcp's hooks into the kit's user operations. tenantkit writes this file once, when it is
// absent, and never again: it is the tenant's to change.
package hooks

import (
	"context"
	"database/sql"
)

// RoleLoss is the role-loss hook (spec 2026-12-09 §6.9, decision 26): the place to delete or change the tenant's own
// data that a person must not keep once they lose a role. The kit calls it inside tx, with the user's id and the role
// sets held before (oldRoles) and after (newRoles), and commits tx only when it returns nil. Write through tx only.
//
// It runs in two places:
//   - a day after the directory takes a role away, once a fresh check still confirms the loss; a role the person holds
//     again by then cancels it. This run cannot refuse the loss: the roles and sessions already changed when the loss
//     was found, an error is logged and the run tried again on the next pass, and after three failed runs the record
//     is held for the owner's command;
//   - when the user is disabled, or their last single sign-on or directory identity is unlinked, with every role the
//     user held as oldRoles and newRoles empty. Here an error aborts the disable or the unlink.
//
// Either run may repeat after a failure, so it must be safe to run twice. This default does nothing.
func RoleLoss(ctx context.Context, tx *sql.Tx, userID string, oldRoles, newRoles []string) error {
	return nil
}

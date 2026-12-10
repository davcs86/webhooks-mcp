// tenantkit: generated, do not edit

// Package migrations holds the tenant's migration stream: the NNNN_name.sql files beside this one.
package migrations

import (
	"context"
	"embed"
	"fmt"

	"github.com/davcs86/homelab-tenant-kit/go/acl"
	"github.com/davcs86/homelab-tenant-kit/go/migrate"
	"github.com/davcs86/homelab-tenant-kit/go/migrate/kit"
	"github.com/davcs86/homelab-tenant-kit/go/store"
)

//go:embed *.sql
var files embed.FS

// Run applies the kit's stream, then the tenant's, then makes the role tables equal to roles. It refuses, changing
// no role, when that would delete a role still held that roles.yaml does not list under retired_roles.
func Run(ctx context.Context, db *store.DB, roles acl.RoleSet) (err error) {
	kitStream, err := kit.Stream(db.Dialect())
	if err != nil {
		return err
	}
	tenant := migrate.Stream{Name: "tenant", FS: files, Dialect: db.Dialect()}
	if err := migrate.Run(ctx, db, kitStream, tenant); err != nil {
		return err
	}
	tx, err := db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = roles.CheckDeletions(ctx, tx); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if _, err = tx.ExecContext(ctx, roles.Migration(db.Dialect())); err != nil {
		return fmt.Errorf("migrations: apply roles.yaml: %w", err)
	}
	return tx.Commit()
}

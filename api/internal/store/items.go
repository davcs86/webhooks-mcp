// Package store holds the service's queries, written for SQLite.
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
)

// Item is one row of items.
type Item struct {
	ID    string
	Title string
}

// CreateItem adds an item with a random id.
func CreateItem(ctx context.Context, db *kitstore.DB, title string) (Item, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Item{}, err
	}
	it := Item{ID: hex.EncodeToString(b[:]), Title: title}
	if _, err := db.Writer().ExecContext(ctx, `INSERT INTO items (id, title, created_at) VALUES (?, ?, ?)`,
		it.ID, it.Title, time.Now().Unix()); err != nil {
		return Item{}, fmt.Errorf("store: create item: %w", err)
	}
	return it, nil
}

// ListItems returns every item.
func ListItems(ctx context.Context, db *kitstore.DB) ([]Item, error) {
	rows, err := db.Reader().QueryContext(ctx, `SELECT id, title FROM items ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("store: list items: %w", err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Title); err != nil {
			return nil, fmt.Errorf("store: list items: %w", err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list items: %w", err)
	}
	return out, nil
}

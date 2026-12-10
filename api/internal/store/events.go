// Package store holds webhooks-mcp's queries on events and minted_urls, written for SQLite.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	kitstore "github.com/davcs86/homelab-tenant-kit/go/store"
	"github.com/google/uuid"

	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// ErrInvalidName means a label does not form a valid event name.
var ErrInvalidName = errors.New("store: label does not form a valid event name")

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

const base32 = "abcdefghijklmnopqrstuvwxyz234567"

// Options are the caps and clock of one store; tests set their own.
type Options struct {
	MaxEventsPerName  int64
	MaxStoreBytes     int64
	EventTTL          time.Duration
	ListNamesLimit    int64
	MaxEventNameChars int
	MintedSuffixChars int
	Now               func() time.Time
}

// Defaults are the wm caps and the wall clock.
func Defaults() Options {
	return Options{
		MaxEventsPerName:  wm.MaxEventsPerName,
		MaxStoreBytes:     wm.MaxStoreBytes,
		EventTTL:          wm.EventTTL,
		ListNamesLimit:    wm.ListNamesLimit,
		MaxEventNameChars: wm.MaxEventNameChars,
		MintedSuffixChars: wm.MintedSuffixChars,
		Now:               time.Now,
	}
}

// Event is one stored event. Payload is the stored JSON text; nil when it was not read (Truncated tells why).
type Event struct {
	Seq          int64
	EventID      string
	EventName    string
	Payload      *string
	PayloadBytes int64
	ReceivedAt   string
	SourceIP     *string
	Truncated    bool // true only when a list left a payload over its inline limit unread
}

// Minted is a minted event name.
type Minted struct {
	EventName string
	Label     string
	ExpiresAt string
}

// NameCount is an event name and how many events it holds.
type NameCount struct {
	EventName string
	Count     int64
}

// Events is the event store. Every event write goes through the kit's one writer under mu.
type Events struct {
	db   *kitstore.DB
	opts Options
	mu   sync.Mutex
	// Sum over events of payload_bytes + RowOverheadBytes; changed only under mu, and only after commit.
	totalBytes int64
}

// Open returns the store over db, whose migrations have run, with the byte total read from the table.
func Open(ctx context.Context, db *kitstore.DB, opts Options) (*Events, error) {
	if err := requireWAL(ctx, db.Writer()); err != nil {
		return nil, err
	}
	total, err := sumBytes(ctx, db.Writer())
	if err != nil {
		return nil, err
	}
	return &Events{db: db, opts: opts, totalBytes: total}, nil
}

// requireWAL refuses a database not in WAL mode, as the legacy store did: waits and lists read while ingest writes. The
// kit asks for WAL, and SQLite keeps the old mode silently where WAL cannot be had (a filesystem without shared memory).
func requireWAL(ctx context.Context, q querier) error {
	var mode string
	if err := q.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return fmt.Errorf("store: read journal_mode: %w", err)
	}
	if mode != "wal" {
		return fmt.Errorf("store: journal_mode is %q; the store needs wal", mode)
	}
	return nil
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func sumBytes(ctx context.Context, q querier) (int64, error) {
	var total int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(payload_bytes), 0) + ? * COUNT(*) FROM events`, wm.RowOverheadBytes).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("store: sum bytes: %w", err)
	}
	return total, nil
}

// iso is the legacy isoformat(timespec="microseconds") in UTC: fixed width, so timestamps compare as text.
func iso(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000+00:00") }

// ValidName reports whether name is a valid event name.
func (e *Events) ValidName(name string) bool {
	return len(name) <= e.opts.MaxEventNameChars && namePattern.MatchString(name)
}

// Insert stores an event, or finds the one stored under the same name and idempotency key (dup true). The returned
// Event has no payload. A caller's cancellation never cuts an insert short.
func (e *Events) Insert(ctx context.Context, name, payload string, sourceIP, idemKey *string) (ev Event, dup bool, err error) {
	ctx = context.WithoutCancel(ctx)
	ev = Event{EventID: uuid.NewString(), EventName: name, PayloadBytes: int64(len(payload)),
		ReceivedAt: iso(e.opts.Now()), SourceIP: sourceIP}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return Event{}, false, fmt.Errorf("store: insert: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if idemKey != nil {
		found, err := scanMeta(tx.QueryRowContext(ctx, `SELECT seq, event_id, event_name, payload_bytes, received_at, source_ip
			FROM events WHERE event_name = ? AND idempotency_key = ?`, name, *idemKey))
		if err == nil {
			return found, true, tx.Commit()
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Event{}, false, fmt.Errorf("store: insert: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO events (event_id, event_name, payload, payload_bytes, received_at,
		source_ip, idempotency_key) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.EventID, name, payload, ev.PayloadBytes, ev.ReceivedAt, sourceIP, idemKey)
	if err != nil {
		return Event{}, false, fmt.Errorf("store: insert: %w", err)
	}
	if ev.Seq, err = res.LastInsertId(); err != nil {
		return Event{}, false, fmt.Errorf("store: insert: %w", err)
	}
	trimmed, err := e.trimName(ctx, tx, name)
	if err != nil {
		return Event{}, false, err
	}
	delta := ev.PayloadBytes + wm.RowOverheadBytes - trimmed
	evicted, err := evictOldest(ctx, tx, ev.Seq, e.totalBytes+delta-e.opts.MaxStoreBytes)
	if err != nil {
		return Event{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return Event{}, false, fmt.Errorf("store: insert: %w", err)
	}
	e.totalBytes += delta - evicted
	return ev, false, nil
}

// trimName deletes the oldest events of name beyond the per-name cap and returns the bytes they held.
func (e *Events) trimName(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT seq, payload_bytes FROM events WHERE event_name = ?
		ORDER BY seq DESC LIMIT -1 OFFSET ?`, name, e.opts.MaxEventsPerName)
	if err != nil {
		return 0, fmt.Errorf("store: trim: %w", err)
	}
	var freed, last int64
	for rows.Next() {
		var seq, size int64
		if err := rows.Scan(&seq, &size); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: trim: %w", err)
		}
		freed, last = freed+size+wm.RowOverheadBytes, max(last, seq)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("store: trim: %w", err)
	}
	if freed == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE event_name = ? AND seq <= ?`, name, last); err != nil {
		return 0, fmt.Errorf("store: trim: %w", err)
	}
	return freed, nil
}

// evictOldest deletes the oldest events before keepSeq until excess bytes are freed and returns the bytes freed.
func evictOldest(ctx context.Context, tx *sql.Tx, keepSeq, excess int64) (int64, error) {
	if excess <= 0 {
		return 0, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT seq, payload_bytes FROM events WHERE seq < ? ORDER BY seq`, keepSeq)
	if err != nil {
		return 0, fmt.Errorf("store: evict: %w", err)
	}
	var freed, last int64
	for freed < excess && rows.Next() {
		var seq, size int64
		if err := rows.Scan(&seq, &size); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: evict: %w", err)
		}
		freed, last = freed+size+wm.RowOverheadBytes, seq
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("store: evict: %w", err)
	}
	if freed == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE seq <= ?`, last); err != nil {
		return 0, fmt.Errorf("store: evict: %w", err)
	}
	return freed, nil
}

func scanMeta(row *sql.Row) (Event, error) {
	var ev Event
	err := row.Scan(&ev.Seq, &ev.EventID, &ev.EventName, &ev.PayloadBytes, &ev.ReceivedAt, &ev.SourceIP)
	return ev, err
}

// Get returns the event with id and its full payload, and whether it exists.
func (e *Events) Get(ctx context.Context, id string) (Event, bool, error) {
	var ev Event
	err := e.db.Reader().QueryRowContext(ctx, `SELECT seq, event_id, event_name, payload, payload_bytes, received_at,
		source_ip FROM events WHERE event_id = ?`, id).
		Scan(&ev.Seq, &ev.EventID, &ev.EventName, &ev.Payload, &ev.PayloadBytes, &ev.ReceivedAt, &ev.SourceIP)
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, fmt.Errorf("store: get: %w", err)
	}
	return ev, true, nil
}

// List returns at most limit events of name after the seq after, oldest first. A payload over inlineMax bytes is
// never read: it comes back nil with Truncated set.
func (e *Events) List(ctx context.Context, name string, after, limit, inlineMax int64) ([]Event, error) {
	rows, err := e.db.Reader().QueryContext(ctx, `SELECT seq, event_id, event_name,
		CASE WHEN payload_bytes <= ? THEN payload END, payload_bytes, received_at, source_ip
		FROM events WHERE event_name = ? AND seq > ? ORDER BY seq ASC LIMIT ?`, inlineMax, name, after, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list: %w", err)
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.Seq, &ev.EventID, &ev.EventName, &ev.Payload, &ev.PayloadBytes, &ev.ReceivedAt, &ev.SourceIP); err != nil {
			return nil, fmt.Errorf("store: list: %w", err)
		}
		// payload is NOT NULL, so SQL NULL comes only from the CASE.
		ev.Truncated = ev.Payload == nil
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list: %w", err)
	}
	return out, nil
}

// Names returns at most ListNamesLimit event names with their counts, by name, and whether more exist.
func (e *Events) Names(ctx context.Context) ([]NameCount, bool, error) {
	rows, err := e.db.Reader().QueryContext(ctx, `SELECT event_name, COUNT(*) FROM events GROUP BY event_name
		ORDER BY event_name LIMIT ?`, e.opts.ListNamesLimit+1)
	if err != nil {
		return nil, false, fmt.Errorf("store: names: %w", err)
	}
	defer rows.Close()
	out := []NameCount{}
	for rows.Next() {
		var n NameCount
		if err := rows.Scan(&n.EventName, &n.Count); err != nil {
			return nil, false, fmt.Errorf("store: names: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("store: names: %w", err)
	}
	if int64(len(out)) > e.opts.ListNamesLimit {
		return out[:e.opts.ListNamesLimit], true, nil
	}
	return out, false, nil
}

// Mint records the name minted.<label>-<random suffix>, active for EventTTL; ErrInvalidName when it is not valid.
func (e *Events) Mint(ctx context.Context, label string) (Minted, error) {
	suffix := make([]byte, e.opts.MintedSuffixChars)
	if _, err := rand.Read(suffix); err != nil {
		return Minted{}, fmt.Errorf("store: mint: %w", err)
	}
	for i, b := range suffix {
		suffix[i] = base32[b%32]
	}
	name := wm.MintedPrefix + label + "-" + string(suffix)
	if !e.ValidName(name) {
		return Minted{}, ErrInvalidName
	}
	now := e.opts.Now()
	m := Minted{EventName: name, Label: label, ExpiresAt: iso(now.Add(e.opts.EventTTL))}
	if _, err := e.db.Writer().ExecContext(ctx, `INSERT INTO minted_urls (event_name, label,
		created_at, expires_at) VALUES (?, ?, ?, ?)`, name, label, iso(now), m.ExpiresAt); err != nil {
		return Minted{}, fmt.Errorf("store: mint: %w", err)
	}
	return m, nil
}

// IsMintedActive reports whether name was minted and has not expired.
func (e *Events) IsMintedActive(ctx context.Context, name string) (bool, error) {
	var one int
	err := e.db.Reader().QueryRowContext(ctx, `SELECT 1 FROM minted_urls WHERE event_name = ? AND expires_at >= ?`,
		name, iso(e.opts.Now())).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: minted: %w", err)
	}
	return true, nil
}

// Sweep deletes events older than EventTTL and expired minted names, trims every name to the per-name cap, resyncs
// the byte total and returns freed pages to the filesystem.
func (e *Events) Sweep(ctx context.Context) (err error) {
	moment := e.opts.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: sweep: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	// The bulk form of trimName (WM-06): change the cap's meaning in both.
	for _, q := range []struct {
		sql string
		arg any
	}{
		{`DELETE FROM events WHERE received_at < ?`, iso(moment.Add(-e.opts.EventTTL))},
		{`DELETE FROM minted_urls WHERE expires_at < ?`, iso(moment)},
		{`DELETE FROM events WHERE seq IN (SELECT seq FROM (SELECT seq, ROW_NUMBER() OVER (PARTITION BY event_name
			ORDER BY seq DESC) AS rn FROM events) WHERE rn > ?)`, e.opts.MaxEventsPerName},
	} {
		if _, err = tx.ExecContext(ctx, q.sql, q.arg); err != nil {
			return fmt.Errorf("store: sweep: %w", err)
		}
	}
	total, err := sumBytes(ctx, tx)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("store: sweep: %w", err)
	}
	e.totalBytes = total
	if _, err := e.db.Writer().ExecContext(ctx, `PRAGMA incremental_vacuum`); err != nil {
		return fmt.Errorf("store: sweep: vacuum: %w", err)
	}
	return nil
}

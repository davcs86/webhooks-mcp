// Package legacy holds webhooks-mcp's one-time import from the database it replaces; serve runs it when IMPORT_FROM
// is set.
package legacy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/davcs86/homelab-tenant-kit/go/importer"

	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// knownSchemas are the sqlite_master hashes of testdata/legacy/schema-history.md; no other source is imported.
var knownSchemas = map[string]bool{
	"4e2830748efd6d71114439af52b52d505f20a5ddf8b572ae690519b928f02dc7": true,
}

// isoLayout is the store's timestamp: fixed width, so timestamps compare as text.
const isoLayout = "2006-01-02T15:04:05.000000+00:00"

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
	mintedPattern = regexp.MustCompile(fmt.Sprintf(`^%s(.+)-[a-z2-7]{%d}$`, regexp.QuoteMeta(wm.MintedPrefix), wm.MintedSuffixChars))
)

// table is one carried table: its columns in key order, and typed, true when STRICT takes a row unchanged.
type table struct {
	name, columns, typed, order string
	rules                       func(v []any) []string
}

var tables = []table{
	{
		name:    "events",
		columns: `seq, event_id, event_name, payload, payload_bytes, received_at, source_ip, idempotency_key`,
		typed: `typeof(event_id) = 'text' AND typeof(event_name) = 'text' AND typeof(payload) = 'text'
			AND typeof(payload_bytes) = 'integer' AND typeof(received_at) = 'text'
			AND typeof(source_ip) IN ('text', 'null') AND typeof(idempotency_key) IN ('text', 'null')`,
		order: "seq",
		rules: eventRules,
	},
	{
		name:    "minted_urls",
		columns: `event_name, label, created_at, expires_at`,
		typed: `typeof(event_name) = 'text' AND typeof(label) = 'text' AND typeof(created_at) = 'text'
			AND typeof(expires_at) = 'text'`,
		order: "event_name",
		rules: mintedRules,
	},
}

// New returns the importer serve and migrate --import run.
func New() importer.Source { return source{} }

type source struct{}

// Identify hashes sqlite_master as schema-history.md defines it and accepts only knownSchemas.
func (source) Identify(ctx context.Context, src *sql.DB) (importer.SourceID, error) {
	rows, err := src.QueryContext(ctx, `SELECT type, name, tbl_name, sql FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		return importer.SourceID{}, fmt.Errorf("legacy: identify: %w", err)
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var typ, name, tbl string
		var text sql.NullString
		if err := rows.Scan(&typ, &name, &tbl, &text); err != nil {
			return importer.SourceID{}, fmt.Errorf("legacy: identify: %w", err)
		}
		fmt.Fprintf(h, "%s\t%s\t%s\t%s\n", typ, name, tbl, collapse(text.String))
	}
	if err := rows.Err(); err != nil {
		return importer.SourceID{}, fmt.Errorf("legacy: identify: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !knownSchemas[sum] {
		return importer.SourceID{}, &importer.Refusal{Code: importer.CodeSourceUnknown}
	}
	return importer.SourceID{Kind: "sqlite_master_sha256", Value: sum}, nil
}

// collapse makes each whitespace run one space, as Python's re.sub(r"\s+", " ", s) (str.isspace adds 0x1c-0x1f).
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// PreFlight returns the source rows that the kit's STRICT tables or the service would not take, by seq or event_name.
func (source) PreFlight(ctx context.Context, src *sql.DB) ([]importer.Problem, error) {
	var problems []importer.Problem
	for _, t := range tables {
		err := each(ctx, src, t, func(typed bool, v []any) error {
			problems = append(problems, t.problems(typed, v)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return problems, nil
}

// problems returns one row's problems: only "type" when STRICT would refuse or convert it.
func (t table) problems(typed bool, v []any) []importer.Problem {
	id := fmt.Sprint(v[0])
	if b, ok := v[0].([]byte); ok {
		id = string(b)
	}
	if !typed {
		return []importer.Problem{{Code: "type", ID: id}}
	}
	var out []importer.Problem
	for _, code := range t.rules(v) {
		out = append(out, importer.Problem{Code: code, ID: id})
	}
	return out
}

func validName(name string) bool {
	return len(name) <= wm.MaxEventNameChars && namePattern.MatchString(name)
}

func validTime(s string) bool {
	t, err := time.Parse(isoLayout, s)
	return err == nil && t.Format(isoLayout) == s
}

func eventRules(v []any) []string {
	var codes []string
	payload := v[3].(string)
	if int64(len(payload)) != v[4].(int64) {
		codes = append(codes, "bytes")
	}
	if !validTime(v[5].(string)) {
		codes = append(codes, "time")
	}
	if !validName(v[2].(string)) {
		codes = append(codes, "name")
	}
	if !json.Valid([]byte(payload)) {
		codes = append(codes, "json")
	}
	return codes
}

func mintedRules(v []any) []string {
	var codes []string
	if !validTime(v[2].(string)) || !validTime(v[3].(string)) {
		codes = append(codes, "time")
	}
	name := v[0].(string)
	if m := mintedPattern.FindStringSubmatch(name); !validName(name) || m == nil || m[1] != v[1].(string) {
		codes = append(codes, "name")
	}
	return codes
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// each calls fn on t's rows in key order, one row in memory at a time; v is reused between rows.
func each(ctx context.Context, db querier, t table, fn func(typed bool, v []any) error) error {
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT %s, %s FROM %s ORDER BY %s`, t.typed, t.columns, t.name, t.order))
	if err != nil {
		return fmt.Errorf("legacy: read %s: %w", t.name, err)
	}
	defer rows.Close()
	var typed bool
	v := make([]any, strings.Count(t.columns, ",")+1)
	dest := []any{&typed}
	for i := range v {
		dest = append(dest, &v[i])
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return fmt.Errorf("legacy: read %s: %w", t.name, err)
		}
		if err := fn(typed, v); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("legacy: read %s: %w", t.name, err)
	}
	return nil
}

// Import copies events with their seq, then minted_urls, then the events sequence, each value as stored. A row STRICT
// would refuse or convert is left out, for Check to refuse by id.
func (source) Import(ctx context.Context, tx *sql.Tx, src *sql.DB) error {
	for _, t := range tables {
		if err := copyTable(ctx, tx, src, t); err != nil {
			return err
		}
	}
	seq, ok, err := sequence(ctx, src)
	if err != nil || !ok {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE sqlite_sequence SET seq = $1 WHERE name = 'events'`, seq)
	var n int64
	if err == nil {
		n, err = res.RowsAffected()
	}
	if err == nil && n == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO sqlite_sequence (name, seq) VALUES ('events', $1)`, seq)
	}
	if err != nil {
		return fmt.Errorf("legacy: import sqlite_sequence: %w", err)
	}
	return nil
}

func copyTable(ctx context.Context, tx *sql.Tx, src *sql.DB, t table) error {
	marks := make([]string, strings.Count(t.columns, ",")+1)
	for i := range marks {
		marks[i] = "$" + strconv.Itoa(i+1)
	}
	ins, err := tx.PrepareContext(ctx, fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, t.name, t.columns, strings.Join(marks, ", ")))
	if err != nil {
		return fmt.Errorf("legacy: import %s: %w", t.name, err)
	}
	defer ins.Close()
	return each(ctx, src, t, func(typed bool, v []any) error {
		if !typed {
			return nil
		}
		if _, err := ins.ExecContext(ctx, v...); err != nil {
			return fmt.Errorf("legacy: import %s: %w", t.name, err)
		}
		return nil
	})
}

// sequence returns the events row of db's sqlite_sequence, and whether there is one.
func sequence(ctx context.Context, db querier) (int64, bool, error) {
	var seq int64
	err := db.QueryRowContext(ctx, `SELECT seq FROM sqlite_sequence WHERE name = 'events'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("legacy: read sqlite_sequence: %w", err)
	}
	return seq, true, nil
}

// Check compares, in the import's transaction, what Import wrote with the source, and runs PreFlight's rules again:
// Run never calls PreFlight. Counts are the kit's rows; sqlite_sequence counts its events row.
func (source) Check(ctx context.Context, tx *sql.Tx, src *sql.DB) (importer.Counts, []importer.Problem, error) {
	counts := importer.Counts{}
	var problems []importer.Problem
	for _, t := range tables {
		count := `SELECT count(*) FROM ` + t.name
		var kitRows, srcRows int64
		if err := errors.Join(tx.QueryRowContext(ctx, count).Scan(&kitRows), src.QueryRowContext(ctx, count).Scan(&srcRows)); err != nil {
			return nil, nil, fmt.Errorf("legacy: check %s: %w", t.name, err)
		}
		counts[t.name] = kitRows
		if kitRows != srcRows {
			problems = append(problems, importer.Problem{Code: "count", ID: t.name})
		}
		srcSum, kitSum := sha256.New(), sha256.New()
		err := each(ctx, src, t, func(typed bool, v []any) error {
			writeRow(srcSum, v)
			problems = append(problems, t.problems(typed, v)...)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		err = each(ctx, tx, t, func(_ bool, v []any) error {
			writeRow(kitSum, v)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		if !bytes.Equal(srcSum.Sum(nil), kitSum.Sum(nil)) {
			problems = append(problems, importer.Problem{Code: "checksum", ID: t.name})
		}
	}
	kitSeq, kitHas, err := sequence(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	srcSeq, srcHas, err := sequence(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	counts["sqlite_sequence"] = 0
	if kitHas {
		counts["sqlite_sequence"] = 1
	}
	if kitHas != srcHas || kitSeq != srcSeq {
		problems = append(problems, importer.Problem{Code: "sequence", ID: "events"})
	}
	kit, err := eventTotals(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	old, err := eventTotals(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	if kit.min != old.min || kit.max != old.max {
		problems = append(problems, importer.Problem{Code: "seq_range", ID: "events"})
	}
	if kit.charged != old.charged || kit.charged != kit.measured || old.charged != old.measured {
		problems = append(problems, importer.Problem{Code: "byte_total", ID: "events"})
	}
	return counts, problems, nil
}

// writeRow writes each value with its type and length, so that no two different rows write the same bytes.
func writeRow(h hash.Hash, v []any) {
	for _, x := range v {
		var b []byte
		switch x := x.(type) {
		case nil:
			h.Write([]byte{'n'})
			continue
		case int64:
			h.Write([]byte{'i'})
			b = strconv.AppendInt(nil, x, 10)
		case float64:
			h.Write([]byte{'r'})
			b = binary.BigEndian.AppendUint64(nil, math.Float64bits(x))
		case string:
			h.Write([]byte{'t'})
			b = []byte(x)
		case []byte:
			h.Write([]byte{'b'})
			b = x
		default:
			fmt.Fprintf(h, "?%T", x)
		}
		h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(b))))
		h.Write(b)
	}
}

// totals are the events seq range and byte total, as the store charges it and as recomputed from the payloads.
type totals struct {
	min, max          sql.NullInt64
	charged, measured int64
}

func eventTotals(ctx context.Context, db querier) (totals, error) {
	var t totals
	err := db.QueryRowContext(ctx, `SELECT MIN(seq), MAX(seq), COALESCE(SUM(payload_bytes), 0) + $1 * COUNT(*),
		COALESCE(SUM(length(CAST(payload AS BLOB))), 0) + $1 * COUNT(*) FROM events`, wm.RowOverheadBytes).
		Scan(&t.min, &t.max, &t.charged, &t.measured)
	if err != nil {
		return t, fmt.Errorf("legacy: check events: %w", err)
	}
	return t, nil
}

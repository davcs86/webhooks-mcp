package legacy_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/davcs86/homelab-tenant-kit/go/store/sqlite"

	"github.com/davcs86/webhooks-mcp/api/internal/legacy"
	"github.com/davcs86/webhooks-mcp/api/internal/wm"
)

// importBudget is 75% of the container's 192 MiB, the share an import may take (plan Task 12, decision 19).
const importBudget = 144 << 20

// fillToBudget replaces the legacy copy's rows with synthetic ones charging close to wm.MaxStoreBytes, every eleventh
// payload of wm.MaxBodyBytes, and returns the number of events. The sequence is left above MAX(seq).
func fillToBudget(t testing.TB, dir string) int64 {
	t.Helper()
	ctx := context.Background()
	w, r, err := sqlite.Open(ctx, filepath.Join(dir, srcFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	tx, err := w.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM events; DELETE FROM minted_urls`); err != nil {
		t.Fatal(err)
	}
	pad := func(n int) string { return `{"p":"` + strings.Repeat("a", n-8) + `"}` }
	big, small := pad(wm.MaxBodyBytes), pad(200)
	base := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	const iso = "2006-01-02T15:04:05.000000+00:00"
	ins, err := tx.Prepare(`INSERT INTO events VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`)
	if err != nil {
		t.Fatal(err)
	}
	var charged, n int64
	for ; ; n++ {
		payload := small
		if n%11 == 0 {
			payload = big
		}
		if charged+int64(len(payload))+wm.RowOverheadBytes > wm.MaxStoreBytes {
			break
		}
		charged += int64(len(payload)) + wm.RowOverheadBytes
		var key any
		if n%7 == 0 {
			key = fmt.Sprintf("key-%d", n)
		}
		_, err := ins.Exec(n+1, fmt.Sprintf("00000000-0000-4000-8000-%012d", n), fmt.Sprintf("load.n%02d", n%50), payload,
			len(payload), base.Add(time.Duration(n)*time.Millisecond).Format(iso), "10.0.0.1", key)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range 1000 {
		suffix := []byte(fmt.Sprintf("%012d", i))
		for j, c := range suffix {
			suffix[j] = "abcdefghij"[c-'0']
		}
		at := base.Add(time.Duration(i) * time.Second)
		_, err := tx.Exec(`INSERT INTO minted_urls VALUES ($1, 'load', $2, $3)`, wm.MintedPrefix+"load-"+string(suffix),
			at.Format(iso), at.Add(wm.EventTTL).Format(iso))
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(`UPDATE sqlite_sequence SET seq = $1 WHERE name = 'events'`, n+5000); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Logf("fixture: %d events, %d bytes charged of %d", n, charged, wm.MaxStoreBytes)
	return n
}

// statusBytes reads a kB field of /proc/self/status.
func statusBytes(field string) (int64, error) {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, field+":"); ok {
			kb, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return kb << 10, err
		}
	}
	return 0, fmt.Errorf("no %s in /proc/self/status", field)
}

// TestImportOfMaxSizeFixtureUnder144MiB measures the process's resident set, which holds SQLite's own memory (outside
// the Go heap) as well as Go's, from before the kit database opens until the import's marker is written.
func TestImportOfMaxSizeFixtureUnder144MiB(t *testing.T) {
	if testing.Short() {
		t.Skip("generates a 1 GiB fixture; CI runs it without -short")
	}
	from := legacyCopy(t, fixture)
	events := fillToBudget(t, from)

	runtime.GC()
	debug.FreeOSMemory()
	start, err := statusBytes("VmRSS")
	if err != nil {
		t.Skipf("no resident set to measure: %v", err)
	}
	reset := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0) // resets VmHWM to the current RSS
	var mu sync.Mutex
	var sampled, goPeak int64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
		for {
			metrics.Read(s)
			rss, _ := statusBytes("VmRSS")
			mu.Lock()
			sampled, goPeak = max(sampled, rss), max(goPeak, int64(s[0].Value.Uint64()))
			mu.Unlock()
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	})
	began := time.Now()
	_, out, err := runImport(t, legacy.New(), from)
	took := time.Since(began)
	close(done)
	wg.Wait()
	peak := sampled
	if hwm, err := statusBytes("VmHWM"); reset == nil && err == nil {
		peak = max(peak, hwm)
	}
	t.Logf("import of %d events took %s; peak RSS %.1f MiB (%.1f MiB at the start; VmHWM reset: %v), Go runtime peak %.1f MiB",
		events, took.Round(time.Second), float64(peak)/(1<<20), float64(start)/(1<<20), reset == nil, float64(goPeak)/(1<<20))
	if err != nil {
		t.Fatalf("import: %v %v", err, out.Problems)
	}
	if out.Counts["events"] != events || out.Counts["minted_urls"] != 1000 {
		t.Errorf("counts %v, want %d events and 1000 minted_urls", out.Counts, events)
	}
	if peak >= importBudget {
		t.Errorf("peak RSS %d bytes, over the %d budget", peak, importBudget)
	}
}

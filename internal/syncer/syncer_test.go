package syncer

import (
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/parser"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
)

func TestMatchBasenameInclusionsAndExclusions(t *testing.T) {
	pat := "*access.log*, !*-control.access.log*, !*-internal.access.log*"
	cases := []struct {
		name string
		want bool
	}{
		{"access.log", true},
		{"access.log.1", true},
		{"access.log.2.gz", true},
		{"site-a.access.log", true},
		{"site-a.access.log.1.gz", true},
		{"svc-control.access.log", false},
		{"svc-control.access.log.1", false},
		{"svc-control.access.log.2.gz", false},
		{"api-internal.access.log", false},
		{"error.log", false},
		{"error.log.1.gz", false},
	}

	for _, tc := range cases {
		got, err := matchBasename(pat, tc.name)
		if err != nil {
			t.Fatalf("matchBasename(%q, %q) err: %v", pat, tc.name, err)
		}
		if got != tc.want {
			t.Errorf("matchBasename(%q, %q) = %v, want %v", pat, tc.name, got, tc.want)
		}
	}
}

func TestMatchesExcludePaths(t *testing.T) {
	rules := parseExcludePaths("/healthz, /control/, /metrics*")
	cases := []struct {
		reqPath string
		want    bool
	}{
		{"/healthz", true},
		{"/control/v1/system", true},
		{"/metrics", true},
		{"/metrics/prom", false},
		{"/index.html", false},
		{"/healthz-custom", false},
	}
	for _, tc := range cases {
		if got := matchesExcludePaths(rules, tc.reqPath); got != tc.want {
			t.Errorf("matchesExcludePaths(%q) = %v, want %v", tc.reqPath, got, tc.want)
		}
	}
}

func writeGzipFile(t *testing.T, p string, content string, mtime time.Time) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestLogrotateShiftProducesZeroDuplicatesAndSkipsShiftedArchive(t *testing.T) {
	dir := t.TempDir()
	logDir := filepath.Join(dir, "nginx")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		t.Fatal(err)
	}

	lineOld := "198.51.100.1 - - [08/Dec/2026:10:00:00 +0000] \"GET /old HTTP/1.1\" 200 100 \"-\" \"Mozilla/5.0\"\n"
	linePrev := "198.51.100.2 - - [09/Dec/2026:10:00:00 +0000] \"GET /prev HTTP/1.1\" 200 200 \"-\" \"Mozilla/5.0\"\n"
	lineCur1 := "198.51.100.3 - - [10/Dec/2026:10:00:00 +0000] \"GET /cur1 HTTP/1.1\" 200 300 \"-\" \"Mozilla/5.0\"\n"
	lineCur2 := "198.51.100.4 - - [10/Dec/2026:11:00:00 +0000] \"GET /cur2 HTTP/1.1\" 200 400 \"-\" \"Mozilla/5.0\"\n"
	lineNew := "198.51.100.5 - - [11/Dec/2026:01:00:00 +0000] \"GET /new HTTP/1.1\" 200 500 \"-\" \"Mozilla/5.0\"\n"

	gzMtime := time.Date(2026, 12, 8, 23, 59, 0, 0, time.UTC)
	writeGzipFile(t, filepath.Join(logDir, "access.log.2.gz"), lineOld, gzMtime)
	if err := os.WriteFile(filepath.Join(logDir, "access.log.1"), []byte(linePrev), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "access.log"), []byte(lineCur1), 0644); err != nil {
		t.Fatal(err)
	}

	st, err := storage.New(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	srv, err := st.CreateServer(storage.Server{
		Name:      "local-edge",
		Transport: storage.TransportLocal,
		Enabled:   true,
		Sources: []storage.LogSource{{
			Name:           "nginx",
			Path:           logDir,
			GlobPattern:    "access.log*",
			Format:         parser.FormatConfig{Engine: "auto"},
			ReadCompressed: true,
			Enabled:        true,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	mgr := New(context.Background(), st, nil)

	// 1. Initial sync ingests 3 rows
	runs1 := mgr.SyncAll(context.Background(), "manual")
	if len(runs1) != 1 || runs1[0].Status != "ok" || runs1[0].RowsInserted != 3 {
		t.Fatalf("initial sync = %+v (want 3 rows)", runs1)
	}

	// Focus sync immediately after SyncAll must be coalesced
	if !mgr.ShouldSkipFocusSync("") {
		t.Fatalf("expected ShouldSkipFocusSync to return true immediately after SyncAll")
	}

	// 2. Unchanged no-op sync reads 0 bytes and inserts 0 rows
	runNoop := mgr.SyncServer(context.Background(), srv.ID, "manual")
	if runNoop.Status != "ok" || runNoop.BytesRead != 0 || runNoop.RowsInserted != 0 {
		t.Fatalf("no-op sync should read 0 bytes / 0 rows, got %+v", runNoop)
	}

	// 3. Simulate midnight logrotate:
	//    - access.log.2.gz -> access.log.3.gz (same bytes & mtime)
	//    - access.log.1 -> compressed into access.log.2.gz
	//    - access.log receives 1 final line (lineCur2) and renames -> access.log.1
	//    - new access.log receives lineNew
	if err := os.Rename(filepath.Join(logDir, "access.log.2.gz"), filepath.Join(logDir, "access.log.3.gz")); err != nil {
		t.Fatal(err)
	}
	writeGzipFile(t, filepath.Join(logDir, "access.log.2.gz"), linePrev, time.Date(2026, 12, 9, 23, 59, 0, 0, time.UTC))
	if err := os.Remove(filepath.Join(logDir, "access.log.1")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "access.log"), []byte(lineCur1+lineCur2), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(logDir, "access.log"), filepath.Join(logDir, "access.log.1")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "access.log"), []byte(lineNew), 0644); err != nil {
		t.Fatal(err)
	}

	// Sync after logrotate: MUST insert ONLY the 2 genuinely new rows (lineCur2 + lineNew), ZERO duplicates!
	runRot := mgr.SyncServer(context.Background(), srv.ID, "manual")
	if runRot.Status != "ok" || runRot.RowsInserted != 2 {
		t.Fatalf("post-logrotate sync should insert exactly 2 new rows, got %+v", runRot)
	}
	// Shifted access.log.3.gz must have been skipped, and rotated access.log.1 must have inherited lineCur1 offset!
	// Expected BytesRead = len(new access.log.2.gz) + len(lineCur2) + len(lineNew) — strictly smaller than re-reading lineCur1 + .3.gz!
	st3, err := os.Stat(filepath.Join(logDir, "access.log.3.gz"))
	if err != nil {
		t.Fatal(err)
	}
	st2, err := os.Stat(filepath.Join(logDir, "access.log.2.gz"))
	if err != nil {
		t.Fatal(err)
	}
	wantBytes := st2.Size() + int64(len(lineCur2)) + int64(len(lineNew))
	if runRot.BytesRead != wantBytes {
		t.Fatalf("post-logrotate BytesRead = %d, want %d (shifted .3.gz size=%d should be skipped and access.log.1 should inherit offset)", runRot.BytesRead, wantBytes, st3.Size())
	}

	stats, err := st.Stats(storage.QueryFilter{})
	if err != nil || stats.TotalRequests != 5 {
		t.Fatalf("expected 5 total unique requests after rotation, got %+v (%v)", stats, err)
	}
}

func TestGracefulStopTailProducesNoError(t *testing.T) {
	dir := t.TempDir()
	logFile := filepath.Join(dir, "access.log")
	if err := os.WriteFile(logFile, []byte("198.51.100.1 - - [10/Dec/2026:10:00:00 +0000] \"GET / HTTP/1.1\" 200 100 \"-\" \"Mozilla/5.0\"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	st, err := storage.New(filepath.Join(dir, "tail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	srv, err := st.CreateServer(storage.Server{
		Name:      "local-tail",
		Transport: storage.TransportLocal,
		Enabled:   true,
		Sources:   []storage.LogSource{{Name: "nginx", Path: logFile, Format: parser.FormatConfig{Engine: "auto"}, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	mgr := New(context.Background(), st, nil)
	if err := mgr.StartTail(srv.ID); err != nil {
		t.Fatalf("StartTail: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	mgr.StopTail(srv.ID)
	time.Sleep(150 * time.Millisecond)

	got, err := st.GetServer(srv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastStatus == "error" || got.LastError != "" {
		t.Fatalf("StopTail must not leave an error state, got status=%q err=%q", got.LastStatus, got.LastError)
	}
}

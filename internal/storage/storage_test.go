package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
)

func TestMultiServerStorageAndFiltering(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer st.Close()

	srvA, err := st.CreateServer(Server{
		Name:      "tokyo-edge",
		Transport: TransportSSH,
		Host:      "10.0.0.1",
		Enabled:   true,
		Sources:   []LogSource{{Name: "nginx", Path: "/var/log/nginx/access.log", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srvB, err := st.CreateServer(Server{
		Name:      "frankfurt-origin",
		Transport: TransportSSH,
		Host:      "10.0.0.2",
		Enabled:   true,
		Sources:   []LogSource{{Name: "nginx", Path: "/var/log/nginx/access.log", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Independent file_cursors for identical remote path across two servers!
	if err := st.UpsertCursor(FileCursor{ServerID: srvA.ID, SourceID: srvA.Sources[0].ID, RemotePath: "/var/log/nginx/access.log", Offset: 1200, Size: 1200}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCursor(FileCursor{ServerID: srvB.ID, SourceID: srvB.Sources[0].ID, RemotePath: "/var/log/nginx/access.log", Offset: 5400, Size: 5400}); err != nil {
		t.Fatal(err)
	}
	curA, okA, _ := st.GetCursor(srvA.ID, srvA.Sources[0].ID, "/var/log/nginx/access.log")
	curB, okB, _ := st.GetCursor(srvB.ID, srvB.Sources[0].ID, "/var/log/nginx/access.log")
	if !okA || !okB || curA.Offset != 1200 || curB.Offset != 5400 {
		t.Fatalf("cursors collided: A=%+v B=%+v", curA, curB)
	}

	now := time.Now().UTC().Truncate(time.Second)
	recsA := []IngestRecord{
		{
			RemotePath: "/var/log/nginx/access.log", LineOffset: 0, RawLine: "line1",
			Entry: &parser.LogEntry{IP: "203.0.113.10", Timestamp: now.Add(-10 * time.Minute), Method: "GET", VHost: "blog.hoshi.moe", Path: "/", Status: 200, BodyBytes: 2000, UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) Chrome/130.0.0.0 Safari/537.36"},
		},
		{
			RemotePath: "/var/log/nginx/access.log", LineOffset: 100, RawLine: "line2",
			Entry: &parser.LogEntry{IP: "198.51.100.7", Timestamp: now.Add(-5 * time.Minute), Method: "GET", VHost: "blog.hoshi.moe", Path: "/robots.txt", Status: 200, BodyBytes: 120, UserAgent: "GPTBot/1.2"},
		},
	}
	recsB := []IngestRecord{
		{
			RemotePath: "/var/log/nginx/access.log", LineOffset: 0, RawLine: "lineB1",
			Entry: &parser.LogEntry{IP: "203.0.113.10", Timestamp: now.Add(-2 * time.Minute), Method: "POST", VHost: "api.hoshi.moe", Path: "/v1/submit", Status: 500, BodyBytes: 400, UserAgent: "curl/8.7.1"},
		},
	}

	insA, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, recsA)
	if err != nil || insA != 2 {
		t.Fatalf("InsertBatch A = %d, %v", insA, err)
	}
	// Re-inserting exact same batch must dedup to 0
	insDup, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, recsA)
	if err != nil || insDup != 0 {
		t.Fatalf("expected 0 duplicate inserts, got %d (%v)", insDup, err)
	}
	insB, err := st.InsertBatch(srvB.ID, srvB.Sources[0].ID, recsB)
	if err != nil || insB != 1 {
		t.Fatalf("InsertBatch B = %d, %v", insB, err)
	}

	// Add IP intel
	_ = st.UpsertIPIntel(geo.Intel{IP: "203.0.113.10", CountryCode: "JP", Country: "Japan", Lat: 35.6, Lon: 139.7, ASN: 2516, Org: "KDDI", NetworkType: "isp", Status: "ok"})
	_ = st.UpsertIPIntel(geo.Intel{IP: "198.51.100.7", CountryCode: "US", Country: "United States", Lat: 37.7, Lon: -122.4, ASN: 8075, Org: "Microsoft Azure", NetworkType: "cloud", Status: "ok"})

	stats, err := st.Stats(QueryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalRequests != 3 || stats.UniqueIPs != 2 || stats.ErrorCount != 1 || stats.BotCount != 2 {
		t.Fatalf("unexpected global stats: %+v", stats)
	}
	if len(stats.ByServer) != 2 {
		t.Fatalf("expected 2 servers in ByServer, got %d", len(stats.ByServer))
	}

	// Filter to server B only
	resB, err := st.QueryRequests(QueryFilter{ServerIDs: []string{srvB.ID}})
	if err != nil || resB.Total != 1 || resB.Rows[0].ServerName != "frankfurt-origin" {
		t.Fatalf("server B query mismatch: %+v (%v)", resB, err)
	}

	// Exclude bots (!ai_bot and !cli)
	resHumans, err := st.QueryRequests(QueryFilter{ExcludeClientType: []string{"ai_bot", "cli"}})
	if err != nil || resHumans.Total != 1 || resHumans.Rows[0].ClientType != "human" {
		t.Fatalf("exclude client type failed: %+v (%v)", resHumans, err)
	}

	// Filter by country
	resJP, err := st.QueryRequests(QueryFilter{CountryCode: "JP"})
	if err != nil || resJP.Total != 2 {
		t.Fatalf("country filter failed: %+v (%v)", resJP, err)
	}

	// GeoAggregate
	geos, err := st.GeoAggregate(QueryFilter{})
	if err != nil || len(geos) != 2 {
		t.Fatalf("GeoAggregate failed: %+v (%v)", geos, err)
	}
}

func TestNormalizeLogStreamPath(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"/var/log/nginx/access.log", "/var/log/nginx/access.log"},
		{"/var/log/nginx/access.log.1", "/var/log/nginx/access.log"},
		{"/var/log/nginx/access.log.14.gz", "/var/log/nginx/access.log"},
		{"/var/log/nginx/access.log-20261210.gz", "/var/log/nginx/access.log"},
		{"/var/log/nginx/access.log.2026-12-10.1.xz", "/var/log/nginx/access.log"},
		{"/var/log/nginx/hoshi-id.access.log.3.gz", "/var/log/nginx/hoshi-id.access.log"},
		{"/var/log/nginx/hoshiki.access.log.3.gz", "/var/log/nginx/hoshiki.access.log"},
		{"/var/log/nginx/site-a/access.log.2.bz2", "/var/log/nginx/site-a/access.log"},
		{"/var/log/nginx/site-b/access.log.2.bz2", "/var/log/nginx/site-b/access.log"},
		{`C:\logs\site\access.log.5.gz`, "C:/logs/site/access.log"},
	}
	for _, tc := range cases {
		if got := NormalizeLogStreamPath(tc.in); got != tc.want {
			t.Errorf("NormalizeLogStreamPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRotationDedupArchiveMatchingAndStaleReset(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rotate.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer st.Close()

	srv, err := st.CreateServer(Server{
		Name:      "edge-01",
		Transport: TransportLocal,
		Enabled:   true,
		Sources:   []LogSource{{Name: "nginx", Path: "/var/log/nginx", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	srcID := srv.Sources[0].ID

	ts := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	baseRec := IngestRecord{
		RemotePath: "/var/log/nginx/access.log",
		LineOffset: 256,
		RawLine:    `203.0.113.10 - - [10/Dec/2026:12:00:00 +0000] "GET / HTTP/1.1" 200 100 "-" "Mozilla/5.0"`,
		Entry:      &parser.LogEntry{IP: "203.0.113.10", Timestamp: ts, Method: "GET", Path: "/", Status: 200, BodyBytes: 100},
	}

	if ins, err := st.InsertBatch(srv.ID, srcID, []IngestRecord{baseRec}); err != nil || ins != 1 {
		t.Fatalf("initial insert = %d, %v", ins, err)
	}

	// Simulate logrotate renaming access.log -> access.log.1 -> access.log.2.gz -> access.log.14.gz
	for _, rotatedPath := range []string{
		"/var/log/nginx/access.log.1",
		"/var/log/nginx/access.log.2.gz",
		"/var/log/nginx/access.log.14.gz",
		"/var/log/nginx/access.log-20261210.gz",
	} {
		rec := baseRec
		rec.RemotePath = rotatedPath
		if ins, err := st.InsertBatch(srv.ID, srcID, []IngestRecord{rec}); err != nil || ins != 0 {
			t.Fatalf("rotated path %s inserted %d duplicate rows (%v)", rotatedPath, ins, err)
		}
	}

	// Distinct virtual host log file with same offset/timestamp must NOT collide
	otherVHost := baseRec
	otherVHost.RemotePath = "/var/log/nginx/other.access.log.2.gz"
	if ins, err := st.InsertBatch(srv.ID, srcID, []IngestRecord{otherVHost}); err != nil || ins != 1 {
		t.Fatalf("distinct vhost stream should insert 1 row, got %d (%v)", ins, err)
	}

	// Completed archive recognition across numeric shift (.2.gz -> .3.gz)
	if err := st.UpsertCursor(FileCursor{
		ServerID:   srv.ID,
		SourceID:   srcID,
		RemotePath: "/var/log/nginx/access.log.2.gz",
		Size:       48120,
		Offset:     48120,
		MTimeUnix:  1796900000,
		Completed:  true,
	}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.HasCompletedArchive(srv.ID, srcID, "/var/log/nginx/access.log.3.gz", 48120, 1796900000, 0); err != nil || !ok {
		t.Fatalf("expected shifted archive .3.gz to match completed .2.gz, got ok=%v err=%v", ok, err)
	}
	if ok, err := st.HasCompletedArchive(srv.ID, srcID, "/var/log/nginx/other.access.log.3.gz", 48120, 1796900000, 0); err != nil || ok {
		t.Fatalf("different vhost stream must not match completed archive, got ok=%v err=%v", ok, err)
	}

	// Plain-file rotation cursor matching by fingerprint (access.log -> access.log.1)
	fp := []byte("203.0.113.10 - - [10/Dec/2026:12:00:00 +0000] \"GET / HTTP/1.1\"")
	if err := st.UpsertCursor(FileCursor{
		ServerID:    srv.ID,
		SourceID:    srcID,
		RemotePath:  "/var/log/nginx/access.log",
		Inode:       9001,
		Size:        10240,
		Offset:      10240,
		MTimeUnix:   1796900100,
		Fingerprint: fp,
	}); err != nil {
		t.Fatal(err)
	}
	matched, ok, err := st.FindMatchingPlainCursor(srv.ID, srcID, "/var/log/nginx/access.log.1", 9001, 10500, fp)
	if err != nil || !ok || matched.Offset != 10240 {
		t.Fatalf("expected plain rotated cursor match with offset 10240, got ok=%v cur=%+v err=%v", ok, matched, err)
	}

	// ResetStaleSyncing recovers syncing -> ok (when last_sync_at > 0)
	if err := st.UpdateServerStatus(srv.ID, "syncing", "", 1796900200); err != nil {
		t.Fatal(err)
	}
	if err := st.ResetStaleSyncing(); err != nil {
		t.Fatal(err)
	}
	gotSrv, err := st.GetServer(srv.ID)
	if err != nil || gotSrv.LastStatus != "ok" {
		t.Fatalf("expected ResetStaleSyncing to restore 'ok', got %q (%v)", gotSrv.LastStatus, err)
	}

	// Stats earliest/latest and unresolved IP count
	stats, err := st.Stats(QueryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if stats.CorpusEarliestUnix != ts.Unix() || stats.RangeEarliestUnix != ts.Unix() || stats.RangeLatestUnix != ts.Unix() {
		t.Fatalf("unexpected date span in stats: %+v", stats)
	}
	unresolved, err := st.CountUnresolvedIPs()
	if err != nil || unresolved != 1 {
		t.Fatalf("CountUnresolvedIPs = %d, %v (want 1)", unresolved, err)
	}
}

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
		Entry:      &parser.LogEntry{IP: "203.0.113.10", Timestamp: ts, Method: "GET", VHost: "blog.example.org", Path: "/", Status: 200, BodyBytes: 100},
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

	// Distinct virtual host log file with different VHost must NOT collide
	otherEntry := *baseRec.Entry
	otherEntry.VHost = "other.example.org"
	otherVHost := baseRec
	otherVHost.Entry = &otherEntry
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

func TestSameHostDedup_CrossHostProxy_And_LoopbackCollapse(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dedup_policy.db")
	st, err := New(dbPath)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer st.Close()

	srvA, err := st.CreateServer(Server{
		Name:      "edge-01",
		Transport: TransportLocal,
		Enabled:   true,
		Sources: []LogSource{
			{Name: "nginx-all", Path: "/var/log/nginx", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true},
			{Name: "nginx-overlap", Path: "/var/log/nginx/access.log", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	srvB, err := st.CreateServer(Server{
		Name:      "origin-01",
		Transport: TransportLocal,
		Enabled:   true,
		Sources:   []LogSource{{Name: "nginx-origin", Path: "/var/log/nginx", Format: parser.FormatConfig{Engine: "auto"}, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	ts := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)

	// 1. Overlapping sources on the SAME server must deduplicate to 1 row
	rec1 := IngestRecord{
		RemotePath: "/var/log/nginx/access.log",
		LineOffset: 0,
		RawLine:    "raw-1",
		Entry:      &parser.LogEntry{IP: "203.0.113.10", Timestamp: ts, Method: "GET", VHost: "blog.example.org", Path: "/post/1", Status: 200, BodyBytes: 1200, UserAgent: "Mozilla/5.0"},
	}
	if ins, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{rec1}); err != nil || ins != 1 {
		t.Fatalf("source 0 insert = %d, %v", ins, err)
	}
	if ins, err := st.InsertBatch(srvA.ID, srvA.Sources[1].ID, []IngestRecord{rec1}); err != nil || ins != 0 {
		t.Fatalf("overlapping source 1 on same host should insert 0, got %d (%v)", ins, err)
	}

	// 2. Cross-host reverse proxy: same request arriving on origin-01 MUST count independently!
	if ins, err := st.InsertBatch(srvB.ID, srvB.Sources[0].ID, []IngestRecord{rec1}); err != nil || ins != 1 {
		t.Fatalf("cross-host proxy on srvB should count independently (1), got %d (%v)", ins, err)
	}

	// 3a. Same-host local loopback hop (external front.log first, then 127.0.0.1 back.log) -> count ONCE
	backLoopback := IngestRecord{
		RemotePath: "/var/log/nginx/backend.access.log",
		LineOffset: 42,
		RawLine:    "raw-back-1",
		Entry:      &parser.LogEntry{IP: "127.0.0.1", Timestamp: ts.Add(time.Second), Method: "GET", VHost: "127.0.0.1", Path: "/post/1", Status: 200, BodyBytes: 1200, UserAgent: "Mozilla/5.0"},
	}
	if ins, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{backLoopback}); err != nil || ins != 0 {
		t.Fatalf("loopback shadow hop should be skipped (0), got %d (%v)", ins, err)
	}

	// 3b. Reverse ingest order (127.0.0.1 back.log first, then real client IP front.log) -> replace loopback with real IP!
	ts2 := ts.Add(10 * time.Second)
	backFirst := IngestRecord{
		RemotePath: "/var/log/nginx/backend.access.log",
		LineOffset: 100,
		RawLine:    "raw-back-2",
		Entry:      &parser.LogEntry{IP: "127.0.0.1", Timestamp: ts2, Method: "GET", VHost: "localhost", Path: "/post/2", Status: 200, BodyBytes: 2400, UserAgent: "Chrome/131"},
	}
	frontSecond := IngestRecord{
		RemotePath: "/var/log/nginx/frontend.access.log",
		LineOffset: 200,
		RawLine:    "raw-front-2",
		Entry:      &parser.LogEntry{IP: "198.51.100.77", Timestamp: ts2, Method: "GET", VHost: "blog.example.org", Path: "/post/2", Status: 200, BodyBytes: 2400, UserAgent: "Chrome/131"},
	}
	if _, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{backFirst}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{frontSecond}); err != nil {
		t.Fatal(err)
	}
	q2, err := st.QueryRequests(QueryFilter{ServerIDs: []string{srvA.ID}, Path: "/post/2"})
	if err != nil || q2.Total != 1 || q2.Rows[0].IP != "198.51.100.77" {
		t.Fatalf("expected loopback row to be replaced by real IP 198.51.100.77, got %+v (%v)", q2, err)
	}

	// 4. Local loopback-to-loopback proxy on the same host -> count ONCE
	ts3 := ts.Add(20 * time.Second)
	loop1 := IngestRecord{
		RemotePath: "/var/log/nginx/frontend.access.log",
		LineOffset: 300,
		RawLine:    "raw-loop-1",
		Entry:      &parser.LogEntry{IP: "127.0.0.1", Timestamp: ts3, Method: "GET", VHost: "internal", Path: "/ping", Status: 200, BodyBytes: 4, UserAgent: "Go-http-client/1.1"},
	}
	loop2 := IngestRecord{
		RemotePath: "/var/log/nginx/backend.access.log",
		LineOffset: 350,
		RawLine:    "raw-loop-2",
		Entry:      &parser.LogEntry{IP: "127.0.0.1", Timestamp: ts3, Method: "GET", VHost: "upstream", Path: "/ping", Status: 200, BodyBytes: 4, UserAgent: "Go-http-client/1.1"},
	}
	if ins, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{loop1, loop2}); err != nil || ins != 1 {
		t.Fatalf("local loopback-to-loopback hop should count once (1), got %d (%v)", ins, err)
	}

	// 5. Same-host double-logging with set_real_ip_from 127.0.0.1 (identical external IP across two log files) -> count ONCE
	ts4 := ts.Add(30 * time.Second)
	ext1 := IngestRecord{
		RemotePath: "/var/log/nginx/access.log",
		LineOffset: 400,
		RawLine:    "raw-ext-1",
		Entry:      &parser.LogEntry{IP: "203.0.113.88", Timestamp: ts4, Method: "POST", VHost: "api.example.org", Path: "/v1/echo", Status: 201, BodyBytes: 64, UserAgent: "curl/8.7.1"},
	}
	ext2 := IngestRecord{
		RemotePath: "/var/log/nginx/api.access.log",
		LineOffset: 50,
		RawLine:    "raw-ext-2",
		Entry:      &parser.LogEntry{IP: "203.0.113.88", Timestamp: ts4, Method: "POST", VHost: "api.example.org", Path: "/v1/echo", Status: 201, BodyBytes: 64, UserAgent: "curl/8.7.1"},
	}
	if ins, err := st.InsertBatch(srvA.ID, srvA.Sources[0].ID, []IngestRecord{ext1, ext2}); err != nil || ins != 1 {
		t.Fatalf("same-host double-logged external request should count once (1), got %d (%v)", ins, err)
	}
}

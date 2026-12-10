package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoshimoe/hoshi-logs/internal/api"
	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"github.com/hoshimoe/hoshi-logs/internal/syncer"
)

func setupTestAPI(t *testing.T) (http.Handler, *storage.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := storage.New(filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	geoRes := geo.New(st, geo.Config{Mode: geo.ModeOff})
	syncMgr := syncer.New(context.Background(), st, geoRes)
	mux := http.NewServeMux()
	api.New(st, syncMgr, geoRes, "test").Register(mux)
	return api.Middleware(mux), st, dir
}

func TestSecurityHeadersAndCSRFGuard(t *testing.T) {
	h, _, _ := setupTestAPI(t)

	// Strict CSP with zero unsafe-inline
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "unsafe-inline") || !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("unexpected CSP: %q", csp)
	}

	// Cross-origin POST must be rejected (loopback CSRF protection)
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/sync/all", nil)
	req2.Host = "127.0.0.1:26830"
	req2.Header.Set("Origin", "https://evil.example.com")
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", rec2.Code)
	}
}

func TestServerCRUD_LocalSync_AndParserTest(t *testing.T) {
	h, _, dir := setupTestAPI(t)

	logFile := filepath.Join(dir, "sample.log")
	_ = os.WriteFile(logFile, []byte(
		`203.0.113.1 - - [10/Dec/2026:05:10:00 +0000] "GET /hello HTTP/2.0" 200 100 "-" "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1"`+"\n"+
			`203.0.113.2 - - [10/Dec/2026:05:11:00 +0000] "GET /admin HTTP/2.0" 403 50 "-" "GPTBot/1.2"`+"\n",
	), 0644)

	// Create local server with source
	createBody, _ := json.Marshal(map[string]any{
		"name":      "local-demo",
		"transport": "local",
		"enabled":   true,
		"sources": []map[string]any{{
			"name":    "sample",
			"path":    logFile,
			"format":  map[string]string{"engine": "auto"},
			"enabled": true,
		}},
	})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/servers", bytes.NewReader(createBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create server = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	// Trigger Sync
	recSync := httptest.NewRecorder()
	h.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "/api/servers/"+created.ID+"/sync", nil))
	if recSync.Code != http.StatusOK {
		t.Fatalf("sync = %d: %s", recSync.Code, recSync.Body.String())
	}

	// Query stats with range=all
	recStats := httptest.NewRecorder()
	h.ServeHTTP(recStats, httptest.NewRequest(http.MethodGet, "/api/stats?range=all", nil))
	var stats storage.StatsResult
	_ = json.Unmarshal(recStats.Body.Bytes(), &stats)
	if stats.TotalRequests != 2 || stats.ErrorCount != 1 || stats.BotCount != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// Query with ! exclusion
	recReq := httptest.NewRecorder()
	h.ServeHTTP(recReq, httptest.NewRequest(http.MethodGet, "/api/requests?range=all&status=!403", nil))
	var qr storage.QueryResult
	_ = json.Unmarshal(recReq.Body.Bytes(), &qr)
	if qr.Total != 1 || qr.Rows[0].OS != "iOS" {
		t.Fatalf("expected 1 iOS row after !403 filter, got %+v", qr)
	}

	// Parser tester API
	ptBody, _ := json.Marshal(map[string]any{
		"format": map[string]string{"engine": "auto"},
		"line":   `1.2.3.4 - - [10/Dec/2026:05:10:00 +0000] "GET /ping HTTP/1.1" 200 2 "-" "curl/8.7.1"`,
	})
	recPT := httptest.NewRecorder()
	h.ServeHTTP(recPT, httptest.NewRequest(http.MethodPost, "/api/parser/test", bytes.NewReader(ptBody)))
	if recPT.Code != http.StatusOK || !strings.Contains(recPT.Body.String(), `"cli"`) {
		t.Fatalf("parser test unexpected: %d %s", recPT.Code, recPT.Body.String())
	}
}

func TestGeoAndCountryDetailEndpoints(t *testing.T) {
	h, st, dir := setupTestAPI(t)

	logFile := filepath.Join(dir, "geo.log")
	_ = os.WriteFile(logFile, []byte(
		`203.0.113.10 - - [10/Dec/2026:05:10:00 +0000] "GET /tokyo HTTP/2.0" 200 400 "-" "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1"`+"\n"+
			`203.0.113.20 - - [10/Dec/2026:05:11:00 +0000] "GET /osaka HTTP/2.0" 200 200 "-" "GPTBot/1.2"`+"\n",
	), 0644)

	srv, err := st.CreateServer(storage.Server{
		Name: "edge-jp", Transport: storage.TransportLocal, Enabled: true,
		Sources: []storage.LogSource{{Name: "geo", Path: logFile, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	recSync := httptest.NewRecorder()
	h.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "/api/servers/"+srv.ID+"/sync", nil))
	if recSync.Code != http.StatusOK {
		t.Fatalf("sync = %d", recSync.Code)
	}

	_ = st.UpsertIPIntel(geo.Intel{IP: "203.0.113.10", CountryCode: "JP", Country: "Japan", Region: "Tokyo", City: "Tokyo", Lat: 35.68, Lon: 139.69, ASN: 2516, Org: "KDDI", NetworkType: "isp", Status: "ok"})
	_ = st.UpsertIPIntel(geo.Intel{IP: "203.0.113.20", CountryCode: "JP", Country: "Japan", Region: "Osaka", City: "Osaka", Lat: 34.69, Lon: 135.50, ASN: 8075, Org: "Microsoft Azure", NetworkType: "cloud", Status: "ok"})

	recGeo := httptest.NewRecorder()
	h.ServeHTTP(recGeo, httptest.NewRequest(http.MethodGet, "/api/geo?range=all", nil))
	if recGeo.Code != http.StatusOK || !strings.Contains(recGeo.Body.String(), `"Tokyo"`) {
		t.Fatalf("/api/geo unexpected: %d %s", recGeo.Code, recGeo.Body.String())
	}

	recDet := httptest.NewRecorder()
	h.ServeHTTP(recDet, httptest.NewRequest(http.MethodGet, "/api/geo/detail?range=all&country=JP", nil))
	if recDet.Code != http.StatusOK {
		t.Fatalf("/api/geo/detail = %d: %s", recDet.Code, recDet.Body.String())
	}
	var detail storage.GeoDetailResult
	if err := json.Unmarshal(recDet.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.CountryCode != "JP" || detail.TotalRequests != 2 || len(detail.Cities) != 2 {
		t.Fatalf("unexpected country detail: %+v", detail)
	}
}

func TestSmartEmptyRange_StatusErr_And_FocusTrigger(t *testing.T) {
	h, st, dir := setupTestAPI(t)

	logFile := filepath.Join(dir, "hist.log")
	_ = os.WriteFile(logFile, []byte(
		`203.0.113.10 - - [10/Jan/2024:05:10:00 +0000] "GET /ok HTTP/2.0" 200 100 "-" "Mozilla/5.0"`+"\n"+
			`203.0.113.11 - - [10/Jan/2024:05:11:00 +0000] "GET /missing HTTP/2.0" 404 40 "-" "Mozilla/5.0"`+"\n"+
			`203.0.113.12 - - [10/Jan/2024:05:12:00 +0000] "GET /boom HTTP/2.0" 502 20 "-" "curl/8.7.1"`+"\n",
	), 0644)

	_, err := st.CreateServer(storage.Server{
		Name: "hist-node", Transport: storage.TransportLocal, Enabled: true,
		Sources: []storage.LogSource{{Name: "hist", Path: logFile, Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Trigger focus auto-sync via ?trigger=focus
	recSync := httptest.NewRecorder()
	h.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "/api/sync/all?trigger=focus", nil))
	if recSync.Code != http.StatusOK {
		t.Fatalf("sync/all?trigger=focus = %d: %s", recSync.Code, recSync.Body.String())
	}
	runs, err := st.ListSyncRuns("", 10)
	if err != nil || len(runs) != 1 || runs[0].Trigger != "focus" {
		t.Fatalf("expected 1 sync run with trigger=focus, got %+v (err=%v)", runs, err)
	}

	// Query narrow empty range=1h -> TotalRequests == 0, but CorpusTotal == 3!
	recStats := httptest.NewRecorder()
	h.ServeHTTP(recStats, httptest.NewRequest(http.MethodGet, "/api/stats?range=1h", nil))
	var stats storage.StatsResult
	if err := json.Unmarshal(recStats.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.TotalRequests != 0 || stats.CorpusTotal != 3 || stats.CorpusLatestUnix <= 0 {
		t.Fatalf("expected empty 1h window with CorpusTotal=3, got %+v", stats)
	}

	// Query status=err -> returns BOTH 404 and 502 rows (4xx+5xx)
	recErr := httptest.NewRecorder()
	h.ServeHTTP(recErr, httptest.NewRequest(http.MethodGet, "/api/requests?range=all&status=err", nil))
	var qr storage.QueryResult
	if err := json.Unmarshal(recErr.Body.Bytes(), &qr); err != nil {
		t.Fatal(err)
	}
	if qr.Total != 2 {
		t.Fatalf("expected 2 error rows for status=err, got %+v", qr)
	}
}

func TestDefault365Retention_AndServerGroupFilteringSyncAndRename(t *testing.T) {
	h, st, dir := setupTestAPI(t)

	// 1. Default local retention must be 365 days
	recSet := httptest.NewRecorder()
	h.ServeHTTP(recSet, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	var setResp struct {
		Settings storage.AppSettings `json:"settings"`
	}
	if err := json.Unmarshal(recSet.Body.Bytes(), &setResp); err != nil {
		t.Fatal(err)
	}
	if setResp.Settings.RetentionDays != 365 {
		t.Fatalf("expected default RetentionDays=365, got %d", setResp.Settings.RetentionDays)
	}

	// 2. Create servers in distinct groups + one ungrouped
	logProd := filepath.Join(dir, "prod.log")
	logEdge := filepath.Join(dir, "edge.log")
	logFree := filepath.Join(dir, "free.log")
	_ = os.WriteFile(logProd, []byte(
		`blog.hoshi.moe 203.0.113.1 - - [10/Dec/2026:05:10:00 +0000] "GET /prod HTTP/2.0" 200 100 "-" "Mozilla/5.0"`+"\n"+
			`blog.hoshi.moe 203.0.113.2 - - [10/Dec/2026:05:11:00 +0000] "GET /prod2 HTTP/2.0" 200 100 "-" "Mozilla/5.0"`+"\n",
	), 0644)
	_ = os.WriteFile(logEdge, []byte(
		`edge.hoshi.moe 203.0.113.3 - - [10/Dec/2026:05:12:00 +0000] "GET /edge HTTP/2.0" 200 100 "-" "curl/8.7.1"`+"\n",
	), 0644)
	_ = os.WriteFile(logFree, []byte(
		`lab.hoshi.moe 203.0.113.4 - - [10/Dec/2026:05:13:00 +0000] "GET /free HTTP/2.0" 200 100 "-" "curl/8.7.1"`+"\n",
	), 0644)

	_, _ = st.CreateServer(storage.Server{Name: "m5-blog", GroupName: "production", Transport: storage.TransportLocal, Enabled: true, Sources: []storage.LogSource{{Name: "p", Path: logProd, Enabled: true}}})
	_, _ = st.CreateServer(storage.Server{Name: "m1-edge", GroupName: "edge", Transport: storage.TransportLocal, Enabled: true, Sources: []storage.LogSource{{Name: "e", Path: logEdge, Enabled: true}}})
	_, _ = st.CreateServer(storage.Server{Name: "lab-box", GroupName: "", Transport: storage.TransportLocal, Enabled: true, Sources: []storage.LogSource{{Name: "f", Path: logFree, Enabled: true}}})

	// Sync ONLY production group first
	recSyncGrp := httptest.NewRecorder()
	h.ServeHTTP(recSyncGrp, httptest.NewRequest(http.MethodPost, "/api/sync/all?group=production", nil))
	if recSyncGrp.Code != http.StatusOK {
		t.Fatalf("sync group = %d: %s", recSyncGrp.Code, recSyncGrp.Body.String())
	}
	var syncRes struct {
		Runs []storage.SyncRun `json:"runs"`
	}
	_ = json.Unmarshal(recSyncGrp.Body.Bytes(), &syncRes)
	if len(syncRes.Runs) != 1 || syncRes.Runs[0].RowsInserted != 2 {
		t.Fatalf("expected 1 run with 2 rows for group=production, got %+v", syncRes.Runs)
	}

	// Sync remaining servers
	recAll := httptest.NewRecorder()
	h.ServeHTTP(recAll, httptest.NewRequest(http.MethodPost, "/api/sync/all", nil))
	if recAll.Code != http.StatusOK {
		t.Fatalf("sync all = %d", recAll.Code)
	}

	// Filter stats by group=edge and group=__ungrouped__
	for _, tc := range []struct {
		query string
		want  int64
	}{
		{"/api/stats?range=all&group=production", 2},
		{"/api/stats?range=all&group=edge", 1},
		{"/api/stats?range=all&group=__ungrouped__", 1},
		{"/api/stats?range=all&group=nonexistent", 0},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.query, nil))
		var stats storage.StatsResult
		_ = json.Unmarshal(rec.Body.Bytes(), &stats)
		if stats.TotalRequests != tc.want {
			t.Fatalf("%s: got %d requests, want %d", tc.query, stats.TotalRequests, tc.want)
		}
	}

	// Rename group "edge" -> "production" (merges both into production => 3 rows!)
	renBody, _ := json.Marshal(map[string]string{"from": "edge", "to": "production"})
	recRen := httptest.NewRecorder()
	h.ServeHTTP(recRen, httptest.NewRequest(http.MethodPost, "/api/groups/rename", bytes.NewReader(renBody)))
	if recRen.Code != http.StatusOK {
		t.Fatalf("rename group = %d: %s", recRen.Code, recRen.Body.String())
	}
	recMerged := httptest.NewRecorder()
	h.ServeHTTP(recMerged, httptest.NewRequest(http.MethodGet, "/api/stats?range=all&group=production", nil))
	var mergedStats storage.StatsResult
	_ = json.Unmarshal(recMerged.Body.Bytes(), &mergedStats)
	if mergedStats.TotalRequests != 3 {
		t.Fatalf("expected 3 rows in merged group=production, got %d", mergedStats.TotalRequests)
	}
}

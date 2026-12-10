package storage

import (
	"fmt"
	"strings"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/geo"
)

// QueryFilter supports multi-server, multi-dimensional include and exclude (!) filtering.
type QueryFilter struct {
	ServerIDs []string
	SourceIDs []string
	StartUnix int64
	EndUnix   int64

	IP          string
	Path        string
	VHost       string
	RefererHost string
	Method      string
	Status      int
	StatusClass string // 2xx | 3xx | 4xx | 5xx
	OS          string
	Browser     string
	ClientType  string
	BotName     string
	CountryCode string
	NetworkType string
	Query       string
	Search      string // free-text search across path, query, vhost, ip, user_agent

	ExcludeServerIDs   []string
	ExcludeIP          []string
	ExcludePath        []string
	ExcludeVHost       []string
	ExcludeRefererHost []string
	ExcludeMethod      []string
	ExcludeStatus      []int
	ExcludeOS          []string
	ExcludeBrowser     []string
	ExcludeClientType  []string
	ExcludeBotName     []string
	ExcludeCountryCode []string
	ExcludeNetworkType []string

	Limit  int
	Offset int
}

// RequestRow is an enriched access log row returned to the UI.
type RequestRow struct {
	ID            int64  `json:"id"`
	ServerID      string `json:"server_id"`
	ServerName    string `json:"server_name"`
	SourceID      string `json:"source_id"`
	TimestampUnix int64  `json:"ts_unix"`
	IP            string `json:"ip"`
	Method        string `json:"method"`
	VHost         string `json:"vhost"`
	Path          string `json:"path"`
	Query         string `json:"query"`
	Protocol      string `json:"protocol"`
	Status        int    `json:"status"`
	BodyBytes     int64  `json:"body_bytes"`
	RequestTimeMs int64  `json:"req_time_ms"`
	Referer       string `json:"referer"`
	RefererHost   string `json:"referer_host"`
	UserAgent     string `json:"user_agent"`
	OS            string `json:"os"`
	Browser       string `json:"browser"`
	ClientType    string `json:"client_type"`
	BotName       string `json:"bot_name"`
	CountryCode   string `json:"country_code"`
	Country       string `json:"country"`
	ASN           uint   `json:"asn"`
	Org           string `json:"org"`
	NetworkType   string `json:"network_type"`
}

// QueryResult is a paginated slice of requests.
type QueryResult struct {
	Total int64        `json:"total"`
	Rows  []RequestRow `json:"rows"`
}

// CountItem is a generic labeled metric bucket.
type CountItem struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
	Extra string `json:"extra,omitempty"`
}

// ServerCountItem breaks down traffic per server.
type ServerCountItem struct {
	ServerID   string `json:"server_id"`
	ServerName string `json:"server_name"`
	Count      int64  `json:"count"`
	Bytes      int64  `json:"bytes"`
	ErrorCount int64  `json:"error_count"`
}

// IPCountItem enriches top IPs with attribution info.
type IPCountItem struct {
	IP          string `json:"ip"`
	Count       int64  `json:"count"`
	Bytes       int64  `json:"bytes"`
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
	ASN         uint   `json:"asn"`
	Org         string `json:"org"`
	NetworkType string `json:"network_type"`
	ClientType  string `json:"client_type"`
}

// TimeBucket represents one time-series point (UTC Unix seconds).
type TimeBucket struct {
	BucketUnix int64 `json:"ts_unix"`
	Count      int64 `json:"count"`
	ErrorCount int64 `json:"error_count"`
	BotCount   int64 `json:"bot_count"`
}

// StatsResult aggregates multi-server request analytics & attribution.
type StatsResult struct {
	TotalRequests      int64             `json:"total_requests"`
	CorpusTotal        int64             `json:"corpus_total"`
	CorpusEarliestUnix int64             `json:"corpus_earliest_unix"`
	CorpusLatestUnix   int64             `json:"corpus_latest_unix"`
	RangeEarliestUnix  int64             `json:"range_earliest_unix"`
	RangeLatestUnix    int64             `json:"range_latest_unix"`
	UniqueIPs          int64             `json:"unique_ips"`
	TotalBytes         int64             `json:"total_bytes"`
	ErrorCount         int64             `json:"error_count"`
	BotCount           int64             `json:"bot_count"`
	AvgReqTimeMs       float64           `json:"avg_req_time_ms"`
	BucketSeconds      int64             `json:"bucket_seconds"`
	TimeSeries         []TimeBucket      `json:"time_series"`
	ByServer           []ServerCountItem `json:"by_server"`
	TopPaths           []CountItem       `json:"top_paths"`
	TopVHosts          []CountItem       `json:"top_vhosts"`
	TopReferers        []CountItem       `json:"top_referers"`
	TopIPs             []IPCountItem     `json:"top_ips"`
	TopStatuses        []CountItem       `json:"top_statuses"`
	TopOS              []CountItem       `json:"top_os"`
	TopBrowsers        []CountItem       `json:"top_browsers"`
	TopClientTypes     []CountItem       `json:"top_client_types"`
	TopBots            []CountItem       `json:"top_bots"`
	TopCountries       []CountItem       `json:"top_countries"`
	TopNetworkTypes    []CountItem       `json:"top_network_types"`
	TopOrgs            []CountItem       `json:"top_orgs"`
}

// GeoCountItem aggregates requests per country for the interactive 3D globe.
type GeoCountItem struct {
	CountryCode string  `json:"country_code"`
	Country     string  `json:"country"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Count       int64   `json:"count"`
	UniqueIPs   int64   `json:"unique_ips"`
	Bytes       int64   `json:"bytes"`
	ErrorCount  int64   `json:"error_count"`
	BotCount    int64   `json:"bot_count"`
}

// CityCountItem aggregates requests per resolved city/region for 3D globe pins and drill-down.
type CityCountItem struct {
	CountryCode string  `json:"country_code"`
	Country     string  `json:"country"`
	Region      string  `json:"region"`
	City        string  `json:"city"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Count       int64   `json:"count"`
	UniqueIPs   int64   `json:"unique_ips"`
}

// GeoDetailResult holds full distribution breakdown for a single selected country on the 3D globe.
type GeoDetailResult struct {
	CountryCode    string            `json:"country_code"`
	Country        string            `json:"country"`
	TotalRequests  int64             `json:"total_requests"`
	UniqueIPs      int64             `json:"unique_ips"`
	TotalBytes     int64             `json:"total_bytes"`
	ErrorCount     int64             `json:"error_count"`
	BotCount       int64             `json:"bot_count"`
	Cities         []CityCountItem   `json:"cities"`
	ByServer       []ServerCountItem `json:"by_server"`
	TopClientTypes []CountItem       `json:"top_client_types"`
	TopOrgs        []CountItem       `json:"top_orgs"`
	TopPaths       []CountItem       `json:"top_paths"`
	TopIPs         []IPCountItem     `json:"top_ips"`
}

// --- IP Intel (implements geo.Store) ---

func (s *Store) UpsertIPIntel(entry geo.Intel) error {
	if entry.Status == "" {
		entry.Status = "ok"
	}
	_, err := s.db.Exec(`
		INSERT INTO ip_intel (ip, country_code, country, region, city, lat, lon, asn, org, network_type, provider, status, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(ip) DO UPDATE SET
			country_code = excluded.country_code,
			country = excluded.country,
			region = excluded.region,
			city = excluded.city,
			lat = excluded.lat,
			lon = excluded.lon,
			asn = excluded.asn,
			org = excluded.org,
			network_type = excluded.network_type,
			provider = excluded.provider,
			status = excluded.status,
			updated_at = excluded.updated_at`,
		entry.IP, entry.CountryCode, entry.Country, entry.Region, entry.City,
		entry.Lat, entry.Lon, entry.ASN, entry.Org, entry.NetworkType,
		entry.Provider, entry.Status, time.Now().UTC().Unix(),
	)
	return err
}

// CountUnresolvedIPs returns the count of distinct non-empty client IPs not yet in ip_intel.
func (s *Store) CountUnresolvedIPs() (int64, error) {
	var count int64
	err := s.rdb.QueryRow(`
		SELECT COUNT(DISTINCT r.ip)
		FROM requests r
		LEFT JOIN ip_intel g ON r.ip = g.ip
		WHERE g.ip IS NULL AND r.ip <> ''`).Scan(&count)
	return count, err
}

func (s *Store) DistinctUnresolvedIPs(limit int) ([]string, error) {
	if limit <= 0 {
		limit = 60
	}
	rows, err := s.rdb.Query(`
		SELECT r.ip, COUNT(*) AS c
		FROM requests r
		LEFT JOIN ip_intel g ON r.ip = g.ip
		WHERE g.ip IS NULL AND r.ip <> ''
		GROUP BY r.ip
		ORDER BY c DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ip string
		var cnt int64
		if err := rows.Scan(&ip, &cnt); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

// --- Filtering SQL builder ---

func needsIntelJoin(f QueryFilter) bool {
	return f.CountryCode != "" || f.NetworkType != "" ||
		len(f.ExcludeCountryCode) > 0 || len(f.ExcludeNetworkType) > 0
}

func buildWhere(f QueryFilter) (joinClause string, whereClause string, args []any) {
	var conds []string
	if needsIntelJoin(f) {
		joinClause = " LEFT JOIN ip_intel g ON r.ip = g.ip"
	}

	if len(f.ServerIDs) > 0 {
		placeholders := make([]string, len(f.ServerIDs))
		for i, id := range f.ServerIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		conds = append(conds, "r.server_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if len(f.SourceIDs) > 0 {
		placeholders := make([]string, len(f.SourceIDs))
		for i, id := range f.SourceIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		conds = append(conds, "r.source_id IN ("+strings.Join(placeholders, ",")+")")
	}
	if f.StartUnix > 0 {
		conds = append(conds, "r.ts_unix >= ?")
		args = append(args, f.StartUnix)
	}
	if f.EndUnix > 0 {
		conds = append(conds, "r.ts_unix <= ?")
		args = append(args, f.EndUnix)
	}
	if f.IP != "" {
		conds = append(conds, "r.ip LIKE ?")
		args = append(args, "%"+f.IP+"%")
	}
	if f.Path != "" {
		conds = append(conds, "r.path LIKE ?")
		args = append(args, "%"+f.Path+"%")
	}
	if f.VHost != "" {
		conds = append(conds, "r.vhost LIKE ?")
		args = append(args, "%"+f.VHost+"%")
	}
	if f.RefererHost != "" {
		conds = append(conds, "r.referer_host LIKE ?")
		args = append(args, "%"+f.RefererHost+"%")
	}
	if f.Method != "" {
		conds = append(conds, "r.method = ?")
		args = append(args, strings.ToUpper(f.Method))
	}
	if f.Status > 0 {
		conds = append(conds, "r.status = ?")
		args = append(args, f.Status)
	}
	switch strings.ToLower(f.StatusClass) {
	case "2xx":
		conds = append(conds, "r.status >= 200 AND r.status < 300")
	case "3xx":
		conds = append(conds, "r.status >= 300 AND r.status < 400")
	case "4xx":
		conds = append(conds, "r.status >= 400 AND r.status < 500")
	case "5xx":
		conds = append(conds, "r.status >= 500 AND r.status < 600")
	case "err", "error", "errors", "4xx+5xx":
		conds = append(conds, "r.status >= 400")
	}
	if f.OS != "" {
		conds = append(conds, "r.os = ?")
		args = append(args, f.OS)
	}
	if f.Browser != "" {
		conds = append(conds, "r.browser = ?")
		args = append(args, f.Browser)
	}
	if f.ClientType != "" {
		conds = append(conds, "r.client_type = ?")
		args = append(args, f.ClientType)
	}
	if f.BotName != "" {
		conds = append(conds, "r.bot_name LIKE ?")
		args = append(args, "%"+f.BotName+"%")
	}
	if f.CountryCode != "" {
		conds = append(conds, "UPPER(COALESCE(g.country_code, '')) = ?")
		args = append(args, strings.ToUpper(f.CountryCode))
	}
	if f.NetworkType != "" {
		conds = append(conds, "COALESCE(g.network_type, 'unknown') = ?")
		args = append(args, f.NetworkType)
	}
	if f.Query != "" {
		conds = append(conds, "r.query LIKE ?")
		args = append(args, "%"+f.Query+"%")
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		conds = append(conds, "(r.path LIKE ? OR r.query LIKE ? OR r.vhost LIKE ? OR r.ip LIKE ? OR r.user_agent LIKE ? OR r.referer LIKE ?)")
		args = append(args, like, like, like, like, like, like)
	}

	// Exclude filters
	for _, v := range f.ExcludeServerIDs {
		conds = append(conds, "r.server_id != ?")
		args = append(args, v)
	}
	for _, v := range f.ExcludeIP {
		conds = append(conds, "r.ip NOT LIKE ?")
		args = append(args, "%"+v+"%")
	}
	for _, v := range f.ExcludePath {
		conds = append(conds, "r.path NOT LIKE ?")
		args = append(args, "%"+v+"%")
	}
	for _, v := range f.ExcludeVHost {
		conds = append(conds, "r.vhost NOT LIKE ?")
		args = append(args, "%"+v+"%")
	}
	for _, v := range f.ExcludeRefererHost {
		conds = append(conds, "r.referer_host NOT LIKE ?")
		args = append(args, "%"+v+"%")
	}
	for _, v := range f.ExcludeMethod {
		conds = append(conds, "r.method != ?")
		args = append(args, strings.ToUpper(v))
	}
	for _, v := range f.ExcludeStatus {
		conds = append(conds, "r.status != ?")
		args = append(args, v)
	}
	for _, v := range f.ExcludeOS {
		conds = append(conds, "r.os != ?")
		args = append(args, v)
	}
	for _, v := range f.ExcludeBrowser {
		conds = append(conds, "r.browser != ?")
		args = append(args, v)
	}
	for _, v := range f.ExcludeClientType {
		conds = append(conds, "r.client_type != ?")
		args = append(args, v)
	}
	for _, v := range f.ExcludeBotName {
		conds = append(conds, "r.bot_name NOT LIKE ?")
		args = append(args, "%"+v+"%")
	}
	for _, v := range f.ExcludeCountryCode {
		conds = append(conds, "UPPER(COALESCE(g.country_code, '')) != ?")
		args = append(args, strings.ToUpper(v))
	}
	for _, v := range f.ExcludeNetworkType {
		conds = append(conds, "COALESCE(g.network_type, 'unknown') != ?")
		args = append(args, v)
	}

	if len(conds) > 0 {
		whereClause = " WHERE " + strings.Join(conds, " AND ")
	}
	return joinClause, whereClause, args
}

// QueryRequests returns paginated, enriched request records matching f.
func (s *Store) QueryRequests(f QueryFilter) (*QueryResult, error) {
	join, where, args := buildWhere(f)

	var total int64
	if err := s.rdb.QueryRow("SELECT COUNT(*) FROM requests r"+join+where, args...).Scan(&total); err != nil {
		return nil, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	q := `SELECT r.id, r.server_id, COALESCE(s.name, r.server_id), r.source_id, r.ts_unix,
		r.ip, r.method, r.vhost, r.path, r.query, r.protocol, r.status, r.body_bytes, r.req_time_ms,
		r.referer, r.referer_host, r.user_agent, r.os, r.browser, r.client_type, r.bot_name,
		COALESCE(g.country_code, ''), COALESCE(g.country, ''), COALESCE(g.asn, 0), COALESCE(g.org, ''), COALESCE(g.network_type, 'unknown')
		FROM requests r
		LEFT JOIN servers s ON r.server_id = s.id
		LEFT JOIN ip_intel g ON r.ip = g.ip` + where + ` ORDER BY r.ts_unix DESC, r.id DESC LIMIT ? OFFSET ?`

	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.rdb.Query(q, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RequestRow, 0, limit)
	for rows.Next() {
		var r RequestRow
		if err := rows.Scan(
			&r.ID, &r.ServerID, &r.ServerName, &r.SourceID, &r.TimestampUnix,
			&r.IP, &r.Method, &r.VHost, &r.Path, &r.Query, &r.Protocol, &r.Status, &r.BodyBytes, &r.RequestTimeMs,
			&r.Referer, &r.RefererHost, &r.UserAgent, &r.OS, &r.Browser, &r.ClientType, &r.BotName,
			&r.CountryCode, &r.Country, &r.ASN, &r.Org, &r.NetworkType,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &QueryResult{Total: total, Rows: out}, nil
}

// chooseBucketSeconds selects a readable time-series bucket size based on data span.
func chooseBucketSeconds(minTS, maxTS int64) int64 {
	span := maxTS - minTS
	switch {
	case span <= 2*3600:
		return 60 // 1 min
	case span <= 12*3600:
		return 300 // 5 min
	case span <= 48*3600:
		return 1800 // 30 min
	case span <= 14*86400:
		return 3600 // 1 hour
	default:
		return 86400 // 1 day
	}
}

// Stats returns comprehensive multi-server overview and attribution metrics.
func (s *Store) Stats(f QueryFilter) (*StatsResult, error) {
	join, where, args := buildWhere(f)
	res := &StatsResult{
		TimeSeries:      []TimeBucket{},
		ByServer:        []ServerCountItem{},
		TopPaths:        []CountItem{},
		TopVHosts:       []CountItem{},
		TopReferers:     []CountItem{},
		TopIPs:          []IPCountItem{},
		TopStatuses:     []CountItem{},
		TopOS:           []CountItem{},
		TopBrowsers:     []CountItem{},
		TopClientTypes:  []CountItem{},
		TopBots:         []CountItem{},
		TopCountries:    []CountItem{},
		TopNetworkTypes: []CountItem{},
		TopOrgs:         []CountItem{},
	}

	var minTS, maxTS int64
	err := s.rdb.QueryRow(`
		SELECT COUNT(*),
		       COUNT(DISTINCT r.ip),
		       COALESCE(SUM(r.body_bytes), 0),
		       COALESCE(SUM(CASE WHEN r.status >= 400 THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN r.client_type != 'human' AND r.client_type != 'empty' THEN 1 ELSE 0 END), 0),
		       COALESCE(AVG(CASE WHEN r.req_time_ms > 0 THEN r.req_time_ms END), 0),
		       COALESCE(MIN(r.ts_unix), 0),
		       COALESCE(MAX(r.ts_unix), 0)
		FROM requests r`+join+where, args...).Scan(
		&res.TotalRequests, &res.UniqueIPs, &res.TotalBytes,
		&res.ErrorCount, &res.BotCount, &res.AvgReqTimeMs, &minTS, &maxTS,
	)
	if err != nil {
		return nil, err
	}

	res.RangeEarliestUnix = minTS
	res.RangeLatestUnix = maxTS

	corpusFilter := QueryFilter{ServerIDs: f.ServerIDs, ExcludeServerIDs: f.ExcludeServerIDs}
	_, cWhere, cArgs := buildWhere(corpusFilter)
	_ = s.rdb.QueryRow(`SELECT COUNT(*), COALESCE(MIN(r.ts_unix), 0), COALESCE(MAX(r.ts_unix), 0) FROM requests r`+cWhere, cArgs...).Scan(
		&res.CorpusTotal, &res.CorpusEarliestUnix, &res.CorpusLatestUnix,
	)

	if res.TotalRequests == 0 {
		res.BucketSeconds = 3600
		return res, nil
	}

	// Time series
	startRef, endRef := minTS, maxTS
	if f.StartUnix > 0 {
		startRef = f.StartUnix
	}
	if f.EndUnix > 0 {
		endRef = f.EndUnix
	}
	bucketSec := chooseBucketSeconds(startRef, endRef)
	res.BucketSeconds = bucketSec

	tsRows, err := s.rdb.Query(fmt.Sprintf(`
		SELECT (r.ts_unix / %d) * %d AS b,
		       COUNT(*) AS c,
		       SUM(CASE WHEN r.status >= 400 THEN 1 ELSE 0 END) AS ec,
		       SUM(CASE WHEN r.client_type != 'human' AND r.client_type != 'empty' THEN 1 ELSE 0 END) AS bc
		FROM requests r%s%s
		GROUP BY b
		ORDER BY b ASC
		LIMIT 360`, bucketSec, bucketSec, join, where), args...)
	if err != nil {
		return nil, err
	}
	for tsRows.Next() {
		var tb TimeBucket
		if err := tsRows.Scan(&tb.BucketUnix, &tb.Count, &tb.ErrorCount, &tb.BotCount); err != nil {
			tsRows.Close()
			return nil, err
		}
		res.TimeSeries = append(res.TimeSeries, tb)
	}
	tsRows.Close()

	// By server breakdown
	srvRows, err := s.rdb.Query(`
		SELECT r.server_id, COALESCE(s.name, r.server_id), COUNT(*) AS c,
		       COALESCE(SUM(r.body_bytes), 0),
		       SUM(CASE WHEN r.status >= 400 THEN 1 ELSE 0 END)
		FROM requests r
		LEFT JOIN servers s ON r.server_id = s.id`+join+where+`
		GROUP BY r.server_id
		ORDER BY c DESC`, args...)
	if err != nil {
		return nil, err
	}
	for srvRows.Next() {
		var it ServerCountItem
		if err := srvRows.Scan(&it.ServerID, &it.ServerName, &it.Count, &it.Bytes, &it.ErrorCount); err != nil {
			srvRows.Close()
			return nil, err
		}
		res.ByServer = append(res.ByServer, it)
	}
	srvRows.Close()

	// Top dimensions
	if res.TopPaths, err = s.topCol("r.path", join, where, args, "", 15); err != nil {
		return nil, err
	}
	if res.TopVHosts, err = s.topCol("r.vhost", join, where, args, "r.vhost <> ''", 15); err != nil {
		return nil, err
	}
	if res.TopReferers, err = s.topCol("r.referer_host", join, where, args, "r.referer_host <> ''", 15); err != nil {
		return nil, err
	}
	if res.TopStatuses, err = s.topCol("CAST(r.status AS TEXT)", join, where, args, "", 12); err != nil {
		return nil, err
	}
	if res.TopOS, err = s.topCol("r.os", join, where, args, "r.os <> ''", 10); err != nil {
		return nil, err
	}
	if res.TopBrowsers, err = s.topCol("r.browser", join, where, args, "r.browser <> ''", 10); err != nil {
		return nil, err
	}
	if res.TopClientTypes, err = s.topCol("r.client_type", join, where, args, "", 10); err != nil {
		return nil, err
	}
	if res.TopBots, err = s.topCol("r.bot_name", join, where, args, "r.bot_name <> ''", 15); err != nil {
		return nil, err
	}

	// Top IPs enriched with ip_intel
	ipRows, err := s.rdb.Query(`
		SELECT r.ip, COUNT(*) AS c, COALESCE(SUM(r.body_bytes), 0),
		       COALESCE(g.country_code, ''), COALESCE(g.country, ''),
		       COALESCE(g.asn, 0), COALESCE(g.org, ''), COALESCE(g.network_type, 'unknown'),
		       MAX(r.client_type)
		FROM requests r
		LEFT JOIN ip_intel g ON r.ip = g.ip`+where+`
		GROUP BY r.ip
		ORDER BY c DESC
		LIMIT 20`, args...)
	if err != nil {
		return nil, err
	}
	for ipRows.Next() {
		var it IPCountItem
		if err := ipRows.Scan(&it.IP, &it.Count, &it.Bytes, &it.CountryCode, &it.Country, &it.ASN, &it.Org, &it.NetworkType, &it.ClientType); err != nil {
			ipRows.Close()
			return nil, err
		}
		res.TopIPs = append(res.TopIPs, it)
	}
	ipRows.Close()

	// Geo / Network / Org attribution breakdowns
	intelJoin := " LEFT JOIN ip_intel g ON r.ip = g.ip"
	if res.TopCountries, err = s.topColExtra("COALESCE(NULLIF(g.country, ''), 'Unknown')", "COALESCE(g.country_code, '')", intelJoin, where, args, "", 15); err != nil {
		return nil, err
	}
	if res.TopNetworkTypes, err = s.topCol("COALESCE(NULLIF(g.network_type, ''), 'unknown')", intelJoin, where, args, "", 10); err != nil {
		return nil, err
	}
	if res.TopOrgs, err = s.topColExtra("g.org", "CASE WHEN g.asn > 0 THEN 'AS' || g.asn ELSE '' END", intelJoin, where, args, "g.org <> ''", 15); err != nil {
		return nil, err
	}

	return res, nil
}

func (s *Store) topCol(expr, join, where string, args []any, extraCond string, limit int) ([]CountItem, error) {
	clause := combineWhere(where, extraCond)
	q := fmt.Sprintf("SELECT %s AS k, COUNT(*) AS c FROM requests r%s%s GROUP BY k ORDER BY c DESC LIMIT ?", expr, join, clause)
	qArgs := append(append([]any{}, args...), limit)
	rows, err := s.rdb.Query(q, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CountItem{}
	for rows.Next() {
		var it CountItem
		if err := rows.Scan(&it.Name, &it.Count); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) topColExtra(expr, extraExpr, join, where string, args []any, extraCond string, limit int) ([]CountItem, error) {
	clause := combineWhere(where, extraCond)
	q := fmt.Sprintf("SELECT %s AS k, MAX(%s), COUNT(*) AS c FROM requests r%s%s GROUP BY k ORDER BY c DESC LIMIT ?", expr, extraExpr, join, clause)
	qArgs := append(append([]any{}, args...), limit)
	rows, err := s.rdb.Query(q, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CountItem{}
	for rows.Next() {
		var it CountItem
		if err := rows.Scan(&it.Name, &it.Extra, &it.Count); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func combineWhere(where, extra string) string {
	if extra == "" {
		return where
	}
	if where == "" {
		return " WHERE " + extra
	}
	return where + " AND " + extra
}

// GeoAggregate returns per-country counts, bandwidth, bot/error shares, and coordinates for the 3D globe.
func (s *Store) GeoAggregate(f QueryFilter) ([]GeoCountItem, error) {
	_, where, args := buildWhere(f)
	clause := combineWhere(where, "g.status = 'ok' AND g.country_code <> ''")
	rows, err := s.rdb.Query(`
		SELECT g.country_code, MAX(g.country), AVG(g.lat), AVG(g.lon),
		       COUNT(*) AS c,
		       COUNT(DISTINCT r.ip),
		       COALESCE(SUM(r.body_bytes), 0),
		       SUM(CASE WHEN r.status >= 400 THEN 1 ELSE 0 END),
		       SUM(CASE WHEN r.client_type != 'human' AND r.client_type != 'empty' THEN 1 ELSE 0 END)
		FROM requests r
		JOIN ip_intel g ON r.ip = g.ip`+clause+`
		GROUP BY g.country_code
		ORDER BY c DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GeoCountItem{}
	for rows.Next() {
		var it GeoCountItem
		if err := rows.Scan(&it.CountryCode, &it.Country, &it.Lat, &it.Lon, &it.Count, &it.UniqueIPs, &it.Bytes, &it.ErrorCount, &it.BotCount); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// GeoPrivateRequests counts requests in filter f originating from private/loopback/LAN IPs.
func (s *Store) GeoPrivateRequests(f QueryFilter) (int64, error) {
	_, where, args := buildWhere(f)
	clause := combineWhere(where, "g.status = 'private'")
	var count int64
	err := s.rdb.QueryRow(`
		SELECT COUNT(*)
		FROM requests r
		JOIN ip_intel g ON r.ip = g.ip`+clause, args...).Scan(&count)
	return count, err
}

// GeoCities returns top resolved cities/regions with coordinates for fine-grained 3D globe beacons.
func (s *Store) GeoCities(f QueryFilter, limit int) ([]CityCountItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	_, where, args := buildWhere(f)
	clause := combineWhere(where, "g.status = 'ok' AND g.country_code <> ''")
	qArgs := append(append([]any{}, args...), limit)
	rows, err := s.rdb.Query(`
		SELECT g.country_code, MAX(g.country), COALESCE(g.region, ''), COALESCE(g.city, ''),
		       AVG(g.lat), AVG(g.lon), COUNT(*) AS c, COUNT(DISTINCT r.ip)
		FROM requests r
		JOIN ip_intel g ON r.ip = g.ip`+clause+`
		GROUP BY g.country_code, g.region, g.city
		ORDER BY c DESC
		LIMIT ?`, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CityCountItem{}
	for rows.Next() {
		var it CityCountItem
		if err := rows.Scan(&it.CountryCode, &it.Country, &it.Region, &it.City, &it.Lat, &it.Lon, &it.Count, &it.UniqueIPs); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// GeoCountryDetail returns full distribution breakdown for a specific country code.
func (s *Store) GeoCountryDetail(f QueryFilter, countryCode string) (*GeoDetailResult, error) {
	cc := strings.ToUpper(strings.TrimSpace(countryCode))
	if cc == "" {
		return nil, fmt.Errorf("country code is required")
	}
	f.CountryCode = cc
	stats, err := s.Stats(f)
	if err != nil {
		return nil, err
	}
	cities, err := s.GeoCities(f, 20)
	if err != nil {
		return nil, err
	}
	countryName := cc
	if len(cities) > 0 && cities[0].Country != "" {
		countryName = cities[0].Country
	} else if len(stats.TopCountries) > 0 && stats.TopCountries[0].Name != "" {
		countryName = stats.TopCountries[0].Name
	}
	topIPs := stats.TopIPs
	if len(topIPs) > 10 {
		topIPs = topIPs[:10]
	}
	topPaths := stats.TopPaths
	if len(topPaths) > 10 {
		topPaths = topPaths[:10]
	}
	return &GeoDetailResult{
		CountryCode:    cc,
		Country:        countryName,
		TotalRequests:  stats.TotalRequests,
		UniqueIPs:      stats.UniqueIPs,
		TotalBytes:     stats.TotalBytes,
		ErrorCount:     stats.ErrorCount,
		BotCount:       stats.BotCount,
		Cities:         cities,
		ByServer:       stats.ByServer,
		TopClientTypes: stats.TopClientTypes,
		TopOrgs:        stats.TopOrgs,
		TopPaths:       topPaths,
		TopIPs:         topIPs,
	}, nil
}

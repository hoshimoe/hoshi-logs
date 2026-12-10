// Package storage implements multi-server SQLite persistence for servers,
// log sources, incremental file cursors, normalized requests, IP attribution,
// sync run history, and application settings.
package storage

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
	_ "modernc.org/sqlite"
)

// FingerprintSize is the leading byte count recorded per file for rotation detection.
const FingerprintSize = 64

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// Transport types for a server.
const (
	TransportSSH   = "ssh"
	TransportLocal = "local"
)

// ReadMode controls how remote logs are fetched over SSH.
const (
	ReadModeAuto = "auto" // Try SFTP first; fall back to SSH exec if permission denied or sudo enabled
	ReadModeSFTP = "sftp"
	ReadModeExec = "exec"
)

// HostKeyPolicy controls SSH host-key verification behavior.
const (
	HostKeyStrict   = "strict"
	HostKeyTOFU     = "tofu"
	HostKeyInsecure = "insecure"
)

// Server represents a remote SSH host or local log host.
type Server struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	GroupName         string `json:"group_name"`
	Transport         string `json:"transport"`          // ssh | local
	SSHAlias          string `json:"ssh_alias"`          // optional Host alias from ~/.ssh/config
	Host              string `json:"host"`               // hostname or IP
	Port              int    `json:"port"`               // default 22
	Username          string `json:"username"`           // SSH username
	IdentityFile      string `json:"identity_file"`      // optional private key path
	ProxyJump         string `json:"proxy_jump"`         // optional bastion jump host
	HostKeyPolicy     string `json:"host_key_policy"`    // strict | tofu | insecure
	PinnedFingerprint string `json:"pinned_fingerprint"` // SHA256:... pinned host key
	ReadMode          string `json:"read_mode"`          // auto | sftp | exec
	UseSudo           bool   `json:"use_sudo"`           // use sudo -n for exec reads
	Enabled           bool   `json:"enabled"`            // participate in periodic/bulk sync
	PollIntervalSec   int    `json:"poll_interval_sec"`  // 0 = manual only
	LiveTail          bool   `json:"live_tail"`          // auto-tail when running
	LastSyncAt        int64  `json:"last_sync_at"`       // UTC unix seconds
	LastStatus        string `json:"last_status"`        // idle | syncing | tailing | ok | error
	LastError         string `json:"last_error"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`

	Sources      []LogSource `json:"sources,omitempty"`
	RequestCount int64       `json:"request_count,omitempty"`
}

// LogSource represents a log file or directory glob on a Server.
type LogSource struct {
	ID             string              `json:"id"`
	ServerID       string              `json:"server_id"`
	Name           string              `json:"name"`
	Path           string              `json:"path"`                    // remote or local file or dir path
	GlobPattern    string              `json:"glob_pattern"`            // optional basename glob when Path is a directory
	ExcludePaths   string              `json:"exclude_paths,omitempty"` // comma-separated request paths/prefixes to ignore at ingest (e.g. "/healthz, /metrics")
	Recursive      bool                `json:"recursive"`               // recursively scan subdirectories when Path is a directory
	Format         parser.FormatConfig `json:"format"`
	ReadCompressed bool                `json:"read_compressed"` // one-shot read .gz / .bz2 / .xz archives
	Enabled        bool                `json:"enabled"`
	CreatedAt      int64               `json:"created_at"`
	UpdatedAt      int64               `json:"updated_at"`
}

// FileCursor tracks per-server, per-source, per-file incremental read progress.
type FileCursor struct {
	ServerID    string
	SourceID    string
	RemotePath  string
	Inode       uint64
	Size        int64
	Offset      int64
	MTimeUnix   int64
	Fingerprint []byte
	Completed   bool
	UpdatedAt   int64
}

// SyncRun records one synchronization execution for diagnostics & history.
type SyncRun struct {
	ID           int64  `json:"id"`
	ServerID     string `json:"server_id"`
	ServerName   string `json:"server_name,omitempty"`
	SourceID     string `json:"source_id"`
	Trigger      string `json:"trigger"` // manual | poll | tail | cli
	StartedAt    int64  `json:"started_at"`
	FinishedAt   int64  `json:"finished_at"`
	FilesScanned int    `json:"files_scanned"`
	BytesRead    int64  `json:"bytes_read"`
	LinesParsed  int    `json:"lines_parsed"`
	LinesSkipped int    `json:"lines_skipped"`
	RowsInserted int    `json:"rows_inserted"`
	Status       string `json:"status"` // ok | error
	Error        string `json:"error"`
}

// AppSettings holds global application preferences persisted in SQLite.
type AppSettings struct {
	RetentionDays   int      `json:"retention_days"` // 0 = keep forever
	GeoMode         string   `json:"geo_mode"`       // off | mmdb | online | hybrid
	CityMMDBPath    string   `json:"mmdb_city_path"`
	ASNMMDBPath     string   `json:"mmdb_asn_path"`
	AutoUpdateMMDB  bool     `json:"auto_update_mmdb"` // auto-download & monthly refresh free DB-IP Lite MMDBs
	GeoEndpoint     string   `json:"geo_endpoint"`
	DefaultPollSec  int      `json:"default_poll_sec"`   // default polling interval for new servers
	AutoSyncOnStart bool     `json:"auto_sync_on_start"` // trigger sync on launch
	SyncOnFocus     bool     `json:"sync_on_focus"`      // automatically pull incremental logs when window regains focus
	SSHConfigPath   string   `json:"ssh_config_path"`    // override ~/.ssh/config if set
	KnownHostsPath  string   `json:"known_hosts_path"`   // override ~/.ssh/known_hosts if set
	Keywords        []string `json:"keywords"`           // optional highlight/track keywords
}

// DefaultSettings returns sensible local-first defaults.
func DefaultSettings() AppSettings {
	return AppSettings{
		RetentionDays:   365,
		GeoMode:         geo.ModeHybrid,
		AutoUpdateMMDB:  true,
		GeoEndpoint:     geo.DefaultOnlineEndpoint,
		DefaultPollSec:  0, // manual-first for local tool; user can enable periodic polling per server
		AutoSyncOnStart: false,
		SyncOnFocus:     true,
		Keywords:        []string{},
	}
}

// Store wraps the SQLite database connection with a dedicated single-writer pool (db)
// and a concurrent WAL reader pool (rdb) so heavy analytics queries never stall log ingestion.
type Store struct {
	db  *sql.DB
	rdb *sql.DB
}

// New opens or creates a SQLite database at dbPath and applies migrations.
func New(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return nil, fmt.Errorf("create db dir: %w", err)
			}
		}
	}

	dsn := dbPath + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=cache_size(-32000)&_pragma=temp_store(MEMORY)"
	if dbPath == ":memory:" {
		dsn = "file::memory:?cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite supports a single writer at a time; pinning the write pool to 1 connection prevents SQLITE_BUSY under multi-server goroutines.
	db.SetMaxOpenConns(1)

	s := &Store{db: db, rdb: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}

	if dbPath != ":memory:" {
		readDSN := dbPath + "?_pragma=query_only(ON)&_pragma=busy_timeout(5000)&_pragma=cache_size(-32000)&_pragma=temp_store(MEMORY)"
		rdb, err := sql.Open("sqlite", readDSN)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("open sqlite reader pool: %w", err)
		}
		rdb.SetMaxOpenConns(4)
		rdb.SetMaxIdleConns(4)
		s.rdb = rdb
	}
	return s, nil
}

// Close closes the underlying database connection pools.
func (s *Store) Close() error {
	var firstErr error
	if s.rdb != nil && s.rdb != s.db {
		if err := s.rdb.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if s.db != nil {
		if err := s.db.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// DB exposes the raw *sql.DB for advanced testing.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS servers (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			group_name TEXT NOT NULL DEFAULT '',
			transport TEXT NOT NULL DEFAULT 'ssh',
			ssh_alias TEXT NOT NULL DEFAULT '',
			host TEXT NOT NULL DEFAULT '',
			port INTEGER NOT NULL DEFAULT 22,
			username TEXT NOT NULL DEFAULT '',
			identity_file TEXT NOT NULL DEFAULT '',
			proxy_jump TEXT NOT NULL DEFAULT '',
			host_key_policy TEXT NOT NULL DEFAULT 'tofu',
			pinned_fingerprint TEXT NOT NULL DEFAULT '',
			read_mode TEXT NOT NULL DEFAULT 'auto',
			use_sudo INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			poll_interval_sec INTEGER NOT NULL DEFAULT 0,
			live_tail INTEGER NOT NULL DEFAULT 0,
			last_sync_at INTEGER NOT NULL DEFAULT 0,
			last_status TEXT NOT NULL DEFAULT 'idle',
			last_error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS log_sources (
			id TEXT PRIMARY KEY,
			server_id TEXT NOT NULL,
			name TEXT NOT NULL,
			path TEXT NOT NULL,
			glob_pattern TEXT NOT NULL DEFAULT '',
			exclude_paths TEXT NOT NULL DEFAULT '',
			recursive INTEGER NOT NULL DEFAULT 0,
			format_engine TEXT NOT NULL DEFAULT 'auto',
			format_preset TEXT NOT NULL DEFAULT '',
			format_pattern TEXT NOT NULL DEFAULT '',
			read_compressed INTEGER NOT NULL DEFAULT 1,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			FOREIGN KEY (server_id) REFERENCES servers(id) ON DELETE CASCADE
		);
		CREATE INDEX IF NOT EXISTS idx_log_sources_server ON log_sources(server_id);

		CREATE TABLE IF NOT EXISTS file_cursors (
			server_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			remote_path TEXT NOT NULL,
			inode INTEGER NOT NULL DEFAULT 0,
			size INTEGER NOT NULL DEFAULT 0,
			offset INTEGER NOT NULL DEFAULT 0,
			mtime_unix INTEGER NOT NULL DEFAULT 0,
			fingerprint BLOB NOT NULL DEFAULT x'',
			completed INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (server_id, source_id, remote_path),
			FOREIGN KEY (source_id) REFERENCES log_sources(id) ON DELETE CASCADE
		);

		CREATE TABLE IF NOT EXISTS requests (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			server_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			ts_unix INTEGER NOT NULL,
			ip TEXT NOT NULL,
			method TEXT NOT NULL,
			vhost TEXT NOT NULL DEFAULT '',
			path TEXT NOT NULL,
			query TEXT NOT NULL DEFAULT '',
			protocol TEXT NOT NULL DEFAULT '',
			status INTEGER NOT NULL,
			body_bytes INTEGER NOT NULL DEFAULT 0,
			req_time_ms INTEGER NOT NULL DEFAULT 0,
			referer TEXT NOT NULL DEFAULT '',
			referer_host TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			os TEXT NOT NULL DEFAULT '',
			browser TEXT NOT NULL DEFAULT '',
			client_type TEXT NOT NULL DEFAULT 'human',
			bot_name TEXT NOT NULL DEFAULT '',
			stream_path TEXT NOT NULL DEFAULT '',
			dedup_hash BLOB NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_requests_ts ON requests(ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_server_ts ON requests(server_id, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_source_ts ON requests(source_id, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_ip_ts ON requests(ip, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_status_ts ON requests(status, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_vhost_ts ON requests(vhost, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_client_ts ON requests(client_type, ts_unix DESC);
		CREATE INDEX IF NOT EXISTS idx_requests_server_hop ON requests(server_id, ts_unix, method, path, status);

		CREATE TABLE IF NOT EXISTS ip_intel (
			ip TEXT PRIMARY KEY,
			country_code TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			region TEXT NOT NULL DEFAULT '',
			city TEXT NOT NULL DEFAULT '',
			lat REAL NOT NULL DEFAULT 0,
			lon REAL NOT NULL DEFAULT 0,
			asn INTEGER NOT NULL DEFAULT 0,
			org TEXT NOT NULL DEFAULT '',
			network_type TEXT NOT NULL DEFAULT 'unknown',
			provider TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'ok',
			updated_at INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_ip_intel_country ON ip_intel(country_code);
		CREATE INDEX IF NOT EXISTS idx_ip_intel_net ON ip_intel(network_type);

		CREATE TABLE IF NOT EXISTS sync_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			server_id TEXT NOT NULL,
			source_id TEXT NOT NULL DEFAULT '',
			trigger TEXT NOT NULL DEFAULT 'manual',
			started_at INTEGER NOT NULL,
			finished_at INTEGER NOT NULL DEFAULT 0,
			files_scanned INTEGER NOT NULL DEFAULT 0,
			bytes_read INTEGER NOT NULL DEFAULT 0,
			lines_parsed INTEGER NOT NULL DEFAULT 0,
			lines_skipped INTEGER NOT NULL DEFAULT 0,
			rows_inserted INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'ok',
			error TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS idx_sync_runs_server ON sync_runs(server_id, started_at DESC);

		CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		);
	`)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(`ALTER TABLE log_sources ADD COLUMN recursive INTEGER NOT NULL DEFAULT 0`)
	_, _ = s.db.Exec(`ALTER TABLE log_sources ADD COLUMN exclude_paths TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE requests ADD COLUMN stream_path TEXT NOT NULL DEFAULT ''`)

	// Upgrade per-source unique index to per-server unique index (same-host dedup across overlapping sources,
	// while keeping cross-host reverse proxy logs completely independent).
	var hasServerDedup int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_requests_server_dedup'`).Scan(&hasServerDedup)
	if hasServerDedup == 0 {
		// Safely drop any existing exact (server_id, dedup_hash) duplicates before creating the unique index.
		_, _ = s.db.Exec(`
			DELETE FROM requests
			WHERE id NOT IN (
				SELECT MIN(id) FROM requests GROUP BY server_id, dedup_hash
			)`)
		_, _ = s.db.Exec(`DROP INDEX IF EXISTS idx_requests_dedup`)
		if _, err := s.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_requests_server_dedup ON requests(server_id, dedup_hash)`); err != nil {
			return err
		}
	}
	return nil
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// --- Settings ---

func (s *Store) GetSettings() (AppSettings, error) {
	def := DefaultSettings()
	var raw string
	err := s.rdb.QueryRow(`SELECT value FROM settings WHERE key = 'app'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return def, err
	}
	if err := json.Unmarshal([]byte(raw), &def); err != nil {
		return DefaultSettings(), err
	}
	if def.Keywords == nil {
		def.Keywords = []string{}
	}
	if def.GeoMode == "" {
		def.GeoMode = geo.ModeHybrid
	}
	if def.GeoEndpoint == "" {
		def.GeoEndpoint = geo.DefaultOnlineEndpoint
	}
	return def, nil
}

func (s *Store) SaveSettings(cfg AppSettings) error {
	if cfg.Keywords == nil {
		cfg.Keywords = []string{}
	}
	blob, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO settings (key, value, updated_at) VALUES ('app', ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		string(blob), time.Now().UTC().Unix(),
	)
	return err
}

// --- Servers & Log Sources ---

func normalizeServer(srv *Server) {
	if srv.ID == "" {
		srv.ID = newID("srv")
	}
	if srv.Transport == "" {
		srv.Transport = TransportSSH
	}
	if srv.Port <= 0 && srv.Transport == TransportSSH {
		srv.Port = 22
	}
	if srv.HostKeyPolicy == "" {
		srv.HostKeyPolicy = HostKeyTOFU
	}
	if srv.ReadMode == "" {
		srv.ReadMode = ReadModeAuto
	}
	if srv.LastStatus == "" {
		srv.LastStatus = "idle"
	}
}

func (s *Store) CreateServer(srv Server) (Server, error) {
	normalizeServer(&srv)
	now := time.Now().UTC().Unix()
	srv.CreatedAt = now
	srv.UpdatedAt = now
	_, err := s.db.Exec(`
		INSERT INTO servers (
			id, name, group_name, transport, ssh_alias, host, port, username,
			identity_file, proxy_jump, host_key_policy, pinned_fingerprint,
			read_mode, use_sudo, enabled, poll_interval_sec, live_tail,
			last_sync_at, last_status, last_error, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		srv.ID, srv.Name, srv.GroupName, srv.Transport, srv.SSHAlias, srv.Host, srv.Port, srv.Username,
		srv.IdentityFile, srv.ProxyJump, srv.HostKeyPolicy, srv.PinnedFingerprint,
		srv.ReadMode, boolToInt(srv.UseSudo), boolToInt(srv.Enabled), srv.PollIntervalSec, boolToInt(srv.LiveTail),
		srv.LastSyncAt, srv.LastStatus, srv.LastError, srv.CreatedAt, srv.UpdatedAt,
	)
	if err != nil {
		return Server{}, err
	}
	for i := range srv.Sources {
		srv.Sources[i].ServerID = srv.ID
		created, err := s.CreateSource(srv.Sources[i])
		if err != nil {
			return srv, err
		}
		srv.Sources[i] = created
	}
	return srv, nil
}

func (s *Store) UpdateServer(srv Server) (Server, error) {
	if srv.ID == "" {
		return Server{}, fmt.Errorf("server id is required")
	}
	normalizeServer(&srv)
	srv.UpdatedAt = time.Now().UTC().Unix()
	res, err := s.db.Exec(`
		UPDATE servers SET
			name = ?, group_name = ?, transport = ?, ssh_alias = ?, host = ?, port = ?,
			username = ?, identity_file = ?, proxy_jump = ?, host_key_policy = ?,
			pinned_fingerprint = ?, read_mode = ?, use_sudo = ?, enabled = ?,
			poll_interval_sec = ?, live_tail = ?, updated_at = ?
		WHERE id = ?`,
		srv.Name, srv.GroupName, srv.Transport, srv.SSHAlias, srv.Host, srv.Port,
		srv.Username, srv.IdentityFile, srv.ProxyJump, srv.HostKeyPolicy,
		srv.PinnedFingerprint, srv.ReadMode, boolToInt(srv.UseSudo), boolToInt(srv.Enabled),
		srv.PollIntervalSec, boolToInt(srv.LiveTail), srv.UpdatedAt, srv.ID,
	)
	if err != nil {
		return Server{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Server{}, ErrNotFound
	}
	return s.GetServer(srv.ID)
}

// RenameServerGroup renames or merges all servers belonging to `from` into `to`.
// Passing from="__ungrouped__" or "" updates currently ungrouped servers.
func (s *Store) RenameServerGroup(from, to string) (int64, error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	now := time.Now().UTC().Unix()
	var res sql.Result
	var err error
	if from == "" || from == "__ungrouped__" {
		res, err = s.db.Exec(`UPDATE servers SET group_name = ?, updated_at = ? WHERE TRIM(group_name) = ''`, to, now)
	} else {
		res, err = s.db.Exec(`UPDATE servers SET group_name = ?, updated_at = ? WHERE LOWER(TRIM(group_name)) = LOWER(?)`, to, now, from)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *Store) UpdateServerStatus(id, status, lastErr string, syncTime int64) error {
	if syncTime > 0 {
		_, err := s.db.Exec(
			`UPDATE servers SET last_status = ?, last_error = ?, last_sync_at = ?, updated_at = ? WHERE id = ?`,
			status, lastErr, syncTime, time.Now().UTC().Unix(), id,
		)
		return err
	}
	_, err := s.db.Exec(
		`UPDATE servers SET last_status = ?, last_error = ?, updated_at = ? WHERE id = ?`,
		status, lastErr, time.Now().UTC().Unix(), id,
	)
	return err
}

// ResetStaleSyncing recovers any server left in last_status='syncing' after an unclean shutdown.
func (s *Store) ResetStaleSyncing() error {
	_, err := s.db.Exec(`
		UPDATE servers
		SET last_status = CASE WHEN last_sync_at > 0 THEN 'ok' ELSE 'idle' END,
		    updated_at = ?
		WHERE last_status = 'syncing'`,
		time.Now().UTC().Unix(),
	)
	return err
}

func (s *Store) PinServerFingerprint(id, fingerprint string) error {
	res, err := s.db.Exec(
		`UPDATE servers SET pinned_fingerprint = ?, updated_at = ? WHERE id = ?`,
		fingerprint, time.Now().UTC().Unix(), id,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteServer(id string, purgeRequests bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if purgeRequests {
		if _, err := tx.Exec(`DELETE FROM requests WHERE server_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM sync_runs WHERE server_id = ?`, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`DELETE FROM servers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func scanServer(scanner interface{ Scan(...any) error }) (Server, error) {
	var srv Server
	var useSudo, enabled, liveTail int
	err := scanner.Scan(
		&srv.ID, &srv.Name, &srv.GroupName, &srv.Transport, &srv.SSHAlias, &srv.Host, &srv.Port,
		&srv.Username, &srv.IdentityFile, &srv.ProxyJump, &srv.HostKeyPolicy, &srv.PinnedFingerprint,
		&srv.ReadMode, &useSudo, &enabled, &srv.PollIntervalSec, &liveTail,
		&srv.LastSyncAt, &srv.LastStatus, &srv.LastError, &srv.CreatedAt, &srv.UpdatedAt,
	)
	srv.UseSudo = useSudo != 0
	srv.Enabled = enabled != 0
	srv.LiveTail = liveTail != 0
	return srv, err
}

const serverSelectCols = `
	id, name, group_name, transport, ssh_alias, host, port,
	username, identity_file, proxy_jump, host_key_policy, pinned_fingerprint,
	read_mode, use_sudo, enabled, poll_interval_sec, live_tail,
	last_sync_at, last_status, last_error, created_at, updated_at`

func (s *Store) GetServer(id string) (Server, error) {
	row := s.rdb.QueryRow(`SELECT `+serverSelectCols+` FROM servers WHERE id = ?`, id)
	srv, err := scanServer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Server{}, ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	sources, err := s.ListSources(srv.ID)
	if err != nil {
		return Server{}, err
	}
	srv.Sources = sources
	_ = s.rdb.QueryRow(`SELECT COUNT(*) FROM requests WHERE server_id = ?`, srv.ID).Scan(&srv.RequestCount)
	return srv, nil
}

func (s *Store) ListServers() ([]Server, error) {
	rows, err := s.rdb.Query(`SELECT ` + serverSelectCols + ` FROM servers ORDER BY group_name, name, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var servers []Server
	for rows.Next() {
		srv, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		servers = append(servers, srv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Attach counts & sources in two lightweight queries
	counts := map[string]int64{}
	cRows, err := s.rdb.Query(`SELECT server_id, COUNT(*) FROM requests GROUP BY server_id`)
	if err == nil {
		for cRows.Next() {
			var sid string
			var cnt int64
			if cRows.Scan(&sid, &cnt) == nil {
				counts[sid] = cnt
			}
		}
		cRows.Close()
	}

	allSources, err := s.ListSources("")
	if err != nil {
		return nil, err
	}
	byServer := map[string][]LogSource{}
	for _, src := range allSources {
		byServer[src.ServerID] = append(byServer[src.ServerID], src)
	}

	for i := range servers {
		servers[i].RequestCount = counts[servers[i].ID]
		if srcs := byServer[servers[i].ID]; srcs != nil {
			servers[i].Sources = srcs
		} else {
			servers[i].Sources = []LogSource{}
		}
	}
	if servers == nil {
		servers = []Server{}
	}
	return servers, nil
}

func (s *Store) CreateSource(src LogSource) (LogSource, error) {
	if src.ID == "" {
		src.ID = newID("src")
	}
	if src.Format.Engine == "" {
		src.Format.Engine = "auto"
	}
	if _, err := parser.New(src.Format); err != nil {
		return LogSource{}, fmt.Errorf("invalid format: %w", err)
	}
	now := time.Now().UTC().Unix()
	src.CreatedAt = now
	src.UpdatedAt = now
	_, err := s.db.Exec(`
		INSERT INTO log_sources (
			id, server_id, name, path, glob_pattern, exclude_paths, recursive, format_engine, format_preset,
			format_pattern, read_compressed, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		src.ID, src.ServerID, src.Name, src.Path, src.GlobPattern, src.ExcludePaths, boolToInt(src.Recursive),
		src.Format.Engine, src.Format.Preset, src.Format.Pattern,
		boolToInt(src.ReadCompressed), boolToInt(src.Enabled), src.CreatedAt, src.UpdatedAt,
	)
	return src, err
}

func (s *Store) UpdateSource(src LogSource) (LogSource, error) {
	if src.ID == "" {
		return LogSource{}, fmt.Errorf("source id is required")
	}
	if src.Format.Engine == "" {
		src.Format.Engine = "auto"
	}
	if _, err := parser.New(src.Format); err != nil {
		return LogSource{}, fmt.Errorf("invalid format: %w", err)
	}
	src.UpdatedAt = time.Now().UTC().Unix()
	res, err := s.db.Exec(`
		UPDATE log_sources SET
			name = ?, path = ?, glob_pattern = ?, exclude_paths = ?, recursive = ?, format_engine = ?, format_preset = ?,
			format_pattern = ?, read_compressed = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		src.Name, src.Path, src.GlobPattern, src.ExcludePaths, boolToInt(src.Recursive), src.Format.Engine, src.Format.Preset,
		src.Format.Pattern, boolToInt(src.ReadCompressed), boolToInt(src.Enabled), src.UpdatedAt, src.ID,
	)
	if err != nil {
		return LogSource{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return LogSource{}, ErrNotFound
	}
	return src, nil
}

func (s *Store) DeleteSource(id string, purgeRequests bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if purgeRequests {
		if _, err := tx.Exec(`DELETE FROM requests WHERE source_id = ?`, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`DELETE FROM log_sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) ListSources(serverID string) ([]LogSource, error) {
	var rows *sql.Rows
	var err error
	const q = `SELECT id, server_id, name, path, glob_pattern, exclude_paths, recursive, format_engine, format_preset, format_pattern, read_compressed, enabled, created_at, updated_at FROM log_sources`
	if serverID != "" {
		rows, err = s.rdb.Query(q+` WHERE server_id = ? ORDER BY created_at`, serverID)
	} else {
		rows, err = s.rdb.Query(q + ` ORDER BY server_id, created_at`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []LogSource
	for rows.Next() {
		var src LogSource
		var recursive, readComp, enabled int
		if err := rows.Scan(
			&src.ID, &src.ServerID, &src.Name, &src.Path, &src.GlobPattern, &src.ExcludePaths, &recursive,
			&src.Format.Engine, &src.Format.Preset, &src.Format.Pattern,
			&readComp, &enabled, &src.CreatedAt, &src.UpdatedAt,
		); err != nil {
			return nil, err
		}
		src.Recursive = recursive != 0
		src.ReadCompressed = readComp != 0
		src.Enabled = enabled != 0
		out = append(out, src)
	}
	if out == nil {
		out = []LogSource{}
	}
	return out, rows.Err()
}

// --- File Cursors ---

func (s *Store) GetCursor(serverID, sourceID, remotePath string) (FileCursor, bool, error) {
	var c FileCursor
	var completed int
	err := s.rdb.QueryRow(`
		SELECT server_id, source_id, remote_path, inode, size, offset, mtime_unix, fingerprint, completed, updated_at
		FROM file_cursors WHERE server_id = ? AND source_id = ? AND remote_path = ?`,
		serverID, sourceID, remotePath,
	).Scan(&c.ServerID, &c.SourceID, &c.RemotePath, &c.Inode, &c.Size, &c.Offset, &c.MTimeUnix, &c.Fingerprint, &completed, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return FileCursor{}, false, nil
	}
	if err != nil {
		return FileCursor{}, false, err
	}
	c.Completed = completed != 0
	return c, true, nil
}

func (s *Store) UpsertCursor(c FileCursor) error {
	c.UpdatedAt = time.Now().UTC().Unix()
	if c.Fingerprint == nil {
		c.Fingerprint = []byte{}
	}
	_, err := s.db.Exec(`
		INSERT INTO file_cursors (server_id, source_id, remote_path, inode, size, offset, mtime_unix, fingerprint, completed, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(server_id, source_id, remote_path) DO UPDATE SET
			inode = excluded.inode,
			size = excluded.size,
			offset = excluded.offset,
			mtime_unix = excluded.mtime_unix,
			fingerprint = excluded.fingerprint,
			completed = excluded.completed,
			updated_at = excluded.updated_at`,
		c.ServerID, c.SourceID, c.RemotePath, c.Inode, c.Size, c.Offset, c.MTimeUnix, c.Fingerprint, boolToInt(c.Completed), c.UpdatedAt,
	)
	return err
}

func (s *Store) ResetCursors(serverID string) error {
	_, err := s.db.Exec(`DELETE FROM file_cursors WHERE server_id = ?`, serverID)
	return err
}

// HasCompletedArchive reports whether an identical compressed archive in the same
// logical log stream has already been completely ingested (even if logrotate later
// shifted its numeric filename, e.g. access.log.2.gz -> access.log.3.gz).
func (s *Store) HasCompletedArchive(serverID, sourceID, remotePath string, size, mtimeUnix int64, inode uint64) (bool, error) {
	if size <= 0 {
		return false, nil
	}
	targetStream := NormalizeLogStreamPath(remotePath)
	rows, err := s.rdb.Query(`
		SELECT remote_path, inode, mtime_unix
		FROM file_cursors
		WHERE server_id = ? AND source_id = ? AND completed = 1 AND size = ?`,
		serverID, sourceID, size,
	)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var rPath string
		var rInode uint64
		var rMTime int64
		if err := rows.Scan(&rPath, &rInode, &rMTime); err != nil {
			return false, err
		}
		if NormalizeLogStreamPath(rPath) != targetStream {
			continue
		}
		if inode > 0 && rInode > 0 && rInode == inode {
			return true, nil
		}
		if mtimeUnix > 0 && rMTime == mtimeUnix {
			return true, nil
		}
	}
	return false, rows.Err()
}

// FindMatchingPlainCursor looks for a previously tracked plain-file cursor in the
// same logical log stream whose leading fingerprint (and inode when available) matches
// the current file. This prevents re-reading gigabytes when logrotate renames
// access.log -> access.log.1 while preserving exact offset continuation for any tail lines.
func (s *Store) FindMatchingPlainCursor(serverID, sourceID, remotePath string, inode uint64, size int64, fingerprint []byte) (FileCursor, bool, error) {
	if len(fingerprint) == 0 || size <= 0 {
		return FileCursor{}, false, nil
	}
	targetStream := NormalizeLogStreamPath(remotePath)
	rows, err := s.rdb.Query(`
		SELECT server_id, source_id, remote_path, inode, size, offset, mtime_unix, fingerprint, completed, updated_at
		FROM file_cursors
		WHERE server_id = ? AND source_id = ? AND completed = 0 AND offset > 0 AND offset <= ?`,
		serverID, sourceID, size,
	)
	if err != nil {
		return FileCursor{}, false, err
	}
	defer rows.Close()

	var best FileCursor
	found := false
	for rows.Next() {
		var c FileCursor
		var completed int
		if err := rows.Scan(&c.ServerID, &c.SourceID, &c.RemotePath, &c.Inode, &c.Size, &c.Offset, &c.MTimeUnix, &c.Fingerprint, &completed, &c.UpdatedAt); err != nil {
			return FileCursor{}, false, err
		}
		if NormalizeLogStreamPath(c.RemotePath) != targetStream {
			continue
		}
		if inode > 0 && c.Inode > 0 && c.Inode != inode {
			continue
		}
		if len(c.Fingerprint) == 0 || !bytes.Equal(c.Fingerprint, fingerprint) {
			continue
		}
		if !found || c.Offset > best.Offset {
			c.Completed = completed != 0
			best = c
			found = true
		}
	}
	return best, found, rows.Err()
}

// --- Sync Runs ---

func (s *Store) RecordSyncRun(run SyncRun) (int64, error) {
	res, err := s.db.Exec(`
		INSERT INTO sync_runs (
			server_id, source_id, trigger, started_at, finished_at,
			files_scanned, bytes_read, lines_parsed, lines_skipped, rows_inserted, status, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ServerID, run.SourceID, run.Trigger, run.StartedAt, run.FinishedAt,
		run.FilesScanned, run.BytesRead, run.LinesParsed, run.LinesSkipped, run.RowsInserted, run.Status, run.Error,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) ListSyncRuns(serverID string, limit int) ([]SyncRun, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	const base = `
		SELECT r.id, r.server_id, COALESCE(s.name, r.server_id), r.source_id, r.trigger,
		       r.started_at, r.finished_at, r.files_scanned, r.bytes_read,
		       r.lines_parsed, r.lines_skipped, r.rows_inserted, r.status, r.error
		FROM sync_runs r LEFT JOIN servers s ON r.server_id = s.id`
	if serverID != "" {
		rows, err = s.rdb.Query(base+` WHERE r.server_id = ? ORDER BY r.started_at DESC LIMIT ?`, serverID, limit)
	} else {
		rows, err = s.rdb.Query(base+` ORDER BY r.started_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SyncRun
	for rows.Next() {
		var run SyncRun
		if err := rows.Scan(
			&run.ID, &run.ServerID, &run.ServerName, &run.SourceID, &run.Trigger,
			&run.StartedAt, &run.FinishedAt, &run.FilesScanned, &run.BytesRead,
			&run.LinesParsed, &run.LinesSkipped, &run.RowsInserted, &run.Status, &run.Error,
		); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	if out == nil {
		out = []SyncRun{}
	}
	return out, rows.Err()
}

// --- Maintenance ---

func (s *Store) PruneOldRequests(retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Unix()
	res, err := s.db.Exec(`DELETE FROM requests WHERE ts_unix < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

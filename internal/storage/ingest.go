package storage

import (
	"crypto/sha256"
	"encoding/binary"
	"path"
	"regexp"
	"strings"

	"github.com/hoshimoe/hoshi-logs/internal/attribution"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
)

var (
	// Matches common logrotate / daily archive suffixes on a log basename:
	// - numeric generations: .1, .14, .001
	// - date/timestamp suffixes: -20261210, .2026-12-10, -20261210-000000, .2026-12-10T00-00-00
	rotatedSuffixRe = regexp.MustCompile(`(?:\.[0-9]+|[-._](?:19|20)[0-9]{2}-?[01][0-9]-?[0-3][0-9](?:[-._T][0-9]{2,6})?)$`)
)

// NormalizeLogStreamPath strips compression extensions (.gz/.bz2/.xz/.zst) and
// trailing logrotate generation/date suffixes from the basename while preserving
// the parent directory and virtual-host prefix.
//
// Example:
//
//	/var/log/nginx/access.log       -> /var/log/nginx/access.log
//	/var/log/nginx/access.log.1     -> /var/log/nginx/access.log
//	/var/log/nginx/access.log.14.gz -> /var/log/nginx/access.log
//	/var/log/nginx/site-a.log-20261210.gz -> /var/log/nginx/site-a.log
func NormalizeLogStreamPath(remotePath string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(remotePath), `\`, "/")
	if cleaned == "" {
		return ""
	}
	cleaned = path.Clean(cleaned)
	dir := path.Dir(cleaned)
	base := path.Base(cleaned)

	// Strip trailing compression extensions.
	for {
		lower := strings.ToLower(base)
		var stripped string
		switch {
		case strings.HasSuffix(lower, ".gz"):
			stripped = base[:len(base)-3]
		case strings.HasSuffix(lower, ".bz2"):
			stripped = base[:len(base)-4]
		case strings.HasSuffix(lower, ".xz"):
			stripped = base[:len(base)-3]
		case strings.HasSuffix(lower, ".zst"):
			stripped = base[:len(base)-4]
		}
		if stripped == "" {
			break
		}
		base = stripped
	}

	// Strip trailing numeric/date rotation suffixes iteratively (e.g. .2026-12-10.1).
	for i := 0; i < 3; i++ {
		loc := rotatedSuffixRe.FindStringIndex(base)
		if loc == nil || loc[0] == 0 {
			break
		}
		base = base[:loc[0]]
	}

	if dir == "." || dir == "" {
		return base
	}
	if dir == "/" {
		return "/" + base
	}
	return dir + "/" + base
}

// IngestRecord pairs a parsed LogEntry with its deterministic origin key for deduplication.
type IngestRecord struct {
	Entry      *parser.LogEntry
	RemotePath string
	LineOffset int64 // byte offset or sequence within file to dedup reconnect overlaps cleanly
	RawLine    string
}

// computeDedupHash produces a compact 16-byte fingerprint per parsed line.
// Using the rotation-normalized stream path plus line offset and content prevents
// both daily logrotate duplication (access.log -> access.log.1 -> access.log.2.gz)
// and collapsing legitimate identical requests arriving within the same second.
func computeDedupHash(r IngestRecord) []byte {
	h := sha256.New()
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(r.Entry.Timestamp.UTC().Unix()))
	h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(r.LineOffset))
	h.Write(buf[:])
	h.Write([]byte(NormalizeLogStreamPath(r.RemotePath)))
	h.Write([]byte{0})
	if r.RawLine != "" {
		h.Write([]byte(r.RawLine))
	} else {
		h.Write([]byte(r.Entry.IP))
		h.Write([]byte{0})
		h.Write([]byte(r.Entry.Method))
		h.Write([]byte{0})
		h.Write([]byte(r.Entry.Path))
		h.Write([]byte{0})
		h.Write([]byte(r.Entry.Query))
	}
	sum := h.Sum(nil)
	return sum[:16]
}

// InsertBatch persists a batch of parsed requests for a given server & source in a single transaction.
// Duplicate entries (same source_id + dedup_hash) are silently ignored via INSERT OR IGNORE.
// Returns the count of newly inserted rows.
func (s *Store) InsertBatch(serverID, sourceID string, records []IngestRecord) (int, error) {
	if len(records) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT OR IGNORE INTO requests (
			server_id, source_id, ts_unix, ip, method, vhost, path, query, protocol,
			status, body_bytes, req_time_ms, referer, referer_host, user_agent,
			os, browser, client_type, bot_name, dedup_hash
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	inserted := 0
	for _, rec := range records {
		e := rec.Entry
		if e == nil {
			continue
		}
		attr := attribution.Classify(e.UserAgent)
		hash := computeDedupHash(rec)
		res, err := stmt.Exec(
			serverID, sourceID, e.Timestamp.UTC().Unix(), e.IP, e.Method, e.VHost,
			e.Path, e.Query, e.Protocol, e.Status, e.BodyBytes, e.RequestTimeMs,
			e.Referer, e.RefererHost, e.UserAgent,
			attr.OS, attr.Browser, attr.ClientType, attr.BotName, hash,
		)
		if err != nil {
			return inserted, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted += int(n)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

package storage

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/hoshimoe/hoshi-logs/internal/attribution"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
)

// IngestRecord pairs a parsed LogEntry with its deterministic origin key for deduplication.
type IngestRecord struct {
	Entry      *parser.LogEntry
	RemotePath string
	LineOffset int64 // byte offset or sequence within file to dedup reconnect overlaps cleanly
	RawLine    string
}

// computeDedupHash produces a compact 16-byte fingerprint per parsed line.
// Including the file's content-level tuple plus line offset prevents both
// reconnect overlap duplication and collapsing legitimate identical requests
// arriving within the same second.
func computeDedupHash(r IngestRecord) []byte {
	h := sha256.New()
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(r.Entry.Timestamp.UTC().Unix()))
	h.Write(buf[:])
	binary.BigEndian.PutUint64(buf[:], uint64(r.LineOffset))
	h.Write(buf[:])
	h.Write([]byte(r.RemotePath))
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

// Package syncer orchestrates multi-server incremental log ingestion (SFTP, SSH exec/sudo,
// local filesystem), rotated archive decompression (.gz/.bz2/.xz), periodic polling,
// per-server live tailing, and Server-Sent Event notifications.
package syncer

import (
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
	"github.com/hoshimoe/hoshi-logs/internal/sshconn"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"github.com/ulikunitz/xz"
)

// Event is pushed to SSE subscribers when sync or tail state changes.
type Event struct {
	Type         string `json:"type"` // sync_started | sync_finished | tail_started | tail_stopped | tail_batch | server_status
	ServerID     string `json:"server_id,omitempty"`
	ServerName   string `json:"server_name,omitempty"`
	SourceID     string `json:"source_id,omitempty"`
	Status       string `json:"status,omitempty"`
	RowsInserted int    `json:"rows_inserted,omitempty"`
	BytesRead    int64  `json:"bytes_read,omitempty"`
	Error        string `json:"error,omitempty"`
	SyncActive   int    `json:"sync_active,omitempty"`
	SyncDone     int    `json:"sync_done,omitempty"`
	SyncTotal    int    `json:"sync_total,omitempty"`
	Timestamp    int64  `json:"ts_unix"`
}

const (
	maxConcurrentSyncs = 4
	focusSyncCooldown  = 45 * time.Second
)

// Manager coordinates syncing, live tailing, polling, ephemeral credentials, and SSE fanout.
type Manager struct {
	store *storage.Store
	geo   *geo.Resolver

	// In-memory ephemeral credentials keyed by serverID (never written to DB).
	credMu sync.RWMutex
	creds  map[string]sshconn.Credentials

	// Active sync guard & batch progress tracking so concurrent syncs don't overlap.
	syncMu            sync.Mutex
	syncing           map[string]bool
	queued            map[string]bool
	batchTotal        int
	batchDone         int
	lastBatchFinished map[string]time.Time

	// Active live tail cancellations per server.
	tailMu sync.Mutex
	tails  map[string]context.CancelFunc

	// SSE subscribers.
	subMu sync.Mutex
	subs  map[int]chan Event
	subID int

	baseCtx context.Context
}

// New creates a new sync Manager and clears any stale syncing status left by an unclean exit.
func New(ctx context.Context, store *storage.Store, geoResolver *geo.Resolver) *Manager {
	if store != nil {
		_ = store.ResetStaleSyncing()
	}
	return &Manager{
		store:             store,
		geo:               geoResolver,
		creds:             map[string]sshconn.Credentials{},
		syncing:           map[string]bool{},
		queued:            map[string]bool{},
		lastBatchFinished: map[string]time.Time{},
		tails:             map[string]context.CancelFunc{},
		subs:              map[int]chan Event{},
		baseCtx:           ctx,
	}
}

// SyncState reports the live count of active/queued syncs and current batch progress.
func (m *Manager) SyncState() (active, done, total int) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	return len(m.syncing) + len(m.queued), m.batchDone, m.batchTotal
}

// ShouldSkipFocusSync coalesces redundant window-focus syncs when a sync is already
// active or a matching batch completed recently.
func (m *Manager) ShouldSkipFocusSync(group string) bool {
	group = strings.TrimSpace(group)
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	if len(m.syncing) > 0 || len(m.queued) > 0 {
		return true
	}
	now := time.Now()
	if t, ok := m.lastBatchFinished[""]; ok && now.Sub(t) < focusSyncCooldown {
		return true
	}
	if group != "" {
		if t, ok := m.lastBatchFinished[group]; ok && now.Sub(t) < focusSyncCooldown {
			return true
		}
	}
	return false
}

// SetCredentials stores ephemeral SSH password/passphrase in RAM for serverID.
func (m *Manager) SetCredentials(serverID string, c sshconn.Credentials) {
	m.credMu.Lock()
	defer m.credMu.Unlock()
	if c.Password == "" && c.Passphrase == "" {
		delete(m.creds, serverID)
		return
	}
	m.creds[serverID] = c
}

// GetCredentials retrieves ephemeral credentials for serverID.
func (m *Manager) GetCredentials(serverID string) sshconn.Credentials {
	m.credMu.RLock()
	defer m.credMu.RUnlock()
	return m.creds[serverID]
}

// Subscribe registers an SSE event channel and returns an unsubscribe function.
func (m *Manager) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	m.subMu.Lock()
	id := m.subID
	m.subID++
	m.subs[id] = ch
	m.subMu.Unlock()
	return ch, func() {
		m.subMu.Lock()
		delete(m.subs, id)
		m.subMu.Unlock()
	}
}

func (m *Manager) emit(ev Event) {
	ev.Timestamp = time.Now().UTC().Unix()
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for _, ch := range m.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// EmitMMDBUpdated notifies SSE subscribers when managed GeoIP MMDB files finish updating.
func (m *Manager) EmitMMDBUpdated() {
	m.emit(Event{Type: "mmdb_updated", Status: "ok"})
}

// DialOptions builds sshconn.DialOptions from stored AppSettings + ephemeral credentials.
func (m *Manager) DialOptions(serverID string, override *sshconn.Credentials) sshconn.DialOptions {
	settings, _ := m.store.GetSettings()
	creds := m.GetCredentials(serverID)
	if override != nil {
		if override.Password != "" {
			creds.Password = override.Password
		}
		if override.Passphrase != "" {
			creds.Passphrase = override.Passphrase
		}
	}
	return sshconn.DialOptions{
		SSHConfigPath:  settings.SSHConfigPath,
		KnownHostsPath: settings.KnownHostsPath,
		Timeout:        15 * time.Second,
		Creds:          creds,
	}
}

// SyncAll runs incremental sync concurrently across all enabled servers.
func (m *Manager) SyncAll(ctx context.Context, trigger string) []storage.SyncRun {
	return m.SyncGroup(ctx, "", trigger)
}

// SyncGroup runs incremental sync with bounded concurrency across enabled servers matching group.
// Empty group syncs all enabled servers; "__ungrouped__" syncs ungrouped enabled servers.
func (m *Manager) SyncGroup(ctx context.Context, group, trigger string) []storage.SyncRun {
	group = strings.TrimSpace(group)
	if trigger == "focus" && m.ShouldSkipFocusSync(group) {
		return nil
	}

	servers, err := m.store.ListServers()
	if err != nil {
		log.Printf("syncer: list servers: %v", err)
		return nil
	}

	var candidates []storage.Server
	for _, srv := range servers {
		if !srv.Enabled {
			continue
		}
		if group != "" {
			g := strings.TrimSpace(srv.GroupName)
			if group == "__ungrouped__" {
				if g != "" {
					continue
				}
			} else if !strings.EqualFold(g, group) {
				continue
			}
		}
		candidates = append(candidates, srv)
	}
	if len(candidates) == 0 {
		return nil
	}

	// Register queued targets atomically so overlapping triggers skip already-active servers cleanly.
	m.syncMu.Lock()
	var toRun []storage.Server
	for _, srv := range candidates {
		if m.syncing[srv.ID] || m.queued[srv.ID] {
			continue
		}
		toRun = append(toRun, srv)
	}
	if len(toRun) == 0 {
		m.syncMu.Unlock()
		return nil
	}
	if len(m.syncing) == 0 && len(m.queued) == 0 {
		m.batchDone = 0
		m.batchTotal = 0
	}
	for _, srv := range toRun {
		m.queued[srv.ID] = true
	}
	m.batchTotal += len(toRun)
	m.syncMu.Unlock()

	sem := make(chan struct{}, maxConcurrentSyncs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var results []storage.SyncRun
	for _, srv := range toRun {
		wg.Add(1)
		go func(s storage.Server) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				m.cancelQueuedServer(s.ID)
				return
			}
			run := m.syncServerInternal(ctx, s.ID, trigger, true)
			mu.Lock()
			results = append(results, run)
			mu.Unlock()
		}(srv)
	}
	wg.Wait()

	m.syncMu.Lock()
	m.lastBatchFinished[group] = time.Now()
	m.syncMu.Unlock()
	return results
}

func (m *Manager) cancelQueuedServer(serverID string) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	if m.queued[serverID] {
		delete(m.queued, serverID)
		m.batchDone++
		if len(m.syncing) == 0 && len(m.queued) == 0 {
			m.batchTotal = 0
			m.batchDone = 0
		}
	}
}

func (m *Manager) completeSyncSlot(serverID string) (active, done, total int) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	delete(m.syncing, serverID)
	delete(m.queued, serverID)
	m.batchDone++
	done = m.batchDone
	total = m.batchTotal
	active = len(m.syncing) + len(m.queued)
	if active == 0 {
		m.batchTotal = 0
		m.batchDone = 0
	}
	return active, done, total
}

// SyncServer performs incremental ingestion across all enabled log sources of serverID.
func (m *Manager) SyncServer(ctx context.Context, serverID, trigger string) storage.SyncRun {
	return m.syncServerInternal(ctx, serverID, trigger, false)
}

func (m *Manager) syncServerInternal(ctx context.Context, serverID, trigger string, preQueued bool) storage.SyncRun {
	started := time.Now().UTC().Unix()
	run := storage.SyncRun{
		ServerID:  serverID,
		Trigger:   trigger,
		StartedAt: started,
		Status:    "ok",
	}

	srv, err := m.store.GetServer(serverID)
	if err != nil {
		if preQueued {
			m.cancelQueuedServer(serverID)
		}
		run.Status = "error"
		run.Error = err.Error()
		run.FinishedAt = time.Now().UTC().Unix()
		return run
	}
	run.ServerName = srv.Name

	m.syncMu.Lock()
	if m.syncing[serverID] {
		if preQueued {
			delete(m.queued, serverID)
			m.batchDone++
			if len(m.syncing) == 0 && len(m.queued) == 0 {
				m.batchTotal = 0
				m.batchDone = 0
			}
		}
		m.syncMu.Unlock()
		run.Status = "error"
		run.Error = "sync already in progress for this server"
		run.FinishedAt = time.Now().UTC().Unix()
		return run
	}
	if preQueued {
		delete(m.queued, serverID)
	} else {
		if len(m.syncing) == 0 && len(m.queued) == 0 {
			m.batchDone = 0
			m.batchTotal = 0
		}
		m.batchTotal++
	}
	m.syncing[serverID] = true
	startActive := len(m.syncing) + len(m.queued)
	startDone := m.batchDone
	startTotal := m.batchTotal
	m.syncMu.Unlock()

	slotReleased := false
	releaseSlot := func() (int, int, int) {
		if slotReleased {
			return m.SyncState()
		}
		slotReleased = true
		return m.completeSyncSlot(serverID)
	}
	defer func() {
		if !slotReleased {
			releaseSlot()
		}
	}()

	_ = m.store.UpdateServerStatus(serverID, "syncing", "", 0)
	m.emit(Event{
		Type:       "sync_started",
		ServerID:   srv.ID,
		ServerName: srv.Name,
		Status:     "syncing",
		SyncActive: startActive,
		SyncDone:   startDone,
		SyncTotal:  startTotal,
	})

	// Open transport (SSH or Local)
	var logFS sshconn.LogFS
	var sshConn *sshconn.Connection
	if srv.Transport == storage.TransportLocal {
		logFS = sshconn.NewLocalFS()
	} else {
		sshConn, err = sshconn.Dial(ctx, srv, m.DialOptions(srv.ID, nil))
		if err != nil {
			return m.finishSyncError(ctx, srv, run, err, releaseSlot)
		}
		defer sshConn.Close()
		logFS, err = sshConn.OpenLogFS(srv.ReadMode, srv.UseSudo)
		if err != nil {
			return m.finishSyncError(ctx, srv, run, err, releaseSlot)
		}
		defer logFS.Close()
	}

	var firstErr error
	for _, src := range srv.Sources {
		if !src.Enabled {
			continue
		}
		if ctx.Err() != nil {
			firstErr = ctx.Err()
			break
		}
		sFiles, sBytes, sParsed, sSkipped, sInserted, err := m.syncSource(ctx, srv, src, logFS, sshConn)
		run.FilesScanned += sFiles
		run.BytesRead += sBytes
		run.LinesParsed += sParsed
		run.LinesSkipped += sSkipped
		run.RowsInserted += sInserted
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	run.FinishedAt = time.Now().UTC().Unix()
	// Graceful cancellation (e.g. user clicked Stop Tail) must not paint the server red with an error.
	if firstErr != nil && (errors.Is(firstErr, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)) {
		status := "idle"
		if srv.LastSyncAt > 0 {
			status = "ok"
		}
		_ = m.store.UpdateServerStatus(srv.ID, status, "", 0)
		finActive, finDone, finTotal := releaseSlot()
		m.emit(Event{
			Type:       "sync_finished",
			ServerID:   srv.ID,
			ServerName: srv.Name,
			Status:     status,
			SyncActive: finActive,
			SyncDone:   finDone,
			SyncTotal:  finTotal,
		})
		return run
	}
	if firstErr != nil {
		run.Status = "error"
		run.Error = firstErr.Error()
		_ = m.store.UpdateServerStatus(srv.ID, "error", firstErr.Error(), run.FinishedAt)
	} else {
		status := "ok"
		if m.IsTailing(srv.ID) {
			status = "tailing"
		}
		_ = m.store.UpdateServerStatus(srv.ID, status, "", run.FinishedAt)
	}
	_, _ = m.store.RecordSyncRun(run)

	if run.RowsInserted > 0 && m.geo != nil {
		m.geo.Trigger()
	}
	finActive, finDone, finTotal := releaseSlot()
	m.emit(Event{
		Type:         "sync_finished",
		ServerID:     srv.ID,
		ServerName:   srv.Name,
		Status:       run.Status,
		RowsInserted: run.RowsInserted,
		BytesRead:    run.BytesRead,
		Error:        run.Error,
		SyncActive:   finActive,
		SyncDone:     finDone,
		SyncTotal:    finTotal,
	})
	return run
}

func (m *Manager) finishSyncError(ctx context.Context, srv storage.Server, run storage.SyncRun, err error, releaseSlot func() (int, int, int)) storage.SyncRun {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		status := "idle"
		if srv.LastSyncAt > 0 {
			status = "ok"
		}
		_ = m.store.UpdateServerStatus(srv.ID, status, "", 0)
		finActive, finDone, finTotal := releaseSlot()
		m.emit(Event{
			Type:       "sync_finished",
			ServerID:   srv.ID,
			ServerName: srv.Name,
			Status:     status,
			SyncActive: finActive,
			SyncDone:   finDone,
			SyncTotal:  finTotal,
		})
		return run
	}
	run.Status = "error"
	run.Error = err.Error()
	run.FinishedAt = time.Now().UTC().Unix()
	_ = m.store.UpdateServerStatus(srv.ID, "error", err.Error(), run.FinishedAt)
	_, _ = m.store.RecordSyncRun(run)
	finActive, finDone, finTotal := releaseSlot()
	m.emit(Event{
		Type:       "sync_finished",
		ServerID:   srv.ID,
		ServerName: srv.Name,
		Status:     "error",
		Error:      err.Error(),
		SyncActive: finActive,
		SyncDone:   finDone,
		SyncTotal:  finTotal,
	})
	return run
}

func (m *Manager) syncSource(
	ctx context.Context,
	srv storage.Server,
	src storage.LogSource,
	fs sshconn.LogFS,
	sshConn *sshconn.Connection,
) (filesScanned int, bytesRead int64, linesParsed, linesSkipped, rowsInserted int, err error) {
	p, err := parser.New(src.Format)
	if err != nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("source %q parser: %w", src.Name, err)
	}

	activeFS := fs
	meta, err := activeFS.Stat(src.Path)
	// Auto-fallback from SFTP to SSH exec on permission denied (e.g. /var/log/nginx owned by root:adm)
	if err != nil && sshConn != nil && srv.ReadMode == storage.ReadModeAuto && activeFS.Mode() == "sftp" && sshconn.IsPermissionError(err) {
		execFS := sshconn.NewExecFS(sshConn.Client, srv.UseSudo)
		if m2, err2 := execFS.Stat(src.Path); err2 == nil {
			activeFS = execFS
			meta = m2
			err = nil
		}
	}
	if err != nil {
		return 0, 0, 0, 0, 0, fmt.Errorf("source %q stat %s: %w", src.Name, src.Path, err)
	}

	var targets []sshconn.FileMeta
	if meta.IsDir {
		discovered, err := discoverDirFiles(ctx, activeFS, src.Path, src.Recursive, 8)
		if err != nil {
			return 0, 0, 0, 0, 0, fmt.Errorf("source %q list %s: %w", src.Name, src.Path, err)
		}
		for _, e := range discovered {
			if e.IsDir {
				continue
			}
			if src.GlobPattern != "" {
				ok, matchErr := matchBasename(src.GlobPattern, e.Name)
				if matchErr != nil || !ok {
					continue
				}
			}
			targets = append(targets, e)
		}
		// Process older/compressed/rotated logs first, active log last so rotated files
		// (e.g. access.log -> access.log.1, .2.gz -> .3.gz) can inherit prior cursors
		// before the active path cursor is overwritten.
		sort.Slice(targets, func(i, j int) bool {
			if targets[i].MTimeUnix != targets[j].MTimeUnix {
				return targets[i].MTimeUnix < targets[j].MTimeUnix
			}
			ci := compressedExt(targets[i].Path) != ""
			cj := compressedExt(targets[j].Path) != ""
			if ci != cj {
				return ci
			}
			ri := isRotatedPath(targets[i].Path)
			rj := isRotatedPath(targets[j].Path)
			if ri != rj {
				return ri
			}
			return targets[i].Path > targets[j].Path
		})
	} else {
		targets = []sshconn.FileMeta{meta}
	}

	var firstErr error
	for _, tf := range targets {
		if ctx.Err() != nil {
			return filesScanned, bytesRead, linesParsed, linesSkipped, rowsInserted, ctx.Err()
		}
		filesScanned++
		b, lp, ls, ri, ferr := m.syncFile(ctx, srv, src, tf, activeFS, sshConn, p)
		bytesRead += b
		linesParsed += lp
		linesSkipped += ls
		rowsInserted += ri
		if ferr != nil && firstErr == nil {
			firstErr = ferr
		}
	}
	return filesScanned, bytesRead, linesParsed, linesSkipped, rowsInserted, firstErr
}

func (m *Manager) syncFile(
	ctx context.Context,
	srv storage.Server,
	src storage.LogSource,
	tf sshconn.FileMeta,
	fs sshconn.LogFS,
	sshConn *sshconn.Connection,
	p parser.Parser,
) (bytesRead int64, linesParsed, linesSkipped, rowsInserted int, err error) {
	prev, hasPrev, err := m.store.GetCursor(srv.ID, src.ID, tf.Path)
	if err != nil {
		return 0, 0, 0, 0, err
	}

	// Compressed rotated archive (.gz / .bz2 / .xz)
	if compKind := compressedExt(tf.Path); compKind != "" {
		if !src.ReadCompressed || tf.Size == 0 {
			return 0, 0, 0, 0, nil
		}
		if hasPrev && prev.Completed && prev.Size == tf.Size &&
			(tf.Inode == 0 || prev.Inode == 0 || prev.Inode == tf.Inode) &&
			(tf.MTimeUnix == 0 || prev.MTimeUnix == 0 || prev.MTimeUnix == tf.MTimeUnix) {
			return 0, 0, 0, 0, nil
		}
		// Recognize shifted archives after logrotate (e.g. access.log.2.gz -> access.log.3.gz)
		// by matching an already-completed archive cursor in the same logical stream with exact size + mtime/inode.
		if alreadyDone, aerr := m.store.HasCompletedArchive(srv.ID, src.ID, tf.Path, tf.Size, tf.MTimeUnix, tf.Inode); aerr == nil && alreadyDone {
			_ = m.store.UpsertCursor(storage.FileCursor{
				ServerID:   srv.ID,
				SourceID:   src.ID,
				RemotePath: tf.Path,
				Inode:      tf.Inode,
				Size:       tf.Size,
				Offset:     tf.Size,
				MTimeUnix:  tf.MTimeUnix,
				Completed:  true,
			})
			return 0, 0, 0, 0, nil
		}

		rc, err := openWithFallback(fs, sshConn, srv, tf.Path, 0)
		if err != nil {
			return 0, 0, 0, 0, fmt.Errorf("open archive %s: %w", tf.Path, err)
		}
		defer rc.Close()

		decomp, err := wrapDecompressor(rc, compKind)
		if err != nil {
			return 0, 0, 0, 0, fmt.Errorf("decompress %s: %w", tf.Path, err)
		}
		defer decomp.Close()

		_, lp, ls, ri, err := m.consumeStream(ctx, srv.ID, src.ID, tf.Path, src.ExcludePaths, 0, decomp, p)
		if err != nil {
			return tf.Size, lp, ls, ri, err
		}
		_ = m.store.UpsertCursor(storage.FileCursor{
			ServerID:   srv.ID,
			SourceID:   src.ID,
			RemotePath: tf.Path,
			Inode:      tf.Inode,
			Size:       tf.Size,
			Offset:     tf.Size,
			MTimeUnix:  tf.MTimeUnix,
			Completed:  true,
		})
		return tf.Size, lp, ls, ri, nil
	}

	// Fast path: skip empty plain files without an extra remote ReadHead round-trip.
	if tf.Size == 0 {
		if !hasPrev || prev.Size != 0 || prev.Offset != 0 || prev.MTimeUnix != tf.MTimeUnix {
			_ = m.store.UpsertCursor(storage.FileCursor{
				ServerID:   srv.ID,
				SourceID:   src.ID,
				RemotePath: tf.Path,
				Inode:      tf.Inode,
				Size:       0,
				Offset:     0,
				MTimeUnix:  tf.MTimeUnix,
			})
		}
		return 0, 0, 0, 0, nil
	}

	// Fast path: unchanged plain file (identical size, mtime, inode, and already fully read).
	// Skips remote ReadHead completely so no-op incremental syncs finish in 1 RTT.
	if hasPrev && prev.Size == tf.Size && prev.MTimeUnix == tf.MTimeUnix && prev.Offset >= tf.Size &&
		(tf.Inode == 0 || prev.Inode == 0 || prev.Inode == tf.Inode) {
		return 0, 0, 0, 0, nil
	}

	// Plain active/rotated file: read leading fingerprint to detect rotation/copytruncate
	fp, err := readHeadWithFallback(fs, sshConn, srv, tf.Path, storage.FingerprintSize)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("read head %s: %w", tf.Path, err)
	}

	var startOffset int64
	rotated := false
	switch {
	case !hasPrev:
		startOffset = 0
		rotated = true
	case tf.Inode != 0 && prev.Inode != 0 && prev.Inode != tf.Inode:
		startOffset = 0 // inode changed (logrotate)
		rotated = true
	case tf.Size < prev.Offset:
		startOffset = 0 // truncated (copytruncate)
		rotated = true
	case len(prev.Fingerprint) > 0 && !bytes.Equal(prev.Fingerprint, fp):
		startOffset = 0 // head rewritten / inode reused
		rotated = true
	default:
		startOffset = prev.Offset
	}

	// If a plain file rotated to a new filename (e.g. access.log -> access.log.1),
	// inherit the already-ingested offset from the matching stream cursor instead of re-reading from 0.
	if rotated && len(fp) > 0 {
		if matched, ok, merr := m.store.FindMatchingPlainCursor(srv.ID, src.ID, tf.Path, tf.Inode, tf.Size, fp); merr == nil && ok {
			startOffset = matched.Offset
		}
	}

	if startOffset >= tf.Size {
		if !hasPrev || prev.MTimeUnix != tf.MTimeUnix || prev.Size != tf.Size || !bytes.Equal(prev.Fingerprint, fp) {
			_ = m.store.UpsertCursor(storage.FileCursor{
				ServerID:    srv.ID,
				SourceID:    src.ID,
				RemotePath:  tf.Path,
				Inode:       tf.Inode,
				Size:        tf.Size,
				Offset:      startOffset,
				MTimeUnix:   tf.MTimeUnix,
				Fingerprint: fp,
			})
		}
		return 0, 0, 0, 0, nil
	}

	rc, err := openWithFallback(fs, sshConn, srv, tf.Path, startOffset)
	if err != nil {
		return 0, 0, 0, 0, fmt.Errorf("open %s at %d: %w", tf.Path, startOffset, err)
	}
	defer rc.Close()

	consumed, lp, ls, ri, err := m.consumeStream(ctx, srv.ID, src.ID, tf.Path, src.ExcludePaths, startOffset, rc, p)
	if err != nil && consumed == 0 {
		return 0, lp, ls, ri, err
	}

	newOffset := startOffset + consumed
	_ = m.store.UpsertCursor(storage.FileCursor{
		ServerID:    srv.ID,
		SourceID:    src.ID,
		RemotePath:  tf.Path,
		Inode:       tf.Inode,
		Size:        tf.Size,
		Offset:      newOffset,
		MTimeUnix:   tf.MTimeUnix,
		Fingerprint: fp,
	})
	return consumed, lp, ls, ri, err
}

func openWithFallback(fs sshconn.LogFS, sshConn *sshconn.Connection, srv storage.Server, remotePath string, offset int64) (io.ReadCloser, error) {
	rc, err := fs.OpenRange(remotePath, offset)
	if err != nil && sshConn != nil && srv.ReadMode == storage.ReadModeAuto && fs.Mode() == "sftp" && sshconn.IsPermissionError(err) {
		return sshconn.NewExecFS(sshConn.Client, srv.UseSudo).OpenRange(remotePath, offset)
	}
	return rc, err
}

func readHeadWithFallback(fs sshconn.LogFS, sshConn *sshconn.Connection, srv storage.Server, remotePath string, n int) ([]byte, error) {
	fp, err := fs.ReadHead(remotePath, n)
	if err != nil && sshConn != nil && srv.ReadMode == storage.ReadModeAuto && fs.Mode() == "sftp" && sshconn.IsPermissionError(err) {
		return sshconn.NewExecFS(sshConn.Client, srv.UseSudo).ReadHead(remotePath, n)
	}
	return fp, err
}

// consumeStream parses complete newline-terminated lines from r and inserts them in batches.
// Only bytes belonging to complete lines (ending with '\n') are counted toward consumed so a
// half-written trailing log line is cleanly picked up on the next sync.
func (m *Manager) consumeStream(
	ctx context.Context,
	serverID, sourceID, remotePath, excludePaths string,
	baseOffset int64,
	r io.Reader,
	p parser.Parser,
) (consumed int64, linesParsed, linesSkipped, rowsInserted int, err error) {
	reader := bufio.NewReaderSize(r, 256*1024)
	excludeRules := parseExcludePaths(excludePaths)
	const batchSize = 1000
	batch := make([]storage.IngestRecord, 0, batchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		ins, ferr := m.store.InsertBatch(serverID, sourceID, batch)
		rowsInserted += ins
		batch = batch[:0]
		return ferr
	}

	for {
		if ctx.Err() != nil {
			_ = flush()
			return consumed, linesParsed, linesSkipped, rowsInserted, ctx.Err()
		}
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 {
			hasNewline := strings.HasSuffix(line, "\n")
			if !hasNewline && errors.Is(rerr, io.EOF) {
				// Complete at EOF if compressed or flushed? For active plain files, stop before partial line
				// unless the file ends cleanly; check if it parses first (e.g., archive/final line without \n).
				trimmed := strings.TrimRight(line, "\r\n")
				if trimmed != "" {
					if entry, perr := p.Parse(trimmed); perr == nil {
						lineOff := baseOffset + consumed
						consumed += int64(len(line))
						if !matchesExcludePaths(excludeRules, entry.Path) {
							linesParsed++
							batch = append(batch, storage.IngestRecord{
								Entry:      entry,
								RemotePath: remotePath,
								LineOffset: lineOff,
								RawLine:    trimmed,
							})
						}
					}
				}
				break
			}
			lineOff := baseOffset + consumed
			consumed += int64(len(line))
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed != "" {
				entry, perr := p.Parse(trimmed)
				if perr != nil {
					linesSkipped++
				} else if !matchesExcludePaths(excludeRules, entry.Path) {
					linesParsed++
					batch = append(batch, storage.IngestRecord{
						Entry:      entry,
						RemotePath: remotePath,
						LineOffset: lineOff,
						RawLine:    trimmed,
					})
					if len(batch) >= batchSize {
						if ferr := flush(); ferr != nil {
							return consumed, linesParsed, linesSkipped, rowsInserted, ferr
						}
					}
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = flush()
			return consumed, linesParsed, linesSkipped, rowsInserted, rerr
		}
	}

	if ferr := flush(); ferr != nil {
		return consumed, linesParsed, linesSkipped, rowsInserted, ferr
	}
	return consumed, linesParsed, linesSkipped, rowsInserted, nil
}

// --- Live Tail ---

func (m *Manager) IsTailing(serverID string) bool {
	m.tailMu.Lock()
	defer m.tailMu.Unlock()
	_, ok := m.tails[serverID]
	return ok
}

func (m *Manager) TailingServers() []string {
	m.tailMu.Lock()
	defer m.tailMu.Unlock()
	out := make([]string, 0, len(m.tails))
	for id := range m.tails {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// StartTail starts live streaming of all enabled file sources on serverID.
func (m *Manager) StartTail(serverID string) error {
	srv, err := m.store.GetServer(serverID)
	if err != nil {
		return err
	}

	m.tailMu.Lock()
	if _, exists := m.tails[serverID]; exists {
		m.tailMu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(m.baseCtx)
	m.tails[serverID] = cancel
	m.tailMu.Unlock()

	_ = m.store.UpdateServerStatus(serverID, "tailing", "", 0)
	m.emit(Event{Type: "tail_started", ServerID: srv.ID, ServerName: srv.Name, Status: "tailing"})

	go m.runTailLoop(ctx, srv)
	return nil
}

// StopTail cancels live streaming for serverID without recording a false error.
func (m *Manager) StopTail(serverID string) {
	m.tailMu.Lock()
	cancel, ok := m.tails[serverID]
	if ok {
		delete(m.tails, serverID)
	}
	m.tailMu.Unlock()
	if ok {
		cancel()
		status := "idle"
		if srv, err := m.store.GetServer(serverID); err == nil && srv.LastSyncAt > 0 {
			status = "ok"
		}
		_ = m.store.UpdateServerStatus(serverID, status, "", 0)
		m.emit(Event{Type: "tail_stopped", ServerID: serverID, Status: status})
	}
}

// StopAllTails cancels all active live tail sessions.
func (m *Manager) StopAllTails() {
	m.tailMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.tails))
	for id, c := range m.tails {
		cancels = append(cancels, c)
		delete(m.tails, id)
	}
	m.tailMu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (m *Manager) runTailLoop(ctx context.Context, srv storage.Server) {
	defer func() {
		m.tailMu.Lock()
		delete(m.tails, srv.ID)
		m.tailMu.Unlock()
		status := "idle"
		if cur, err := m.store.GetServer(srv.ID); err == nil && cur.LastSyncAt > 0 {
			status = "ok"
		}
		_ = m.store.UpdateServerStatus(srv.ID, status, "", 0)
		m.emit(Event{Type: "tail_stopped", ServerID: srv.ID, ServerName: srv.Name, Status: status})
	}()

	// Local servers: catch up once, then watch active files gently without spawning sync_runs rows.
	if srv.Transport == storage.TransportLocal {
		m.SyncServer(ctx, srv.ID, "tail")
		if ctx.Err() != nil {
			return
		}
		_ = m.store.UpdateServerStatus(srv.ID, "tailing", "", 0)
		m.runPersistentFSTail(ctx, srv, sshconn.NewLocalFS(), nil, 1500*time.Millisecond)
		return
	}

	// SSH servers (ALL read modes including sftp/auto/exec):
	// 1. Do one initial catch-up sync so history & cursors are current.
	// 2. Open ONE persistent SSH connection and stream all active log files in real time
	//    via `tail -F -n 0` (zero polling, automatic logrotate tracking, SSH keepalives).
	// 3. Only if remote SSH exec is explicitly disabled (SFTP-only chroot), fall back to
	//    watching file appends on that SAME persistent SFTP connection without re-dialing.
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		m.SyncServer(ctx, srv.ID, "tail")
		if ctx.Err() != nil {
			return
		}

		// Reload server sources in case user edited sources while tailing.
		if latest, err := m.store.GetServer(srv.ID); err == nil {
			srv = latest
		}

		conn, err := sshconn.Dial(ctx, srv, m.DialOptions(srv.ID, nil))
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			_ = m.store.UpdateServerStatus(srv.ID, "error", "live tail reconnect: "+err.Error(), 0)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				if backoff < 30*time.Second {
					backoff *= 2
				}
				continue
			}
		}
		backoff = 2 * time.Second
		_ = m.store.UpdateServerStatus(srv.ID, "tailing", "", 0)

		logFS, fsErr := conn.OpenLogFS(srv.ReadMode, srv.UseSudo)
		if fsErr != nil {
			_ = conn.Close()
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				continue
			}
		}

		var wg sync.WaitGroup
		var execDeniedMu sync.Mutex
		execDenied := false

		for _, src := range srv.Sources {
			if !src.Enabled || compressedExt(src.Path) != "" {
				continue
			}
			p, err := parser.New(src.Format)
			if err != nil {
				continue
			}
			activeFiles := m.discoverActiveTailFiles(ctx, srv, src, logFS, conn)
			if len(activeFiles) == 0 {
				continue
			}

			wg.Add(1)
			go func(s storage.LogSource, pr parser.Parser, files []string) {
				defer wg.Done()
				streamErr := m.tailSourceOverSSH(ctx, srv, s, pr, conn, files)
				if streamErr != nil && ctx.Err() == nil && isSSHExecDisabledErr(streamErr) {
					execDeniedMu.Lock()
					execDenied = true
					execDeniedMu.Unlock()
				}
			}(src, p, activeFiles)
		}
		wg.Wait()

		// SFTP-only chroot fallback: stay on the SAME persistent SSH/SFTP session (no 2s reconnects).
		if execDenied && ctx.Err() == nil && logFS.Mode() == "sftp" {
			m.runPersistentFSTail(ctx, srv, logFS, conn, 3*time.Second)
		}

		_ = logFS.Close()
		_ = conn.Close()

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

func (m *Manager) discoverActiveTailFiles(
	ctx context.Context,
	srv storage.Server,
	src storage.LogSource,
	fs sshconn.LogFS,
	sshConn *sshconn.Connection,
) []string {
	activeFS := fs
	meta, err := activeFS.Stat(src.Path)
	if err != nil && sshConn != nil && srv.ReadMode == storage.ReadModeAuto && activeFS.Mode() == "sftp" && sshconn.IsPermissionError(err) {
		execFS := sshconn.NewExecFS(sshConn.Client, srv.UseSudo)
		if m2, err2 := execFS.Stat(src.Path); err2 == nil {
			activeFS = execFS
			meta = m2
			err = nil
		}
	}
	if err != nil {
		return nil
	}
	if !meta.IsDir {
		if compressedExt(meta.Path) == "" {
			return []string{meta.Path}
		}
		return nil
	}
	discovered, err := discoverDirFiles(ctx, activeFS, src.Path, src.Recursive, 8)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, e := range discovered {
		if e.IsDir || compressedExt(e.Path) != "" || isRotatedPath(e.Path) {
			continue
		}
		if src.GlobPattern != "" {
			ok, matchErr := matchBasename(src.GlobPattern, e.Name)
			if matchErr != nil || !ok {
				continue
			}
		}
		if !seen[e.Path] {
			seen[e.Path] = true
			out = append(out, e.Path)
		}
	}
	sort.Strings(out)
	return out
}

func (m *Manager) tailSourceOverSSH(
	ctx context.Context,
	srv storage.Server,
	src storage.LogSource,
	pr parser.Parser,
	conn *sshconn.Connection,
	files []string,
) error {
	excludeRules := parseExcludePaths(src.ExcludePaths)

	offsets := make(map[string]int64, len(files))
	for _, fp := range files {
		if cur, ok, err := m.store.GetCursor(srv.ID, src.ID, fp); err == nil && ok {
			offsets[fp] = cur.Offset
		}
	}

	var mu sync.Mutex
	var pending []storage.IngestRecord
	touched := map[string]int64{}

	flush := func() {
		mu.Lock()
		if len(pending) == 0 {
			mu.Unlock()
			return
		}
		batch := pending
		pending = nil
		curSnap := make(map[string]int64, len(touched))
		for k, v := range touched {
			curSnap[k] = v
		}
		touched = map[string]int64{}
		mu.Unlock()

		ins, ierr := m.store.InsertBatch(srv.ID, src.ID, batch)
		if ierr != nil {
			return
		}
		for fp, newOff := range curSnap {
			cur, ok, _ := m.store.GetCursor(srv.ID, src.ID, fp)
			if ok {
				cur.Offset = newOff
				if newOff > cur.Size {
					cur.Size = newOff
				}
				_ = m.store.UpsertCursor(cur)
			} else {
				_ = m.store.UpsertCursor(storage.FileCursor{
					ServerID:   srv.ID,
					SourceID:   src.ID,
					RemotePath: fp,
					Offset:     newOff,
					Size:       newOff,
				})
			}
		}
		if ins > 0 {
			if m.geo != nil {
				m.geo.Trigger()
			}
			m.emit(Event{
				Type:         "tail_batch",
				ServerID:     srv.ID,
				ServerName:   srv.Name,
				SourceID:     src.ID,
				RowsInserted: ins,
			})
		}
	}

	flushStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				flush()
			case <-flushStop:
				flush()
				return
			case <-ctx.Done():
				flush()
				return
			}
		}
	}()
	defer close(flushStop)

	err := sshconn.TailMultiStream(ctx, conn.Client, srv.UseSudo, files, func(filePath, line string) error {
		mu.Lock()
		lineOff := offsets[filePath]
		offsets[filePath] = lineOff + int64(len(line)) + 1
		touched[filePath] = offsets[filePath]
		mu.Unlock()

		entry, perr := pr.Parse(line)
		if perr != nil || matchesExcludePaths(excludeRules, entry.Path) {
			return nil
		}

		mu.Lock()
		pending = append(pending, storage.IngestRecord{
			Entry:      entry,
			RemotePath: filePath,
			LineOffset: lineOff,
			RawLine:    line,
		})
		shouldFlush := len(pending) >= 50
		mu.Unlock()

		if shouldFlush {
			flush()
		}
		return nil
	})
	flush()
	return err
}

// runPersistentFSTail watches active files incrementally on an already-open LocalFS or SFTPFS
// without opening new SSH connections or spamming sync_runs history.
func (m *Manager) runPersistentFSTail(ctx context.Context, srv storage.Server, fs sshconn.LogFS, sshConn *sshconn.Connection, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			totalIns := 0
			for _, src := range srv.Sources {
				if !src.Enabled || compressedExt(src.Path) != "" {
					continue
				}
				p, err := parser.New(src.Format)
				if err != nil {
					continue
				}
				files := m.discoverActiveTailFiles(ctx, srv, src, fs, sshConn)
				for _, fp := range files {
					if ctx.Err() != nil {
						return
					}
					meta, err := fs.Stat(fp)
					if err != nil {
						continue
					}
					_, _, _, ins, err := m.syncFile(ctx, srv, src, meta, fs, sshConn, p)
					if err != nil && sshConn != nil {
						return // trigger outer SSH reconnect
					}
					totalIns += ins
				}
			}
			if totalIns > 0 {
				if m.geo != nil {
					m.geo.Trigger()
				}
				m.emit(Event{
					Type:         "tail_batch",
					ServerID:     srv.ID,
					ServerName:   srv.Name,
					RowsInserted: totalIns,
				})
			}
		}
	}
}

func isSSHExecDisabledErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "administratively prohibited") ||
		strings.Contains(msg, "exec") && strings.Contains(msg, "denied") ||
		strings.Contains(msg, "sftp only") ||
		strings.Contains(msg, "shell access is not enabled")
}

// RunScheduler runs background periodic polling (for servers with PollIntervalSec > 0)
// and daily retention cleanup.
func (m *Manager) RunScheduler(ctx context.Context) {
	// Start auto-tail servers and optional auto-sync on boot.
	if settings, err := m.store.GetSettings(); err == nil && settings.AutoSyncOnStart {
		go m.SyncAll(ctx, "startup")
	}
	if servers, err := m.store.ListServers(); err == nil {
		for _, srv := range servers {
			if srv.Enabled && srv.LiveTail {
				_ = m.StartTail(srv.ID)
			}
		}
	}

	pollTick := time.NewTicker(10 * time.Second)
	pruneTick := time.NewTicker(6 * time.Hour)
	defer pollTick.Stop()
	defer pruneTick.Stop()

	for {
		select {
		case <-ctx.Done():
			m.StopAllTails()
			return
		case <-pollTick.C:
			servers, err := m.store.ListServers()
			if err != nil {
				continue
			}
			now := time.Now().UTC().Unix()
			for _, srv := range servers {
				if !srv.Enabled || srv.PollIntervalSec <= 0 || m.IsTailing(srv.ID) {
					continue
				}
				if now-srv.LastSyncAt >= int64(srv.PollIntervalSec) {
					go m.SyncServer(ctx, srv.ID, "poll")
				}
			}
		case <-pruneTick.C:
			if settings, err := m.store.GetSettings(); err == nil && settings.RetentionDays > 0 {
				if deleted, err := m.store.PruneOldRequests(settings.RetentionDays); err == nil && deleted > 0 {
					log.Printf("syncer: pruned %d requests older than %d days", deleted, settings.RetentionDays)
				}
			}
		}
	}
}

// --- Compression & Glob helpers ---

func discoverDirFiles(ctx context.Context, fs sshconn.LogFS, rootPath string, recursive bool, maxDepth int) ([]sshconn.FileMeta, error) {
	if !recursive {
		return fs.ListDir(rootPath)
	}
	if walker, ok := fs.(sshconn.FastRecursiveWalker); ok {
		return walker.WalkFiles(rootPath, maxDepth)
	}
	// Generic BFS walk over SFTP/LogFS with depth & cycle guard.
	type queueItem struct {
		dir   string
		depth int
	}
	visited := map[string]bool{rootPath: true}
	queue := []queueItem{{dir: rootPath, depth: 0}}
	var files []sshconn.FileMeta

	for len(queue) > 0 {
		if ctx.Err() != nil {
			return files, ctx.Err()
		}
		cur := queue[0]
		queue = queue[1:]
		entries, err := fs.ListDir(cur.dir)
		if err != nil {
			if cur.depth == 0 {
				return nil, err
			}
			continue
		}
		for _, e := range entries {
			if e.IsDir {
				if cur.depth < maxDepth && !visited[e.Path] {
					visited[e.Path] = true
					queue = append(queue, queueItem{dir: e.Path, depth: cur.depth + 1})
				}
				continue
			}
			files = append(files, e)
		}
	}
	return files, nil
}

func isRotatedPath(p string) bool {
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"))
	return storage.NormalizeLogStreamPath(cleaned) != cleaned
}

func compressedExt(p string) string {
	lower := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lower, ".gz"):
		return ".gz"
	case strings.HasSuffix(lower, ".bz2"):
		return ".bz2"
	case strings.HasSuffix(lower, ".xz"):
		return ".xz"
	default:
		return ""
	}
}

type nopCloser struct{ io.Reader }

func (nopCloser) Close() error { return nil }

func wrapDecompressor(r io.Reader, ext string) (io.ReadCloser, error) {
	switch ext {
	case ".gz":
		return gzip.NewReader(r)
	case ".bz2":
		return nopCloser{bzip2.NewReader(r)}, nil
	case ".xz":
		xr, err := xz.NewReader(r)
		if err != nil {
			return nil, err
		}
		return nopCloser{xr}, nil
	default:
		return nil, fmt.Errorf("unsupported compression %q", ext)
	}
}

func matchBasename(pattern, name string) (bool, error) {
	// Support comma-separated inclusion and !exclusion patterns, e.g.:
	// "*access.log*, !*-control.access.log*, !*-internal.access.log*"
	var includes, excludes []string
	for _, pat := range strings.Split(pattern, ",") {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if strings.HasPrefix(pat, "!") {
			if ex := strings.TrimSpace(pat[1:]); ex != "" {
				excludes = append(excludes, ex)
			}
		} else {
			includes = append(includes, pat)
		}
	}
	matchOne := func(pat string) (bool, error) {
		ok, err := path.Match(pat, name)
		if err != nil {
			ok, err = filepath.Match(pat, name)
		}
		return ok, err
	}
	for _, ex := range excludes {
		ok, err := matchOne(ex)
		if err != nil {
			return false, err
		}
		if ok {
			return false, nil
		}
	}
	if len(includes) == 0 {
		return true, nil
	}
	for _, inc := range includes {
		ok, err := matchOne(inc)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func parseExcludePaths(spec string) []string {
	var rules []string
	for _, r := range strings.Split(spec, ",") {
		r = strings.TrimSpace(r)
		if r != "" {
			rules = append(rules, r)
		}
	}
	return rules
}

func matchesExcludePaths(rules []string, reqPath string) bool {
	if len(rules) == 0 {
		return false
	}
	for _, rule := range rules {
		if reqPath == rule {
			return true
		}
		if strings.HasSuffix(rule, "/") && strings.HasPrefix(reqPath, rule) {
			return true
		}
		if strings.ContainsAny(rule, "*?[") {
			if ok, err := path.Match(rule, reqPath); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// Package api exposes the local HTTP JSON and SSE API for hoshi-logs.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/attribution"
	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
	"github.com/hoshimoe/hoshi-logs/internal/sshconn"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"github.com/hoshimoe/hoshi-logs/internal/syncer"
)

// Server wires all REST & SSE API routes onto an http.ServeMux.
type Server struct {
	store   *storage.Store
	syncer  *syncer.Manager
	geo     *geo.Resolver
	version string
}

func New(store *storage.Store, syncMgr *syncer.Manager, geoResolver *geo.Resolver, version string) *Server {
	return &Server{
		store:   store,
		syncer:  syncMgr,
		geo:     geoResolver,
		version: version,
	}
}

// Register mounts all API endpoints onto mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("GET /api/requests", s.handleRequests)
	mux.HandleFunc("GET /api/geo", s.handleGeo)
	mux.HandleFunc("GET /api/geo/detail", s.handleGeoDetail)
	mux.HandleFunc("GET /api/events/stream", s.handleEventsStream)

	mux.HandleFunc("GET /api/servers", s.handleListServers)
	mux.HandleFunc("POST /api/servers", s.handleCreateServer)
	mux.HandleFunc("GET /api/servers/{id}", s.handleGetServer)
	mux.HandleFunc("PUT /api/servers/{id}", s.handleUpdateServer)
	mux.HandleFunc("DELETE /api/servers/{id}", s.handleDeleteServer)
	mux.HandleFunc("POST /api/groups/rename", s.handleRenameGroup)

	mux.HandleFunc("POST /api/servers/{id}/sources", s.handleCreateSource)
	mux.HandleFunc("PUT /api/sources/{id}", s.handleUpdateSource)
	mux.HandleFunc("DELETE /api/sources/{id}", s.handleDeleteSource)

	mux.HandleFunc("POST /api/servers/{id}/sync", s.handleSyncServer)
	mux.HandleFunc("POST /api/sync/all", s.handleSyncAll)
	mux.HandleFunc("POST /api/servers/{id}/tail/start", s.handleTailStart)
	mux.HandleFunc("POST /api/servers/{id}/tail/stop", s.handleTailStop)
	mux.HandleFunc("POST /api/servers/{id}/credentials", s.handleSetCredentials)
	mux.HandleFunc("POST /api/servers/{id}/trust-hostkey", s.handleTrustHostKey)

	mux.HandleFunc("GET /api/ssh/hosts", s.handleSSHHosts)
	mux.HandleFunc("POST /api/ssh/test", s.handleSSHTest)
	mux.HandleFunc("POST /api/ssh/browse", s.handleSSHBrowse)
	mux.HandleFunc("POST /api/parser/test", s.handleParserTest)

	mux.HandleFunc("GET /api/sync/runs", s.handleSyncRuns)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handleSaveSettings)
	mux.HandleFunc("POST /api/geo/mmdb/update", s.handleUpdateMMDB)
	mux.HandleFunc("POST /api/maintenance/prune", s.handlePrune)
}

// Middleware wraps the root handler with strict CSP, security headers, and
// same-origin CSRF protection for local loopback usage.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
				"connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; "+
				"form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")

		// Guard mutating methods against cross-origin browser requests (CSRF / DNS rebinding).
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete || r.Method == http.MethodPatch {
			if origin := r.Header.Get("Origin"); origin != "" {
				if !sameHostOrigin(origin, r.Host) {
					writeError(w, http.StatusForbidden, "cross-origin mutating request rejected")
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func sameHostOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, host)
}

// --- Handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	servers, _ := s.store.ListServers()
	var geoStatus geo.Status
	if s.geo != nil {
		geoStatus = s.geo.Status()
	}
	syncActive, syncDone, syncTotal := s.syncer.SyncState()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"version":         s.version,
		"server_count":    len(servers),
		"tailing_servers": s.syncer.TailingServers(),
		"sync_active":     syncActive,
		"sync_done":       syncDone,
		"sync_total":      syncTotal,
		"geo":             geoStatus,
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	f := s.parseFilter(r)
	stats, err := s.store.Stats(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request) {
	f := s.parseFilter(r)
	res, err := s.store.QueryRequests(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGeo(w http.ResponseWriter, r *http.Request) {
	f := s.parseFilter(r)
	countries, err := s.store.GeoAggregate(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cities, err := s.store.GeoCities(f, 80)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var total, resolvedIPs int64
	for _, c := range countries {
		total += c.Count
		resolvedIPs += c.UniqueIPs
	}
	privateReqs, _ := s.store.GeoPrivateRequests(f)
	unresolvedIPs, _ := s.store.CountUnresolvedIPs()
	writeJSON(w, http.StatusOK, map[string]any{
		"countries":        countries,
		"cities":           cities,
		"total":            total,
		"private_requests": privateReqs,
		"resolved_ips":     resolvedIPs,
		"unresolved_ips":   unresolvedIPs,
	})
}

func (s *Server) handleGeoDetail(w http.ResponseWriter, r *http.Request) {
	f := s.parseFilter(r)
	cc := strings.TrimSpace(r.URL.Query().Get("country"))
	if cc == "" {
		writeError(w, http.StatusBadRequest, "country query parameter is required")
		return
	}
	detail, err := s.store.GeoCountryDetail(f, cc)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleEventsStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.syncer.Subscribe()
	defer unsub()

	// Send initial comment so EventSource fires onopen immediately.
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-ch:
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}

// --- Servers & Sources ---

type serverView struct {
	storage.Server
	Tailing bool `json:"tailing"`
}

func (s *Server) handleListServers(w http.ResponseWriter, r *http.Request) {
	servers, err := s.store.ListServers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	views := make([]serverView, 0, len(servers))
	for _, srv := range servers {
		views = append(views, serverView{
			Server:  srv,
			Tailing: s.syncer.IsTailing(srv.ID),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": views})
}

func (s *Server) handleGetServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	srv, err := s.store.GetServer(id)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, serverView{Server: srv, Tailing: s.syncer.IsTailing(srv.ID)})
}

func (s *Server) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	var in storage.Server
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "server name is required")
		return
	}
	if in.Transport == "" {
		in.Transport = storage.TransportSSH
	}
	if in.Transport == storage.TransportSSH && strings.TrimSpace(in.Host) == "" && strings.TrimSpace(in.SSHAlias) == "" {
		writeError(w, http.StatusBadRequest, "SSH server requires host or ssh_alias")
		return
	}
	created, err := s.store.CreateServer(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if created.Enabled && created.LiveTail {
		_ = s.syncer.StartTail(created.ID)
	}
	writeJSON(w, http.StatusCreated, serverView{Server: created, Tailing: s.syncer.IsTailing(created.ID)})
}

func (s *Server) handleUpdateServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in storage.Server
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ID = id
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "server name is required")
		return
	}
	updated, err := s.store.UpdateServer(in)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !updated.Enabled || !updated.LiveTail {
		if s.syncer.IsTailing(updated.ID) && !updated.LiveTail {
			s.syncer.StopTail(updated.ID)
		}
	} else if updated.Enabled && updated.LiveTail && !s.syncer.IsTailing(updated.ID) {
		_ = s.syncer.StartTail(updated.ID)
	}
	writeJSON(w, http.StatusOK, serverView{Server: updated, Tailing: s.syncer.IsTailing(updated.ID)})
}

func (s *Server) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	purge := r.URL.Query().Get("purge") == "1" || r.URL.Query().Get("purge") == "true"
	s.syncer.StopTail(id)
	s.syncer.SetCredentials(id, sshconn.Credentials{})
	err := s.store.DeleteServer(id, purge)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleRenameGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.RenameServerGroup(req.From, req.To)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "from": req.From, "to": strings.TrimSpace(req.To)})
}

func (s *Server) handleCreateSource(w http.ResponseWriter, r *http.Request) {
	serverID := r.PathValue("id")
	if _, err := s.store.GetServer(serverID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var in storage.LogSource
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ServerID = serverID
	if strings.TrimSpace(in.Path) == "" {
		writeError(w, http.StatusBadRequest, "log path is required")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = path.Base(strings.ReplaceAll(in.Path, `\`, "/"))
	}
	created, err := s.store.CreateSource(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in storage.LogSource
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	in.ID = id
	if strings.TrimSpace(in.Path) == "" {
		writeError(w, http.StatusBadRequest, "log path is required")
		return
	}
	updated, err := s.store.UpdateSource(in)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	purge := r.URL.Query().Get("purge") == "1" || r.URL.Query().Get("purge") == "true"
	err := s.store.DeleteSource(id, purge)
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "source not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Sync, Tail & Credentials ---

func (s *Server) handleSyncServer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.URL.Query().Get("reset") == "1" {
		_ = s.store.ResetCursors(id)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	run := s.syncer.SyncServer(ctx, id, "manual")
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleSyncAll(w http.ResponseWriter, r *http.Request) {
	trigger := strings.TrimSpace(r.URL.Query().Get("trigger"))
	switch trigger {
	case "focus", "poll", "startup", "cli":
	default:
		trigger = "manual"
	}
	group := strings.TrimSpace(r.URL.Query().Get("group"))
	if trigger == "focus" && s.syncer.ShouldSkipFocusSync(group) {
		writeJSON(w, http.StatusOK, map[string]any{"runs": []storage.SyncRun{}, "trigger": trigger, "group": group, "skipped": true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	runs := s.syncer.SyncGroup(ctx, group, trigger)
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "trigger": trigger, "group": group})
}

func (s *Server) handleTailStart(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.syncer.StartTail(id); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "tailing", "server_id": id})
}

func (s *Server) handleTailStop(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.syncer.StopTail(id)
	writeJSON(w, http.StatusOK, map[string]any{"status": "idle", "server_id": id})
}

func (s *Server) handleSetCredentials(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var creds sshconn.Credentials
	if err := decodeJSON(r, &creds); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.syncer.SetCredentials(id, creds)
	writeJSON(w, http.StatusOK, map[string]string{"status": "stored_in_memory"})
}

func (s *Server) handleTrustHostKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Fingerprint) == "" {
		writeError(w, http.StatusBadRequest, "fingerprint is required")
		return
	}
	if err := s.store.PinServerFingerprint(id, strings.TrimSpace(in.Fingerprint)); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "trusted", "fingerprint": in.Fingerprint})
}

// --- SSH Helpers & Parser Tester ---

func (s *Server) handleSSHHosts(w http.ResponseWriter, r *http.Request) {
	settings, _ := s.store.GetSettings()
	hosts, err := sshconn.ListSSHHosts(settings.SSHConfigPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config_path": effectiveConfigPath(settings.SSHConfigPath),
		"hosts":       hosts,
	})
}

func effectiveConfigPath(custom string) string {
	if strings.TrimSpace(custom) != "" {
		return sshconn.ExpandPath(custom)
	}
	return sshconn.DefaultSSHConfigPath()
}

func (s *Server) handleSSHTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerID string              `json:"server_id"`
		Server   *storage.Server     `json:"server"`
		Creds    sshconn.Credentials `json:"credentials"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var srv storage.Server
	if req.Server != nil {
		srv = *req.Server
	} else if req.ServerID != "" {
		var err error
		srv, err = s.store.GetServer(req.ServerID)
		if err != nil {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
	} else {
		writeError(w, http.StatusBadRequest, "server or server_id required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	opts := s.syncer.DialOptions(srv.ID, &req.Creds)
	res := sshconn.TestServer(ctx, srv, opts)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSSHBrowse(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ServerID string              `json:"server_id"`
		Server   *storage.Server     `json:"server"`
		Path     string              `json:"path"`
		Creds    sshconn.Credentials `json:"credentials"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var srv storage.Server
	if req.Server != nil {
		srv = *req.Server
	} else if req.ServerID != "" {
		var err error
		srv, err = s.store.GetServer(req.ServerID)
		if err != nil {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
	} else {
		writeError(w, http.StatusBadRequest, "server or server_id required")
		return
	}

	targetPath := strings.TrimSpace(req.Path)
	if targetPath == "" {
		if srv.Transport == storage.TransportLocal {
			targetPath = "."
		} else {
			targetPath = "/var/log"
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	var logFS sshconn.LogFS
	var sshConn *sshconn.Connection
	if srv.Transport == storage.TransportLocal {
		logFS = sshconn.NewLocalFS()
	} else {
		var err error
		sshConn, err = sshconn.Dial(ctx, srv, s.syncer.DialOptions(srv.ID, &req.Creds))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		defer sshConn.Close()
		logFS, err = sshConn.OpenLogFS(srv.ReadMode, srv.UseSudo)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		defer logFS.Close()
	}

	entries, err := logFS.ListDir(targetPath)
	if err != nil && sshConn != nil && srv.ReadMode == storage.ReadModeAuto && logFS.Mode() == "sftp" && sshconn.IsPermissionError(err) {
		entries, err = sshconn.NewExecFS(sshConn.Client, srv.UseSudo).ListDir(targetPath)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	var parent string
	if srv.Transport == storage.TransportLocal {
		abs, _ := filepath.Abs(targetPath)
		targetPath = abs
		p := filepath.Dir(abs)
		if p != abs {
			parent = p
		}
	} else {
		targetPath = path.Clean(targetPath)
		p := path.Dir(targetPath)
		if p != targetPath {
			parent = p
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":    targetPath,
		"parent":  parent,
		"mode":    logFS.Mode(),
		"entries": entries,
	})
}

func (s *Server) handleParserTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Format parser.FormatConfig `json:"format"`
		Line   string              `json:"line"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := parser.New(req.Format)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	entry, err := p.Parse(req.Line)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "parser": p.Name(), "error": err.Error()})
		return
	}
	attr := attribution.Classify(entry.UserAgent)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"parser":      p.Name(),
		"entry":       entry,
		"attribution": attr,
	})
}

// --- History, Settings & Maintenance ---

func (s *Server) handleSyncRuns(w http.ResponseWriter, r *http.Request) {
	serverID := r.URL.Query().Get("server_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := s.store.ListSyncRuns(serverID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var geoStatus geo.Status
	if s.geo != nil {
		geoStatus = s.geo.Status()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings":   cfg,
		"geo_status": geoStatus,
	})
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var cfg storage.AppSettings
	if err := decodeJSON(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if cfg.RetentionDays < 0 {
		cfg.RetentionDays = 0
	}
	if err := s.store.SaveSettings(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.geo != nil {
		s.geo.Configure(geo.Config{
			Mode:           cfg.GeoMode,
			CityMMDBPath:   cfg.CityMMDBPath,
			ASNMMDBPath:    cfg.ASNMMDBPath,
			AutoUpdateMMDB: cfg.AutoUpdateMMDB,
			OnlineEndpoint: cfg.GeoEndpoint,
		})
		if cfg.AutoUpdateMMDB && (cfg.GeoMode == geo.ModeHybrid || cfg.GeoMode == geo.ModeMMDB) {
			go func() {
				bgCtx, bgCancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer bgCancel()
				_ = s.geo.EnsureMMDB(bgCtx, false)
			}()
		}
	}
	var geoStatus geo.Status
	if s.geo != nil {
		geoStatus = s.geo.Status()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"settings":   cfg,
		"geo_status": geoStatus,
	})
}

func (s *Server) handleUpdateMMDB(w http.ResponseWriter, r *http.Request) {
	if s.geo == nil {
		writeError(w, http.StatusBadRequest, "geo resolver unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	err := s.geo.EnsureMMDB(ctx, true)
	status := s.geo.Status()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"status":     "error",
			"error":      err.Error(),
			"geo_status": status,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"geo_status": status,
	})
}

func (s *Server) handlePrune(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	days := cfg.RetentionDays
	if v := r.URL.Query().Get("days"); v != "" {
		if d, err := strconv.Atoi(v); err == nil && d > 0 {
			days = d
		}
	}
	deleted, err := s.store.PruneOldRequests(days)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "retention_days": days})
}

// --- Query Filter Parser ---

func splitFilterValues(vals []string) (positives []string, excludes []string) {
	for _, raw := range vals {
		for _, term := range strings.Split(raw, ",") {
			term = strings.TrimSpace(term)
			if term == "" {
				continue
			}
			if strings.HasPrefix(term, "!") {
				if v := strings.TrimSpace(term[1:]); v != "" {
					excludes = append(excludes, v)
				}
			} else {
				positives = append(positives, term)
			}
		}
	}
	return positives, excludes
}

func firstOrEmpty(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

func (s *Server) parseFilter(r *http.Request) storage.QueryFilter {
	q := r.URL.Query()
	var f storage.QueryFilter

	f.ServerIDs, f.ExcludeServerIDs = splitFilterValues(q["server"])
	if len(f.ServerIDs) == 0 {
		if grp := strings.TrimSpace(q.Get("group")); grp != "" {
			if servers, err := s.store.ListServers(); err == nil {
				var matched []string
				for _, srv := range servers {
					g := strings.TrimSpace(srv.GroupName)
					if grp == "__ungrouped__" {
						if g == "" {
							matched = append(matched, srv.ID)
						}
					} else if strings.EqualFold(g, grp) {
						matched = append(matched, srv.ID)
					}
				}
				if len(matched) == 0 {
					matched = []string{"__no_matching_group_server__"}
				}
				f.ServerIDs = matched
			}
		}
	}
	f.SourceIDs, _ = splitFilterValues(q["source"])

	ipPos, ipExcl := splitFilterValues(q["ip"])
	f.IP, f.ExcludeIP = firstOrEmpty(ipPos), ipExcl

	pathPos, pathExcl := splitFilterValues(q["path"])
	f.Path, f.ExcludePath = firstOrEmpty(pathPos), pathExcl

	vhPos, vhExcl := splitFilterValues(q["vhost"])
	f.VHost, f.ExcludeVHost = firstOrEmpty(vhPos), vhExcl

	refPos, refExcl := splitFilterValues(q["referer"])
	f.RefererHost, f.ExcludeRefererHost = firstOrEmpty(refPos), refExcl

	methPos, methExcl := splitFilterValues(q["method"])
	f.Method, f.ExcludeMethod = firstOrEmpty(methPos), methExcl

	osPos, osExcl := splitFilterValues(q["os"])
	f.OS, f.ExcludeOS = firstOrEmpty(osPos), osExcl

	brPos, brExcl := splitFilterValues(q["browser"])
	f.Browser, f.ExcludeBrowser = firstOrEmpty(brPos), brExcl

	ctPos, ctExcl := splitFilterValues(q["client_type"])
	f.ClientType, f.ExcludeClientType = firstOrEmpty(ctPos), ctExcl

	botPos, botExcl := splitFilterValues(q["bot"])
	f.BotName, f.ExcludeBotName = firstOrEmpty(botPos), botExcl

	ccPos, ccExcl := splitFilterValues(q["country"])
	f.CountryCode, f.ExcludeCountryCode = firstOrEmpty(ccPos), ccExcl

	netPos, netExcl := splitFilterValues(q["network"])
	f.NetworkType, f.ExcludeNetworkType = firstOrEmpty(netPos), netExcl

	f.Query = strings.TrimSpace(q.Get("query"))
	f.Search = strings.TrimSpace(q.Get("q"))
	f.StatusClass = strings.TrimSpace(q.Get("status_class"))

	stPos, stExcl := splitFilterValues(q["status"])
	if len(stPos) > 0 {
		low := strings.ToLower(stPos[0])
		if strings.HasSuffix(low, "xx") || low == "err" || low == "error" || low == "errors" || low == "4xx+5xx" {
			f.StatusClass = low
		} else {
			f.Status, _ = strconv.Atoi(stPos[0])
		}
	}
	for _, v := range stExcl {
		if n, err := strconv.Atoi(v); err == nil {
			f.ExcludeStatus = append(f.ExcludeStatus, n)
		}
	}

	// Time window: supports unix seconds, ISO dates, or relative range (1h, 6h, 24h, 7d, 30d, all)
	if rng := strings.TrimSpace(q.Get("range")); rng != "" && rng != "all" {
		now := time.Now().UTC()
		switch rng {
		case "1h":
			f.StartUnix = now.Add(-1 * time.Hour).Unix()
		case "6h":
			f.StartUnix = now.Add(-6 * time.Hour).Unix()
		case "24h":
			f.StartUnix = now.Add(-24 * time.Hour).Unix()
		case "7d":
			f.StartUnix = now.Add(-7 * 24 * time.Hour).Unix()
		case "30d":
			f.StartUnix = now.Add(-30 * 24 * time.Hour).Unix()
		}
	}
	if v := strings.TrimSpace(q.Get("start")); v != "" {
		if ts := parseTimeParam(v, false); ts > 0 {
			f.StartUnix = ts
		}
	}
	if v := strings.TrimSpace(q.Get("end")); v != "" {
		if ts := parseTimeParam(v, true); ts > 0 {
			f.EndUnix = ts
		}
	}

	if v := q.Get("limit"); v != "" {
		f.Limit, _ = strconv.Atoi(v)
	}
	if v := q.Get("offset"); v != "" {
		f.Offset, _ = strconv.Atoi(v)
	}
	return f
}

func parseTimeParam(v string, endOfDay bool) int64 {
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
		return n
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC().Unix()
	}
	if t, err := time.Parse("2006-01-02", v); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Second).Unix()
		}
		return t.UTC().Unix()
	}
	return 0
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 2<<20))
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

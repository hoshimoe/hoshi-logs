// Package geo resolves client IP geolocation, ASN, and network attribution
// using offline MaxMind DB (.mmdb) files first, with an optional rate-limited
// online provider fallback.
package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/attribution"
	"github.com/oschwald/maxminddb-golang"
)

// DefaultOnlineEndpoint uses ipwho.is over HTTPS (free, no API key required, includes ASN/org).
const DefaultOnlineEndpoint = "https://ipwho.is/{ip}"

// Mode controls how unresolved client IPs are enriched.
const (
	ModeOff    = "off"
	ModeMMDB   = "mmdb"
	ModeOnline = "online"
	ModeHybrid = "hybrid" // Try MMDB first; fall back to online if missing
)

// Intel holds cached IP attribution metadata.
type Intel struct {
	IP          string  `json:"ip"`
	CountryCode string  `json:"country_code"`
	Country     string  `json:"country"`
	Region      string  `json:"region"`
	City        string  `json:"city"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	ASN         uint    `json:"asn"`
	Org         string  `json:"org"`
	NetworkType string  `json:"network_type"`
	Provider    string  `json:"provider"`
	Status      string  `json:"status"` // ok | private | fail
}

// Store defines the persistence methods needed by Resolver.
type Store interface {
	DistinctUnresolvedIPs(limit int) ([]string, error)
	UpsertIPIntel(entry Intel) error
}

// Config configures the Resolver at startup or runtime reload.
type Config struct {
	Mode           string        `json:"geo_mode"`         // off | mmdb | online | hybrid
	CityMMDBPath   string        `json:"mmdb_city_path"`   // Custom path to GeoLite2-City/Country or DB-IP MMDB
	ASNMMDBPath    string        `json:"mmdb_asn_path"`    // Custom path to GeoLite2-ASN or DB-IP ASN MMDB
	AutoUpdateMMDB bool          `json:"auto_update_mmdb"` // Auto-download & monthly update free DB-IP Lite MMDBs
	OnlineEndpoint string        `json:"geo_endpoint"`     // URL template with {ip}
	DataDir        string        `json:"-"`                // Managed local directory for auto-downloaded MMDBs
	MMDBBaseURL    string        `json:"-"`                // Optional mirror/test override for DB-IP Lite base URL
	OnMMDBUpdated  func()        `json:"-"`                // Optional callback when managed MMDBs finish updating
	BatchSize      int           `json:"-"`
	ScanInterval   time.Duration `json:"-"`
	OnlineDelay    time.Duration `json:"-"`
}

// Resolver enriches unresolved IPs asynchronously and supports instant MMDB lookups.
type Resolver struct {
	store  Store
	client *http.Client

	mu          sync.RWMutex
	cfg         Config
	cityDB      *maxminddb.Reader
	asnDB       *maxminddb.Reader
	cityActive  string
	asnActive   string
	cityManaged bool
	asnManaged  bool
	cityErr     string
	asnErr      string
	meta        MMDBMetadata
	updateErr   string

	updateMu sync.Mutex
	updating bool

	wakeCh chan struct{}
}

// New creates a new Resolver with initial configuration.
func New(store Store, cfg Config) *Resolver {
	r := &Resolver{
		store:  store,
		client: &http.Client{Timeout: 8 * time.Second},
		wakeCh: make(chan struct{}, 1),
	}
	r.Configure(cfg)
	return r
}

// Configure updates runtime geo settings and reloads MMDB readers if paths changed.
func (r *Resolver) Configure(cfg Config) {
	if cfg.Mode == "" {
		cfg.Mode = ModeHybrid
	}
	if strings.TrimSpace(cfg.OnlineEndpoint) == "" {
		cfg.OnlineEndpoint = DefaultOnlineEndpoint
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 60
	}
	if cfg.ScanInterval <= 0 {
		cfg.ScanInterval = 20 * time.Second
	}
	if cfg.OnlineDelay <= 0 {
		cfg.OnlineDelay = 500 * time.Millisecond
	}

	r.mu.Lock()
	// Preserve runtime-wired DataDir / MMDBBaseURL / OnMMDBUpdated across Settings updates when omitted.
	if cfg.DataDir == "" {
		cfg.DataDir = r.cfg.DataDir
	}
	if cfg.MMDBBaseURL == "" {
		cfg.MMDBBaseURL = r.cfg.MMDBBaseURL
	}
	if cfg.OnMMDBUpdated == nil {
		cfg.OnMMDBUpdated = r.cfg.OnMMDBUpdated
	}
	r.cfg = cfg
	r.meta = loadMMDBMeta(cfg.DataDir)

	effCity := strings.TrimSpace(cfg.CityMMDBPath)
	cityManaged := false
	if effCity == "" && cfg.DataDir != "" {
		if managed := r.managedCityPath(cfg.DataDir); fileExistsNonEmpty(managed) {
			effCity = managed
			cityManaged = true
		}
	}

	effASN := strings.TrimSpace(cfg.ASNMMDBPath)
	asnManaged := false
	if effASN == "" && cfg.DataDir != "" {
		if managed := r.managedASNPath(cfg.DataDir); fileExistsNonEmpty(managed) {
			effASN = managed
			asnManaged = true
		}
	}

	if effCity != r.cityActive || (effCity != "" && r.cityDB == nil) {
		if r.cityDB != nil {
			_ = r.cityDB.Close()
			r.cityDB = nil
		}
		r.cityActive = effCity
		r.cityManaged = cityManaged
		r.cityErr = ""
		if effCity != "" {
			db, err := maxminddb.Open(effCity)
			if err != nil {
				r.cityErr = err.Error()
			} else {
				r.cityDB = db
			}
		}
	}

	if effASN != r.asnActive || (effASN != "" && r.asnDB == nil) {
		if r.asnDB != nil {
			_ = r.asnDB.Close()
			r.asnDB = nil
		}
		r.asnActive = effASN
		r.asnManaged = asnManaged
		r.asnErr = ""
		if effASN != "" {
			db, err := maxminddb.Open(effASN)
			if err != nil {
				r.asnErr = err.Error()
			} else {
				r.asnDB = db
			}
		}
	}
	r.mu.Unlock()
	r.Trigger()
}

// Status reports whether MMDB readers are loaded and auto-update metadata for diagnostics in the UI.
type Status struct {
	Mode        string `json:"mode"`
	CityLoaded  bool   `json:"city_loaded"`
	CityManaged bool   `json:"city_managed"`
	CityEdition string `json:"city_edition,omitempty"`
	CityError   string `json:"city_error,omitempty"`
	ASNLoaded   bool   `json:"asn_loaded"`
	ASNManaged  bool   `json:"asn_managed"`
	ASNEdition  string `json:"asn_edition,omitempty"`
	ASNError    string `json:"asn_error,omitempty"`
	AutoUpdate  bool   `json:"auto_update"`
	Updating    bool   `json:"updating"`
	UpdatedAt   int64  `json:"updated_at,omitempty"`
	UpdateError string `json:"update_error,omitempty"`
	Provider    string `json:"provider,omitempty"`
	DataDir     string `json:"data_dir,omitempty"`
}

func (r *Resolver) Status() Status {
	r.updateMu.Lock()
	updating := r.updating
	r.updateMu.Unlock()

	r.mu.RLock()
	defer r.mu.RUnlock()
	updErr := r.updateErr
	if updErr == "" {
		updErr = r.meta.LastError
	}
	return Status{
		Mode:        r.cfg.Mode,
		CityLoaded:  r.cityDB != nil,
		CityManaged: r.cityManaged,
		CityEdition: r.meta.CityEdition,
		CityError:   r.cityErr,
		ASNLoaded:   r.asnDB != nil,
		ASNManaged:  r.asnManaged,
		ASNEdition:  r.meta.ASNEdition,
		ASNError:    r.asnErr,
		AutoUpdate:  r.cfg.AutoUpdateMMDB,
		Updating:    updating,
		UpdatedAt:   r.meta.UpdatedAt,
		UpdateError: updErr,
		Provider:    r.meta.Provider,
		DataDir:     r.cfg.DataDir,
	}
}

// Trigger nudges the background resolver to process newly synced IPs immediately.
func (r *Resolver) Trigger() {
	select {
	case r.wakeCh <- struct{}{}:
	default:
	}
}

// SetOnMMDBUpdated registers a callback invoked after managed MMDB files finish updating.
func (r *Resolver) SetOnMMDBUpdated(fn func()) {
	r.mu.Lock()
	r.cfg.OnMMDBUpdated = fn
	r.mu.Unlock()
}

// Close closes any open MMDB handles.
func (r *Resolver) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cityDB != nil {
		_ = r.cityDB.Close()
		r.cityDB = nil
	}
	if r.asnDB != nil {
		_ = r.asnDB.Close()
		r.asnDB = nil
	}
}

// Run loops until ctx is cancelled, auto-updating managed MMDB files and resolving uncached IPs.
func (r *Resolver) Run(ctx context.Context) {
	// Kick off initial managed MMDB auto-download / freshness check asynchronously.
	go func() {
		_ = r.EnsureMMDB(ctx, false)
	}()

	mmdbTick := time.NewTicker(24 * time.Hour)
	defer mmdbTick.Stop()

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-mmdbTick.C:
			go func() {
				_ = r.EnsureMMDB(ctx, false)
			}()
			continue
		case <-r.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}

		hasMore, err := r.resolveBatch(ctx)
		if err != nil {
			log.Printf("geo: batch paused: %v", err)
		}

		r.mu.RLock()
		interval := r.cfg.ScanInterval
		hasCity := r.cityDB != nil
		r.mu.RUnlock()

		nextWait := interval
		switch {
		case err != nil:
			if nextWait < 30*time.Second {
				nextWait = 30 * time.Second
			}
		case hasMore:
			if hasCity {
				nextWait = 50 * time.Millisecond // Drain thousands of IPs offline in seconds
			} else {
				nextWait = 2 * time.Second
			}
		}
		timer.Reset(nextWait)
	}
}

// ResolveBatch processes up to cfg.BatchSize unresolved IPs.
func (r *Resolver) ResolveBatch(ctx context.Context) error {
	_, err := r.resolveBatch(ctx)
	return err
}

func (r *Resolver) resolveBatch(ctx context.Context) (bool, error) {
	r.mu.RLock()
	cfg := r.cfg
	hasMMDB := r.cityDB != nil || r.asnDB != nil
	r.mu.RUnlock()

	if cfg.Mode == ModeOff {
		return false, nil
	}
	if cfg.Mode == ModeMMDB && !hasMMDB {
		return false, nil
	}

	limit := cfg.BatchSize
	if hasMMDB && (cfg.Mode == ModeMMDB || (cfg.Mode == ModeHybrid && r.hasCityDB())) {
		limit = 500 // MMDB lookups are sub-millisecond offline
	}

	ips, err := r.store.DistinctUnresolvedIPs(limit)
	if err != nil {
		return false, err
	}

	sentOnline := 0
	for _, ipStr := range ips {
		select {
		case <-ctx.Done():
			return false, nil
		default:
		}

		if local, ok := classifyLocalIP(ipStr); ok {
			_ = r.store.UpsertIPIntel(local)
			continue
		}

		// Try offline MMDB first when available
		if hasMMDB && (cfg.Mode == ModeMMDB || cfg.Mode == ModeHybrid) {
			if intel, ok := r.lookupMMDB(ipStr); ok {
				_ = r.store.UpsertIPIntel(intel)
				continue
			}
			if cfg.Mode == ModeMMDB {
				_ = r.store.UpsertIPIntel(Intel{
					IP:          ipStr,
					NetworkType: attribution.NetUnknown,
					Provider:    "mmdb",
					Status:      "fail",
				})
				continue
			}
		}

		// Online fallback (skip while managed offline MMDB is actively downloading to avoid wasting online quota)
		if cfg.Mode == ModeOnline || cfg.Mode == ModeHybrid {
			if cfg.Mode == ModeHybrid && r.IsUpdating() {
				return false, nil
			}
			intel, err := r.lookupOnline(ctx, cfg.OnlineEndpoint, ipStr)
			if err != nil {
				if sentOnline == 0 {
					return false, err
				}
				return false, err
			}
			_ = r.store.UpsertIPIntel(intel)
			sentOnline++
			select {
			case <-ctx.Done():
				return false, nil
			case <-time.After(cfg.OnlineDelay):
			}
		}
	}
	return len(ips) >= limit, nil
}

func (r *Resolver) hasCityDB() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cityDB != nil
}

// IsUpdating reports whether managed MMDB databases are currently being downloaded.
func (r *Resolver) IsUpdating() bool {
	r.updateMu.Lock()
	defer r.updateMu.Unlock()
	return r.updating
}

type mmdbCityRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
	Subdivisions []struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"subdivisions"`
	City struct {
		Names map[string]string `maxminddb:"names"`
	} `maxminddb:"city"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude"`
		Longitude float64 `maxminddb:"longitude"`
	} `maxminddb:"location"`
}

type mmdbASNRecord struct {
	ASN uint   `maxminddb:"autonomous_system_number"`
	Org string `maxminddb:"autonomous_system_organization"`
}

func (r *Resolver) lookupMMDB(ipStr string) (Intel, bool) {
	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return Intel{}, false
	}

	r.mu.RLock()
	cityDB := r.cityDB
	asnDB := r.asnDB
	r.mu.RUnlock()

	out := Intel{
		IP:       ipStr,
		Provider: "mmdb",
		Status:   "ok",
	}
	found := false

	if cityDB != nil {
		var rec mmdbCityRecord
		if err := cityDB.Lookup(parsed, &rec); err == nil && rec.Country.ISOCode != "" {
			out.CountryCode = rec.Country.ISOCode
			out.Country = rec.Country.Names["en"]
			if len(rec.Subdivisions) > 0 {
				out.Region = rec.Subdivisions[0].Names["en"]
			}
			out.City = rec.City.Names["en"]
			out.Lat = rec.Location.Latitude
			out.Lon = rec.Location.Longitude
			found = true
		}
	}

	if asnDB != nil {
		var rec mmdbASNRecord
		if err := asnDB.Lookup(parsed, &rec); err == nil && (rec.ASN > 0 || rec.Org != "") {
			out.ASN = rec.ASN
			out.Org = rec.Org
			found = true
		}
	}

	if !found {
		return Intel{}, false
	}
	out.NetworkType = attribution.ClassifyNetwork(ipStr, out.Org)
	return out, true
}

func (r *Resolver) lookupOnline(ctx context.Context, endpoint, ipStr string) (Intel, error) {
	target := strings.ReplaceAll(endpoint, "{ip}", url.PathEscape(ipStr))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Intel{}, err
	}
	req.Header.Set("User-Agent", "hoshi-logs/1.0")
	resp, err := r.client.Do(req)
	if err != nil {
		return Intel{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Intel{}, fmt.Errorf("geo endpoint HTTP %d", resp.StatusCode)
	}

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return Intel{}, err
	}

	// Support both ipwho.is (`success: true`) and ip-api.com (`status: "success"`) response schemas.
	if succ, ok := raw["success"].(bool); ok && !succ {
		return Intel{IP: ipStr, Provider: "online", Status: "fail", NetworkType: attribution.NetUnknown}, nil
	}
	if st, ok := raw["status"].(string); ok && st != "" && st != "success" {
		return Intel{IP: ipStr, Provider: "online", Status: "fail", NetworkType: attribution.NetUnknown}, nil
	}

	out := Intel{
		IP:          ipStr,
		CountryCode: strField(raw, "country_code", "countryCode"),
		Country:     strField(raw, "country"),
		Region:      strField(raw, "region", "regionName"),
		City:        strField(raw, "city"),
		Lat:         floatField(raw, "latitude", "lat"),
		Lon:         floatField(raw, "longitude", "lon"),
		Org:         strField(raw, "org", "isp"),
		Provider:    "online",
		Status:      "ok",
	}

	if conn, ok := raw["connection"].(map[string]any); ok {
		if asn := uint(floatField(conn, "asn")); asn > 0 {
			out.ASN = asn
		}
		if org := strField(conn, "org", "isp"); org != "" {
			out.Org = org
		}
	}

	if out.CountryCode == "" && out.Org == "" {
		out.Status = "fail"
	}
	out.NetworkType = attribution.ClassifyNetwork(ipStr, out.Org)
	return out, nil
}

func classifyLocalIP(ipStr string) (Intel, bool) {
	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return Intel{IP: ipStr, Provider: "local", NetworkType: attribution.NetUnknown, Status: "fail"}, true
	}
	if parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsLinkLocalUnicast() ||
		parsed.IsLinkLocalMulticast() || parsed.IsUnspecified() {
		return Intel{
			IP:          ipStr,
			CountryCode: "LAN",
			Country:     "Local Network",
			NetworkType: attribution.NetPrivate,
			Provider:    "local",
			Status:      "private",
		}, true
	}
	return Intel{}, false
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func floatField(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k].(float64); ok {
			return v
		}
	}
	return 0
}

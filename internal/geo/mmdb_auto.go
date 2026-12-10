package geo

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oschwald/maxminddb-golang"
)

// DefaultMMDBBaseURL serves free monthly DB-IP Lite MMDB databases (CC BY 4.0, no API key required).
const (
	DefaultMMDBBaseURL  = "https://download.db-ip.com/free"
	DefaultMMDBProvider = "DB-IP Lite (CC BY 4.0)"

	managedCityFilename = "dbip-city-lite.mmdb"
	managedASNFilename  = "dbip-asn-lite.mmdb"
	managedMetaFilename = "mmdb-meta.json"
)

// MMDBMetadata persists edition and update timestamps for auto-managed MMDB files.
type MMDBMetadata struct {
	CityEdition string `json:"city_edition,omitempty"`
	ASNEdition  string `json:"asn_edition,omitempty"`
	CitySize    int64  `json:"city_size,omitempty"`
	ASNSize     int64  `json:"asn_size,omitempty"`
	UpdatedAt   int64  `json:"updated_at,omitempty"`
	LastCheckAt int64  `json:"last_check_at,omitempty"`
	Provider    string `json:"provider,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

func (r *Resolver) managedCityPath(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, managedCityFilename)
}

func (r *Resolver) managedASNPath(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, managedASNFilename)
}

func loadMMDBMeta(dataDir string) MMDBMetadata {
	if strings.TrimSpace(dataDir) == "" {
		return MMDBMetadata{}
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, managedMetaFilename))
	if err != nil {
		return MMDBMetadata{}
	}
	var m MMDBMetadata
	_ = json.Unmarshal(raw, &m)
	return m
}

func saveMMDBMeta(dataDir string, meta MMDBMetadata) {
	if strings.TrimSpace(dataDir) == "" {
		return
	}
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dataDir, managedMetaFilename), raw, 0644)
}

func fileExistsNonEmpty(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Size() > 1024
}

// EnsureMMDB downloads or updates the managed DB-IP Lite City & ASN MMDB files
// into cfg.DataDir when auto-update is enabled (or force=true) and custom paths
// are not overriding them. Readers are hot-swapped atomically on completion.
func (r *Resolver) EnsureMMDB(ctx context.Context, force bool) error {
	r.mu.RLock()
	cfg := r.cfg
	r.mu.RUnlock()

	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil
	}
	if !force && (!cfg.AutoUpdateMMDB || cfg.Mode == ModeOff || cfg.Mode == ModeOnline) {
		return nil
	}

	manageCity := strings.TrimSpace(cfg.CityMMDBPath) == ""
	manageASN := strings.TrimSpace(cfg.ASNMMDBPath) == ""
	if !manageCity && !manageASN {
		return nil
	}

	r.updateMu.Lock()
	if r.updating {
		r.updateMu.Unlock()
		return nil
	}
	r.updating = true
	r.mu.Lock()
	r.updateErr = ""
	r.mu.Unlock()
	r.updateMu.Unlock()

	defer func() {
		r.updateMu.Lock()
		r.updating = false
		r.updateMu.Unlock()
	}()

	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		r.recordUpdateError(err)
		return err
	}

	now := time.Now().UTC()
	curYM := now.Format("2006-01")
	prevYM := now.AddDate(0, -1, 0).Format("2006-01")
	editions := []string{curYM, prevYM}

	meta := loadMMDBMeta(cfg.DataDir)
	cityTarget := r.managedCityPath(cfg.DataDir)
	asnTarget := r.managedASNPath(cfg.DataDir)

	needCity := manageCity && (force || !fileExistsNonEmpty(cityTarget) || meta.CityEdition != curYM)
	needASN := manageASN && (force || !fileExistsNonEmpty(asnTarget) || meta.ASNEdition != curYM)

	// Avoid hitting DB-IP CDN repeatedly on the 1st of a new month if we already checked within 12h and files exist.
	if !force && meta.LastCheckAt > 0 && now.Unix()-meta.LastCheckAt < 12*3600 {
		if fileExistsNonEmpty(cityTarget) {
			needCity = false
		}
		if fileExistsNonEmpty(asnTarget) {
			needASN = false
		}
	}

	if !needCity && !needASN {
		return nil
	}

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.MMDBBaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultMMDBBaseURL
	}

	dlClient := &http.Client{Timeout: 5 * time.Minute}
	var firstErr error
	updatedAny := false

	if needCity {
		ed, sz, err := r.downloadAndSwapMMDB(ctx, dlClient, baseURL, "dbip-city-lite", editions, cityTarget, true)
		if err != nil {
			log.Printf("geo: auto-update city MMDB failed: %v", err)
			firstErr = err
		} else {
			meta.CityEdition = ed
			meta.CitySize = sz
			meta.Provider = DefaultMMDBProvider
			updatedAny = true
			log.Printf("geo: updated managed City MMDB (%s, %.1f MiB)", ed, float64(sz)/(1024*1024))
		}
	}

	if needASN && ctx.Err() == nil {
		ed, sz, err := r.downloadAndSwapMMDB(ctx, dlClient, baseURL, "dbip-asn-lite", editions, asnTarget, false)
		if err != nil {
			log.Printf("geo: auto-update ASN MMDB failed: %v", err)
			if firstErr == nil {
				firstErr = err
			}
		} else {
			meta.ASNEdition = ed
			meta.ASNSize = sz
			meta.Provider = DefaultMMDBProvider
			updatedAny = true
			log.Printf("geo: updated managed ASN MMDB (%s, %.1f MiB)", ed, float64(sz)/(1024*1024))
		}
	}

	meta.LastCheckAt = now.Unix()
	if updatedAny {
		meta.UpdatedAt = now.Unix()
	}
	if firstErr != nil {
		meta.LastError = firstErr.Error()
		r.recordUpdateError(firstErr)
	} else {
		meta.LastError = ""
	}
	saveMMDBMeta(cfg.DataDir, meta)

	r.mu.Lock()
	r.meta = meta
	onUpdated := r.cfg.OnMMDBUpdated
	r.mu.Unlock()

	if updatedAny {
		r.Trigger()
		if onUpdated != nil {
			onUpdated()
		}
	}
	return firstErr
}

func (r *Resolver) recordUpdateError(err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	r.updateErr = err.Error()
	r.mu.Unlock()
}

func (r *Resolver) downloadAndSwapMMDB(
	ctx context.Context,
	client *http.Client,
	baseURL, prefix string,
	editions []string,
	destPath string,
	isCity bool,
) (string, int64, error) {
	var lastErr error
	for _, ym := range editions {
		url := fmt.Sprintf("%s/%s-%s.mmdb.gz", baseURL, prefix, ym)
		tmpPath := destPath + ".tmp"
		size, err := downloadGunzipToFile(ctx, client, url, tmpPath)
		if err != nil {
			_ = os.Remove(tmpPath)
			lastErr = err
			continue
		}

		// Validate the decompressed MMDB file before swapping.
		probe, err := maxminddb.Open(tmpPath)
		if err != nil {
			_ = os.Remove(tmpPath)
			lastErr = fmt.Errorf("validate %s: %w", prefix, err)
			continue
		}
		_ = probe.Close()

		if err := r.swapManagedReader(destPath, tmpPath, isCity); err != nil {
			_ = os.Remove(tmpPath)
			return "", 0, err
		}
		return ym, size, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no MMDB editions available for %s", prefix)
	}
	return "", 0, lastErr
}

func downloadGunzipToFile(ctx context.Context, client *http.Client, url, destTmp string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "hoshi-logs/1.0 (https://github.com/hoshimoe/hoshi-logs)")

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}

	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("gzip decode %s: %w", url, err)
	}
	defer gz.Close()

	f, err := os.Create(destTmp)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, gz)
	closeErr := f.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	return n, nil
}

// swapManagedReader closes any currently open MMDB handle pointing at destPath
// (required on Windows before replacing an mmap'd file), atomically swaps tmpPath
// into destPath, and immediately opens the new reader under lock.
func (r *Resolver) swapManagedReader(destPath, tmpPath string, isCity bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if isCity {
		if r.cityDB != nil {
			_ = r.cityDB.Close()
			r.cityDB = nil
		}
	} else {
		if r.asnDB != nil {
			_ = r.asnDB.Close()
			r.asnDB = nil
		}
	}

	backupPath := destPath + ".bak"
	hadOld := false
	if _, err := os.Stat(destPath); err == nil {
		_ = os.Remove(backupPath)
		if err := os.Rename(destPath, backupPath); err == nil {
			hadOld = true
		} else {
			_ = os.Remove(destPath)
		}
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		if hadOld {
			_ = os.Rename(backupPath, destPath)
		}
		return fmt.Errorf("replace %s: %w", destPath, err)
	}
	if hadOld {
		_ = os.Remove(backupPath)
	}

	db, err := maxminddb.Open(destPath)
	if err != nil {
		if isCity {
			r.cityErr = err.Error()
		} else {
			r.asnErr = err.Error()
		}
		return fmt.Errorf("reopen %s: %w", destPath, err)
	}

	if isCity {
		r.cityDB = db
		r.cityErr = ""
		r.cityManaged = true
	} else {
		r.asnDB = db
		r.asnErr = ""
		r.asnManaged = true
	}
	return nil
}

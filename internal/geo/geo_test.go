package geo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type memGeoStore struct {
	unresolved []string
	saved      map[string]Intel
}

func (m *memGeoStore) DistinctUnresolvedIPs(limit int) ([]string, error) {
	return m.unresolved, nil
}

func (m *memGeoStore) UpsertIPIntel(entry Intel) error {
	m.saved[entry.IP] = entry
	return nil
}

func TestResolveLocalAndOnline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"success": true,
			"country": "Japan",
			"country_code": "JP",
			"region": "Tokyo",
			"city": "Tokyo",
			"latitude": 35.6895,
			"longitude": 139.6917,
			"connection": {"asn": 13335, "org": "Cloudflare, Inc."}
		}`))
	}))
	defer srv.Close()

	st := &memGeoStore{
		unresolved: []string{"127.0.0.1", "203.0.113.10"},
		saved:      map[string]Intel{},
	}
	r := New(st, Config{
		Mode:           ModeOnline,
		OnlineEndpoint: srv.URL + "/{ip}",
		OnlineDelay:    time.Millisecond,
	})
	defer r.Close()

	if err := r.ResolveBatch(context.Background()); err != nil {
		t.Fatalf("ResolveBatch: %v", err)
	}

	lan := st.saved["127.0.0.1"]
	if lan.Status != "private" || lan.NetworkType != "private" {
		t.Fatalf("unexpected local IP intel: %+v", lan)
	}
	pub := st.saved["203.0.113.10"]
	if pub.Status != "ok" || pub.CountryCode != "JP" || pub.ASN != 13335 || pub.NetworkType != "cdn" {
		t.Fatalf("unexpected public IP intel: %+v", pub)
	}
}

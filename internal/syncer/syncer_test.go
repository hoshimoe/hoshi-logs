package syncer

import "testing"

func TestMatchBasenameInclusionsAndExclusions(t *testing.T) {
	pat := "*access.log*, !*-control.access.log*, !*-internal.access.log*"
	cases := []struct {
		name string
		want bool
	}{
		{"access.log", true},
		{"access.log.1", true},
		{"access.log.2.gz", true},
		{"site-a.access.log", true},
		{"site-a.access.log.1.gz", true},
		{"svc-control.access.log", false},
		{"svc-control.access.log.1", false},
		{"svc-control.access.log.2.gz", false},
		{"api-internal.access.log", false},
		{"error.log", false},
		{"error.log.1.gz", false},
	}

	for _, tc := range cases {
		got, err := matchBasename(pat, tc.name)
		if err != nil {
			t.Fatalf("matchBasename(%q, %q) err: %v", pat, tc.name, err)
		}
		if got != tc.want {
			t.Errorf("matchBasename(%q, %q) = %v, want %v", pat, tc.name, got, tc.want)
		}
	}
}

func TestMatchesExcludePaths(t *testing.T) {
	rules := parseExcludePaths("/healthz, /control/, /metrics*")
	cases := []struct {
		reqPath string
		want    bool
	}{
		{"/healthz", true},
		{"/control/v1/system", true},
		{"/metrics", true},
		{"/metrics/prom", false},
		{"/index.html", false},
		{"/healthz-custom", false},
	}
	for _, tc := range cases {
		if got := matchesExcludePaths(rules, tc.reqPath); got != tc.want {
			t.Errorf("matchesExcludePaths(%q) = %v, want %v", tc.reqPath, got, tc.want)
		}
	}
}

package parser

import (
	"testing"
	"time"
)

func TestAutoAndPresets(t *testing.T) {
	cases := []struct {
		name      string
		cfg       FormatConfig
		line      string
		wantIP    string
		wantVHost string
		wantRefH  string
		wantPath  string
		wantQuery string
		wantCode  int
		wantMs    int64
	}{
		{
			name:     "nginx combined auto",
			cfg:      FormatConfig{Engine: "auto"},
			line:     `203.0.113.10 - - [10/Dec/2026:05:10:00 +0900] "GET /blog/hello?ref=hn HTTP/2.0" 200 4120 "https://news.ycombinator.com/item?id=1" "Mozilla/5.0"`,
			wantIP:   "203.0.113.10",
			wantRefH: "news.ycombinator.com",
			wantPath: "/blog/hello", wantQuery: "ref=hn", wantCode: 200,
		},
		{
			name:      "nginx vhost_combined auto",
			cfg:       FormatConfig{Engine: "auto"},
			line:      `blog.hoshi.moe 198.51.100.25 - - [09/Dec/2026:20:10:00 +0000] "POST /api/sync HTTP/1.1" 201 128 "https://admin.hoshi.moe/" "curl/8.7.1" 0.145`,
			wantIP:    "198.51.100.25",
			wantVHost: "blog.hoshi.moe",
			wantRefH:  "admin.hoshi.moe",
			wantPath:  "/api/sync", wantCode: 201, wantMs: 145,
		},
		{
			name:      "apache vhost_combined with port",
			cfg:       FormatConfig{Engine: "auto"},
			line:      `docs.example.org:443 192.0.2.8 - - [09/Dec/2026:20:10:00 +0000] "GET /guide HTTP/1.1" 304 - "-" "Mozilla/5.0"`,
			wantIP:    "192.0.2.8",
			wantVHost: "docs.example.org",
			wantPath:  "/guide", wantCode: 304,
		},
		{
			name:     "apache common",
			cfg:      FormatConfig{Engine: "auto"},
			line:     `192.0.2.9 - frank [09/Dec/2026:20:10:00 +0000] "GET /index.html HTTP/1.0" 200 2326`,
			wantIP:   "192.0.2.9",
			wantPath: "/index.html", wantCode: 200,
		},
		{
			name:      "caddy json auto",
			cfg:       FormatConfig{Engine: "auto"},
			line:      `{"ts":1796847000.25,"status":200,"size":9876,"duration":0.042,"request":{"client_ip":"203.0.113.77","proto":"HTTP/3.0","method":"GET","host":"caddy.hoshi.moe","uri":"/feed.xml?limit=10","headers":{"Referer":["https://google.com/"],"User-Agent":["GPTBot/1.2"]}}}`,
			wantIP:    "203.0.113.77",
			wantVHost: "caddy.hoshi.moe",
			wantRefH:  "google.com",
			wantPath:  "/feed.xml", wantQuery: "limit=10", wantCode: 200, wantMs: 42,
		},
		{
			name:      "nginx json",
			cfg:       FormatConfig{Engine: "nginx", Preset: "json"},
			line:      `{"remote_addr":"198.51.100.3","time_iso8601":"2026-12-09T20:10:00+00:00","host":"api.hoshi.moe","request_method":"DELETE","request_uri":"/v1/item?id=5","status":"204","body_bytes_sent":"0","request_time":"0.088"}`,
			wantIP:    "198.51.100.3",
			wantVHost: "api.hoshi.moe",
			wantPath:  "/v1/item", wantQuery: "id=5", wantCode: 204, wantMs: 88,
		},
		{
			name:      "custom nginx $var",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$host $remote_addr [$time_iso8601] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent" $request_time`},
			line:      `cdn.hoshi.moe 203.0.113.5 [2026-12-09T20:10:00Z] "GET /img/a.webp HTTP/2.0" 200 10240 "https://hoshi.moe/" "Mozilla/5.0" 0.019`,
			wantIP:    "203.0.113.5",
			wantVHost: "cdn.hoshi.moe",
			wantRefH:  "hoshi.moe",
			wantPath:  "/img/a.webp", wantCode: 200, wantMs: 19,
		},
		{
			name:      "custom apache %format",
			cfg:       FormatConfig{Engine: "custom", Pattern: `%v %h %l %u %t "%r" %>s %b "%{Referer}i" "%{User-Agent}i" %D`},
			line:      `app.example.com 198.51.100.99 - - [09/Dec/2026:20:10:00 +0000] "GET /health HTTP/1.1" 200 12 "https://status.example.com/" "UptimeRobot/2.0" 35000`,
			wantIP:    "198.51.100.99",
			wantVHost: "app.example.com",
			wantRefH:  "status.example.com",
			wantPath:  "/health", wantCode: 200, wantMs: 35,
		},
		{
			name:      "custom nginx key-value gateway with multi-upstream",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$remote_addr peer=$realip_remote_addr host=$host [$time_local] "$request_method $uri $server_protocol" status=$status bytes=$body_bytes_sent upstream=$upstream_addr upstream_status=$upstream_status request_time=$request_time upstream_time=$upstream_response_time`},
			line:      `203.0.113.8 peer=198.51.100.2 host=blog.example.org [10/Dec/2026:22:52:09 +0900] "GET /posts/1 HTTP/2.0" status=200 bytes=1840 upstream=127.0.0.1:8080, 127.0.0.1:8081 upstream_status=502, 200 request_time=0.045 upstream_time=0.010, 0.032`,
			wantIP:    "203.0.113.8",
			wantVHost: "blog.example.org",
			wantPath:  "/posts/1", wantCode: 200, wantMs: 45,
		},
		{
			name:      "custom nginx quoted multi-token fields",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$remote_addr - $remote_user [$time_local] "$request_method $uri $server_protocol" $status $body_bytes_sent rt=$request_time urt="$upstream_response_time" req=$request_id host="$host" ref="$http_referer" slot=$slot node=$node rel="$rel" cfg="$cfg" ua="$http_user_agent"`},
			line:      `2001:db8::5 - - [10/Dec/2026:10:36:35 +0000] "GET /oauth/authorize HTTP/2.0" 200 1951 rt=0.012 urt="0.005, 0.007" req=abc123 host="id.example.org" ref="https://app.example.org/" slot=stable node=edge-01 rel="rev1, rev2" cfg="cfg1" ua="Mozilla/5.0 Chrome/131.0"`,
			wantIP:    "2001:db8::5",
			wantVHost: "id.example.org",
			wantRefH:  "app.example.org",
			wantPath:  "/oauth/authorize", wantCode: 200, wantMs: 12,
		},
		{
			name:      "custom nginx composite request with spaces in URI",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$remote_addr - $remote_user [$time_local] "$request_method $uri $server_protocol" $status $body_bytes_sent rt=$request_time urt="$upstream_response_time" req=$request_id host="$host" ref="$http_referer" ua="$http_user_agent"`},
			line:      `198.51.100.44 - - [10/Dec/2026:11:00:00 +0000] "GET /nice ports,/Trinity.txt.bak HTTP/1.0" 404 162 rt=0.001 urt="-" req=r1 host="example.org" ref="-" ua="Nmap"`,
			wantIP:    "198.51.100.44",
			wantVHost: "example.org",
			wantPath:  "/nice ports,/Trinity.txt.bak", wantCode: 404, wantMs: 1,
		},
		{
			name:      "custom nginx composite request with empty URI",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$remote_addr - $remote_user [$time_local] "$request_method $uri $server_protocol" $status $body_bytes_sent host="$host" ua="$http_user_agent"`},
			line:      `198.51.100.45 - - [10/Dec/2026:11:01:00 +0000] "GET  HTTP/1.1" 400 157 host="example.org" ua="-"`,
			wantIP:    "198.51.100.45",
			wantVHost: "example.org",
			wantPath:  "", wantCode: 400,
		},
		{
			name:      "custom nginx composite request with trailing space",
			cfg:       FormatConfig{Engine: "custom", Pattern: `$remote_addr - $remote_user [$time_local] "$request_method $uri $server_protocol" $status $body_bytes_sent host="$host" ua="$http_user_agent"`},
			line:      `198.51.100.46 - - [10/Dec/2026:11:02:00 +0000] "GET / HTTP/1.1 " 200 512 host="example.org" ua="curl/8.7.1"`,
			wantIP:    "198.51.100.46",
			wantVHost: "example.org",
			wantPath:  "/", wantCode: 200,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := New(tc.cfg)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			got, err := p.Parse(tc.line)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got.IP != tc.wantIP {
				t.Errorf("IP = %q, want %q", got.IP, tc.wantIP)
			}
			if got.VHost != tc.wantVHost {
				t.Errorf("VHost = %q, want %q", got.VHost, tc.wantVHost)
			}
			if got.RefererHost != tc.wantRefH {
				t.Errorf("RefererHost = %q, want %q", got.RefererHost, tc.wantRefH)
			}
			if got.Path != tc.wantPath || got.Query != tc.wantQuery {
				t.Errorf("Path?Query = %q?%q, want %q?%q", got.Path, got.Query, tc.wantPath, tc.wantQuery)
			}
			if got.Status != tc.wantCode {
				t.Errorf("Status = %d, want %d", got.Status, tc.wantCode)
			}
			if got.RequestTimeMs != tc.wantMs {
				t.Errorf("RequestTimeMs = %d, want %d", got.RequestTimeMs, tc.wantMs)
			}
			if got.Timestamp.Location() != time.UTC {
				t.Errorf("Timestamp not normalized to UTC: %v", got.Timestamp.Location())
			}
		})
	}
}

func TestCrossTimezoneNormalization(t *testing.T) {
	p, _ := New(FormatConfig{Engine: "auto"})
	e1, err := p.Parse(`1.1.1.1 - - [10/Dec/2026:05:10:00 +0900] "GET / HTTP/1.1" 200 10 "-" "-"`)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := p.Parse(`1.1.1.1 - - [09/Dec/2026:20:10:00 +0000] "GET / HTTP/1.1" 200 10 "-" "-"`)
	if err != nil {
		t.Fatal(err)
	}
	if e1.Timestamp.Unix() != e2.Timestamp.Unix() {
		t.Fatalf("expected equal UTC unix timestamps, got %d vs %d", e1.Timestamp.Unix(), e2.Timestamp.Unix())
	}
}

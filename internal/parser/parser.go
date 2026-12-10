package parser

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// FormatConfig selects and configures a log line parser.
type FormatConfig struct {
	Engine  string `json:"engine"`            // auto | nginx | apache | caddy | json | custom
	Preset  string `json:"preset,omitempty"`  // combined | vhost_combined | common | timed | json
	Pattern string `json:"pattern,omitempty"` // Nginx $var or Apache %format pattern when engine=custom
}

// LogEntry is the normalized representation of a single parsed access log line.
type LogEntry struct {
	IP            string    `json:"ip"`
	Timestamp     time.Time `json:"timestamp"`
	Method        string    `json:"method"`
	VHost         string    `json:"vhost"`
	Path          string    `json:"path"`
	Query         string    `json:"query"`
	Protocol      string    `json:"protocol"`
	Status        int       `json:"status"`
	BodyBytes     int64     `json:"body_bytes"`
	RequestTimeMs int64     `json:"request_time_ms"`
	Referer       string    `json:"referer"`
	RefererHost   string    `json:"referer_host"`
	UserAgent     string    `json:"user_agent"`
}

// Parser parses raw access log lines into normalized LogEntry records.
type Parser interface {
	Name() string
	Parse(line string) (*LogEntry, error)
}

// New creates a Parser from cfg. An empty engine defaults to "auto".
func New(cfg FormatConfig) (Parser, error) {
	engine := strings.ToLower(strings.TrimSpace(cfg.Engine))
	preset := strings.ToLower(strings.TrimSpace(cfg.Preset))
	switch engine {
	case "", "auto":
		return &autoParser{}, nil
	case "nginx":
		return newNginxParser(preset)
	case "apache":
		return newApacheParser(preset)
	case "caddy":
		return &caddyJSONParser{}, nil
	case "json":
		return &genericJSONParser{}, nil
	case "custom":
		if strings.TrimSpace(cfg.Pattern) == "" {
			return nil, fmt.Errorf("custom format requires a non-empty pattern")
		}
		return newCustomParser(cfg.Pattern)
	default:
		return nil, fmt.Errorf("unknown parser engine %q", cfg.Engine)
	}
}

type autoParser struct{}

func (a *autoParser) Name() string { return "auto" }

func (a *autoParser) Parse(line string) (*LogEntry, error) {
	return ParseLineAuto(line)
}

func cleanLine(line string) string {
	return strings.TrimSpace(strings.TrimPrefix(line, "\uFEFF"))
}

// ParseLineAuto detects and parses common JSON, Nginx, Apache, and Caddy access log formats.
func ParseLineAuto(line string) (*LogEntry, error) {
	line = cleanLine(line)
	if line == "" {
		return nil, fmt.Errorf("empty line")
	}

	if strings.HasPrefix(line, "{") {
		if entry, err := parseCaddyJSON(line); err == nil {
			return entry, nil
		}
		if entry, err := parseGenericJSON(line); err == nil {
			return entry, nil
		}
		return nil, fmt.Errorf("line is JSON but missing required access log fields")
	}

	// Apache vhost_combined starts with host:port (explicit port distinguishes it cleanly).
	if m := apacheVHostPortRegex.FindStringSubmatch(line); m != nil {
		return parseApacheVHostCombined(m)
	}
	// Nginx vhost_combined: $host $remote_addr - $remote_user [...]
	if m := vhostCombinedRegex.FindStringSubmatch(line); m != nil {
		return parseVHostCombined(m)
	}
	// Standard Nginx / Apache combined (optionally followed by trailing request_time)
	if m := combinedRegex.FindStringSubmatch(line); m != nil {
		return parseCombined(m)
	}
	// Apache common log format
	if m := apacheCommonRegex.FindStringSubmatch(line); m != nil {
		return parseApacheCommon(m)
	}

	return nil, fmt.Errorf("line does not match a known access log format")
}

// ExtractClientIP cleans a raw IP token (stripping X-Forwarded-For chains, brackets, and ports).
func ExtractClientIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" {
		return ""
	}
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		host = strings.Trim(host, "[]")
		if ip := net.ParseIP(host); ip != nil {
			return ip.String()
		}
		return host
	}
	s = strings.Trim(s, "[]")
	return s
}

// ExtractRefererHost returns the lowercase hostname of a referer URL, or "" if empty/invalid.
func ExtractRefererHost(referer string) string {
	referer = strings.TrimSpace(referer)
	if referer == "" || referer == "-" {
		return ""
	}
	u, err := url.Parse(referer)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func normalizeVHost(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || v == "-" {
		return ""
	}
	if host, _, err := net.SplitHostPort(v); err == nil && host != "" {
		v = host
	}
	return strings.ToLower(strings.Trim(v, "[]"))
}

func parseRequestLine(entry *LogEntry, request string) {
	req := strings.TrimSpace(request)
	if req == "" || req == "-" {
		return
	}
	parts := strings.Fields(req)
	if len(parts) == 0 {
		return
	}
	entry.Method = parts[0]
	if len(parts) == 1 {
		return
	}
	if len(parts) == 2 {
		// Handle malformed requests with an empty URI like "GET  HTTP/1.1" vs HTTP/0.9 "GET /path".
		if strings.HasPrefix(strings.ToUpper(parts[1]), "HTTP/") {
			entry.Protocol = parts[1]
		} else {
			splitPathQuery(entry, parts[1])
		}
		return
	}
	// Preserve spaces inside URIs (e.g. "GET /nice ports,/Trinity.txt.bak HTTP/1.0").
	last := parts[len(parts)-1]
	if strings.HasPrefix(strings.ToUpper(last), "HTTP/") {
		entry.Protocol = last
		splitPathQuery(entry, strings.Join(parts[1:len(parts)-1], " "))
	} else {
		splitPathQuery(entry, strings.Join(parts[1:], " "))
	}
}

func splitPathQuery(entry *LogEntry, rawURI string) {
	if idx := strings.IndexByte(rawURI, '?'); idx >= 0 {
		entry.Path = rawURI[:idx]
		entry.Query = rawURI[idx+1:]
	} else {
		entry.Path = rawURI
	}
}

func parseBodyBytes(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	if n < 0 {
		return 0
	}
	return n
}

func parseDurationSecondsToMs(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return 0
	}
	// Handle multi-upstream values like "0.012, 0.034" by taking the last or summing; first value if comma.
	if idx := strings.IndexByte(s, ','); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	sec, err := strconv.ParseFloat(s, 64)
	if err != nil || sec < 0 {
		return 0
	}
	return int64(sec * 1000)
}

func parseTimestamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	layouts := []string{
		"02/Jan/2006:15:04:05 -0700",
		"02/Jan/2006:15:04:05 +0000",
		"02/Jan/2006:15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05-07:00",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	if f, err := strconv.ParseFloat(raw, 64); err == nil && f > 1e8 {
		// Detect millisecond vs second epoch
		if f > 1e12 {
			ms := int64(f)
			return time.UnixMilli(ms).UTC(), nil
		}
		sec := int64(f)
		nsec := int64((f - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("unrecognized timestamp %q", raw)
}

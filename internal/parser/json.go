package parser

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type caddyJSONParser struct{}

func (p *caddyJSONParser) Name() string { return "caddy:json" }

func (p *caddyJSONParser) Parse(line string) (*LogEntry, error) {
	return parseCaddyJSON(cleanLine(line))
}

type caddyLogLine struct {
	TS       any     `json:"ts"`
	Status   int     `json:"status"`
	Size     int64   `json:"size"`
	Duration float64 `json:"duration"`
	Request  *struct {
		RemoteIP string              `json:"remote_ip"`
		ClientIP string              `json:"client_ip"`
		Remote   string              `json:"remote_addr"`
		Proto    string              `json:"proto"`
		Method   string              `json:"method"`
		Host     string              `json:"host"`
		URI      string              `json:"uri"`
		Headers  map[string][]string `json:"headers"`
	} `json:"request"`
}

func parseCaddyJSON(line string) (*LogEntry, error) {
	var raw caddyLogLine
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return nil, err
	}
	if raw.Request == nil || raw.Request.Method == "" {
		return nil, fmt.Errorf("not a Caddy HTTP access log")
	}
	ts, err := parseAnyTimestamp(raw.TS)
	if err != nil {
		return nil, err
	}
	ip := raw.Request.ClientIP
	if ip == "" {
		ip = raw.Request.RemoteIP
	}
	if ip == "" {
		ip = raw.Request.Remote
	}
	if xff := firstHeader(raw.Request.Headers, "X-Forwarded-For"); xff != "" && ip == "" {
		ip = xff
	}
	ref := firstHeader(raw.Request.Headers, "Referer")
	ua := firstHeader(raw.Request.Headers, "User-Agent")

	entry := &LogEntry{
		IP:            ExtractClientIP(ip),
		Timestamp:     ts,
		Method:        raw.Request.Method,
		VHost:         normalizeVHost(raw.Request.Host),
		Protocol:      raw.Request.Proto,
		Status:        raw.Status,
		BodyBytes:     raw.Size,
		RequestTimeMs: int64(raw.Duration * 1000),
		Referer:       ref,
		RefererHost:   ExtractRefererHost(ref),
		UserAgent:     ua,
	}
	splitPathQuery(entry, raw.Request.URI)
	return entry, nil
}

func firstHeader(headers map[string][]string, name string) string {
	for k, vals := range headers {
		if strings.EqualFold(k, name) && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

type genericJSONParser struct{}

func (p *genericJSONParser) Name() string { return "json" }

func (p *genericJSONParser) Parse(line string) (*LogEntry, error) {
	return parseGenericJSON(cleanLine(line))
}

func parseGenericJSON(line string) (*LogEntry, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		return nil, err
	}
	ip := firstString(m, "remote_addr", "client_ip", "ClientHost", "client_addr", "ip", "http_x_forwarded_for")
	if ip == "" {
		return nil, fmt.Errorf("JSON log missing client IP field")
	}

	var ts time.Time
	var err error
	for _, key := range []string{"time_iso8601", "timestamp", "time", "ts", "time_local", "msec", "StartUTC", "date"} {
		if v, ok := m[key]; ok {
			if ts, err = parseAnyTimestamp(v); err == nil {
				break
			}
		}
	}
	if ts.IsZero() {
		return nil, fmt.Errorf("JSON log missing valid timestamp field")
	}

	entry := &LogEntry{
		IP:        ExtractClientIP(ip),
		Timestamp: ts,
		VHost:     normalizeVHost(firstString(m, "host", "http_host", "server_name", "vhost", "RequestHost")),
		Method:    firstString(m, "request_method", "method", "RequestMethod"),
		Protocol:  firstString(m, "server_protocol", "protocol", "proto", "RequestProtocol"),
		Status:    int(firstInt64(m, "status", "DownstreamStatus", "status_code", "code")),
		BodyBytes: firstInt64(m, "body_bytes_sent", "bytes_sent", "DownstreamContentSize", "size", "bytes"),
		Referer:   firstString(m, "http_referer", "referer", "referrer", "request_Referer"),
		UserAgent: firstString(m, "http_user_agent", "user_agent", "ua", "request_User-Agent"),
	}
	entry.RefererHost = ExtractRefererHost(entry.Referer)

	if reqLine := firstString(m, "request"); reqLine != "" {
		parseRequestLine(entry, reqLine)
	}
	if uri := firstString(m, "request_uri", "uri", "RequestPath", "path"); uri != "" {
		splitPathQuery(entry, uri)
	}
	if qs := firstString(m, "args", "query", "query_string"); qs != "" && entry.Query == "" {
		entry.Query = qs
	}

	if rt := firstFloat64(m, "request_time", "upstream_response_time", "duration"); rt > 0 {
		// Traefik/Go durations in nanoseconds are > 1e6; seconds are typically < 1e4
		if rt > 1e6 {
			entry.RequestTimeMs = int64(rt / 1e6)
		} else {
			entry.RequestTimeMs = int64(rt * 1000)
		}
	} else if rtMs := firstFloat64(m, "request_time_ms", "duration_ms", "latency_ms"); rtMs > 0 {
		entry.RequestTimeMs = int64(rtMs)
	}

	if entry.Method == "" && entry.Path == "" {
		return nil, fmt.Errorf("JSON log missing request/path fields")
	}
	return entry, nil
}

func parseAnyTimestamp(v any) (time.Time, error) {
	switch tv := v.(type) {
	case float64:
		if tv > 1e12 {
			return time.UnixMilli(int64(tv)).UTC(), nil
		}
		sec := int64(tv)
		nsec := int64((tv - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).UTC(), nil
	case int64:
		if tv > 1e12 {
			return time.UnixMilli(tv).UTC(), nil
		}
		return time.Unix(tv, 0).UTC(), nil
	case string:
		return parseTimestamp(tv)
	default:
		return time.Time{}, fmt.Errorf("unsupported timestamp type %T", v)
	}
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch sv := v.(type) {
			case string:
				if sv != "" && sv != "-" {
					return sv
				}
			}
		}
	}
	return ""
}

func firstInt64(m map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch nv := v.(type) {
			case float64:
				return int64(nv)
			case int64:
				return nv
			case string:
				if n, err := strconv.ParseInt(strings.TrimSpace(nv), 10, 64); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func firstFloat64(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch nv := v.(type) {
			case float64:
				return nv
			case int64:
				return float64(nv)
			case string:
				if f, err := strconv.ParseFloat(strings.TrimSpace(nv), 64); err == nil {
					return f
				}
			}
		}
	}
	return 0
}

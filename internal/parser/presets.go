package parser

import (
	"fmt"
	"regexp"
	"strconv"
)

// Standard combined format (Nginx & Apache):
// $remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent" [optional request_time]
var combinedRegex = regexp.MustCompile(
	`^(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"([^"]*)"\s+(\d{3})\s+(\d+|-)\s+"([^"]*)"\s+"([^"]*)"(?:\s+(\d+(?:\.\d+)?))?`,
)

// Nginx vhost_combined:
// $host $remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent" [optional request_time]
var vhostCombinedRegex = regexp.MustCompile(
	`^(\S+)\s+(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"([^"]*)"\s+(\d{3})\s+(\d+|-)\s+"([^"]*)"\s+"([^"]*)"(?:\s+(\d+(?:\.\d+)?))?`,
)

// Apache common log format:
// %h %l %u %t "%r" %>s %b
var apacheCommonRegex = regexp.MustCompile(
	`^(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"([^"]*)"\s+(\d{3})\s+(\d+|-)\s*$`,
)

// Apache vhost_combined with explicit port (%v:%p %h %l %u %t "%r" %>s %b "%{Referer}i" "%{User-Agent}i"):
var apacheVHostPortRegex = regexp.MustCompile(
	`^(\S+?):(\d+)\s+(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"([^"]*)"\s+(\d{3})\s+(\d+|-)\s+"([^"]*)"\s+"([^"]*)"`,
)

// Apache vhost_combined with optional port:
var apacheVHostCombinedRegex = regexp.MustCompile(
	`^(\S+?)(?::(\d+))?\s+(\S+)\s+\S+\s+\S+\s+\[([^\]]+)\]\s+"([^"]*)"\s+(\d{3})\s+(\d+|-)\s+"([^"]*)"\s+"([^"]*)"`,
)

type nginxParser struct {
	preset string
	re     *regexp.Regexp
	vhost  bool
}

func newNginxParser(preset string) (Parser, error) {
	if preset == "" {
		preset = "combined"
	}
	switch preset {
	case "combined", "timed":
		return &nginxParser{preset: preset, re: combinedRegex}, nil
	case "vhost_combined":
		return &nginxParser{preset: preset, re: vhostCombinedRegex, vhost: true}, nil
	case "json":
		return &genericJSONParser{}, nil
	default:
		return nil, fmt.Errorf("unknown nginx preset %q", preset)
	}
}

func (p *nginxParser) Name() string { return "nginx:" + p.preset }

func (p *nginxParser) Parse(line string) (*LogEntry, error) {
	line = cleanLine(line)
	m := p.re.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("line does not match nginx %s format", p.preset)
	}
	if p.vhost {
		return parseVHostCombined(m)
	}
	return parseCombined(m)
}

type apacheParser struct {
	preset string
	re     *regexp.Regexp
	kind   int // 0=common, 1=combined, 2=vhost_combined
}

func newApacheParser(preset string) (*apacheParser, error) {
	if preset == "" {
		preset = "combined"
	}
	switch preset {
	case "common":
		return &apacheParser{preset: preset, re: apacheCommonRegex, kind: 0}, nil
	case "combined":
		return &apacheParser{preset: preset, re: combinedRegex, kind: 1}, nil
	case "vhost_combined":
		return &apacheParser{preset: preset, re: apacheVHostCombinedRegex, kind: 2}, nil
	default:
		return nil, fmt.Errorf("unknown apache preset %q", preset)
	}
}

func (p *apacheParser) Name() string { return "apache:" + p.preset }

func (p *apacheParser) Parse(line string) (*LogEntry, error) {
	line = cleanLine(line)
	m := p.re.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("line does not match apache %s format", p.preset)
	}
	switch p.kind {
	case 0:
		return parseApacheCommon(m)
	case 1:
		return parseCombined(m)
	default:
		return parseApacheVHostCombined(m)
	}
}

func parseCombined(m []string) (*LogEntry, error) {
	t, err := parseTimestamp(m[2])
	if err != nil {
		return nil, fmt.Errorf("parse timestamp: %w", err)
	}
	entry := &LogEntry{
		IP:          ExtractClientIP(m[1]),
		Timestamp:   t,
		BodyBytes:   parseBodyBytes(m[5]),
		Referer:     m[6],
		RefererHost: ExtractRefererHost(m[6]),
		UserAgent:   m[7],
	}
	parseRequestLine(entry, m[3])
	entry.Status, _ = strconv.Atoi(m[4])
	if len(m) > 8 && m[8] != "" {
		entry.RequestTimeMs = parseDurationSecondsToMs(m[8])
	}
	return entry, nil
}

func parseVHostCombined(m []string) (*LogEntry, error) {
	t, err := parseTimestamp(m[3])
	if err != nil {
		return nil, fmt.Errorf("parse timestamp: %w", err)
	}
	entry := &LogEntry{
		VHost:       normalizeVHost(m[1]),
		IP:          ExtractClientIP(m[2]),
		Timestamp:   t,
		BodyBytes:   parseBodyBytes(m[6]),
		Referer:     m[7],
		RefererHost: ExtractRefererHost(m[7]),
		UserAgent:   m[8],
	}
	parseRequestLine(entry, m[4])
	entry.Status, _ = strconv.Atoi(m[5])
	if len(m) > 9 && m[9] != "" {
		entry.RequestTimeMs = parseDurationSecondsToMs(m[9])
	}
	return entry, nil
}

func parseApacheCommon(m []string) (*LogEntry, error) {
	t, err := parseTimestamp(m[2])
	if err != nil {
		return nil, fmt.Errorf("parse timestamp: %w", err)
	}
	entry := &LogEntry{
		IP:        ExtractClientIP(m[1]),
		Timestamp: t,
		BodyBytes: parseBodyBytes(m[5]),
	}
	parseRequestLine(entry, m[3])
	entry.Status, _ = strconv.Atoi(m[4])
	return entry, nil
}

func parseApacheVHostCombined(m []string) (*LogEntry, error) {
	t, err := parseTimestamp(m[4])
	if err != nil {
		return nil, fmt.Errorf("parse timestamp: %w", err)
	}
	entry := &LogEntry{
		VHost:       normalizeVHost(m[1]),
		IP:          ExtractClientIP(m[3]),
		Timestamp:   t,
		BodyBytes:   parseBodyBytes(m[7]),
		Referer:     m[8],
		RefererHost: ExtractRefererHost(m[8]),
		UserAgent:   m[9],
	}
	parseRequestLine(entry, m[5])
	entry.Status, _ = strconv.Atoi(m[6])
	return entry, nil
}

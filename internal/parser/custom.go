package parser

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// customParser compiles either Nginx `$variable` templates or Apache `%format`
// LogFormat templates into a regex-based log parser.
type customParser struct {
	pattern string
	re      *regexp.Regexp
	fields  []string
}

var nginxVariables = map[string]string{
	"remote_addr":            "ip",
	"http_x_forwarded_for":   "ip_xff",
	"remote_user":            "",
	"time_local":             "timestamp",
	"time_iso8601":           "timestamp_iso",
	"msec":                   "msec",
	"request":                "request",
	"request_method":         "method",
	"request_uri":            "uri",
	"uri":                    "uri",
	"args":                   "query",
	"server_protocol":        "protocol",
	"status":                 "status",
	"body_bytes_sent":        "bytes",
	"bytes_sent":             "bytes",
	"http_referer":           "referer",
	"http_user_agent":        "user_agent",
	"http_host":              "vhost",
	"host":                   "vhost",
	"server_name":            "vhost",
	"request_time":           "req_time_sec",
	"upstream_response_time": "",
	"upstream_addr":          "",
	"upstream_status":        "",
	"realip_remote_addr":     "",
	"request_id":             "",
	"request_length":         "",
	"ssl_protocol":           "",
	"ssl_cipher":             "",
	"gzip_ratio":             "",
}

var fieldRegex = map[string]string{
	"ip":            `(\S+)`,
	"ip_xff":        `([^"]*?)`,
	"timestamp":     `([^\]]+?)`,
	"timestamp_iso": `(\S+)`,
	"msec":          `(\d+(?:\.\d+)?)`,
	"request":       `([^"]*)`,
	"method":        `(\S+)`,
	"uri":           `(\S+)`,
	"query":         `(\S*)`,
	"protocol":      `(\S+)`,
	"status":        `(\d{3})`,
	"bytes":         `(\d+|-)`,
	"referer":       `([^"]*)`,
	"user_agent":    `([^"]*)`,
	"vhost":         `(\S+)`,
	"req_time_sec":  `(\d+(?:\.\d+)?|-)`,
	"req_time_usec": `(\d+|-)`,
	"apache_time":   `\[([^\]]+)\]`,
}

func newCustomParser(pattern string) (*customParser, error) {
	// Detect Apache %-style format when there are no $variables and at least one % token.
	if !strings.Contains(pattern, "$") && strings.Contains(pattern, "%") {
		return compileApacheCustom(pattern)
	}
	return compileNginxCustom(pattern)
}

func compileNginxCustom(pattern string) (*customParser, error) {
	var sb strings.Builder
	var fields []string
	sb.WriteByte('^')

	for i := 0; i < len(pattern); {
		// Treat quoted composite request lines ("$request_method $uri $server_protocol" or
		// "$request_method $request_uri $server_protocol") as a single quoted request capture,
		// tolerating spaces in URIs, empty URIs ("GET  HTTP/1.1"), and trailing whitespace.
		if pattern[i] == '"' {
			matchedComposite := ""
			for _, tpl := range []string{
				`"$request_method $uri $server_protocol"`,
				`"$request_method $request_uri $server_protocol"`,
			} {
				if strings.HasPrefix(pattern[i:], tpl) {
					matchedComposite = tpl
					break
				}
			}
			if matchedComposite != "" {
				sb.WriteString(`"([^"]*)"`)
				fields = append(fields, "request")
				i += len(matchedComposite)
				continue
			}
		}
		if pattern[i] == '$' && i+1 < len(pattern) && isVarStart(pattern[i+1]) {
			start := i
			j := i + 1
			for j < len(pattern) && isVarChar(pattern[j]) {
				j++
			}
			name := pattern[i+1 : j]
			i = j
			quoted := start > 0 && pattern[start-1] == '"' && j < len(pattern) && pattern[j] == '"'

			field, known := nginxVariables[name]
			if !known {
				if quoted {
					sb.WriteString(`([^"]*)`)
				} else {
					sb.WriteString(`(.*?)`)
				}
				fields = append(fields, "")
				continue
			}
			if field == "" {
				switch {
				case quoted:
					sb.WriteString(`([^"]*)`)
				case name == "upstream_response_time" || name == "upstream_addr" || name == "upstream_status":
					sb.WriteString(`(\S+(?:,\s*\S+)*)`)
				default:
					sb.WriteString(`(\S+)`)
				}
				fields = append(fields, "")
				continue
			}
			if quoted && field == "vhost" {
				sb.WriteString(`([^"]*)`)
			} else {
				sb.WriteString(fieldRegex[field])
			}
			fields = append(fields, field)
			continue
		}
		sb.WriteString(regexp.QuoteMeta(string(pattern[i])))
		i++
	}

	re, err := regexp.Compile(sb.String())
	if err != nil {
		return nil, fmt.Errorf("compile nginx pattern: %w", err)
	}
	return &customParser{pattern: pattern, re: re, fields: fields}, nil
}

func compileApacheCustom(pattern string) (*customParser, error) {
	var sb strings.Builder
	var fields []string
	sb.WriteByte('^')

	for i := 0; i < len(pattern); {
		if pattern[i] == '%' && i+1 < len(pattern) {
			if pattern[i+1] == '%' {
				sb.WriteByte('%')
				i += 2
				continue
			}
			// Optional modifiers like >, <, !200,304
			j := i + 1
			for j < len(pattern) && (pattern[j] == '>' || pattern[j] == '<' || pattern[j] == '!' || (pattern[j] >= '0' && pattern[j] <= '9') || pattern[j] == ',') {
				j++
			}
			// Header/parameter syntax %{Name}i
			if j < len(pattern) && pattern[j] == '{' {
				end := strings.IndexByte(pattern[j:], '}')
				if end > 0 && j+end+1 < len(pattern) {
					inner := strings.ToLower(pattern[j+1 : j+end])
					suffix := pattern[j+end+1]
					i = j + end + 2
					if suffix == 'i' {
						switch inner {
						case "referer":
							sb.WriteString(fieldRegex["referer"])
							fields = append(fields, "referer")
						case "user-agent":
							sb.WriteString(fieldRegex["user_agent"])
							fields = append(fields, "user_agent")
						case "host":
							sb.WriteString(fieldRegex["vhost"])
							fields = append(fields, "vhost")
						case "x-forwarded-for":
							sb.WriteString(fieldRegex["ip_xff"])
							fields = append(fields, "ip_xff")
						default:
							sb.WriteString(`([^"]*)`)
							fields = append(fields, "")
						}
					} else {
						sb.WriteString(`(\S+)`)
						fields = append(fields, "")
					}
					continue
				}
			}
			if j < len(pattern) {
				tok := pattern[j]
				i = j + 1
				switch tok {
				case 'h', 'a':
					sb.WriteString(fieldRegex["ip"])
					fields = append(fields, "ip")
				case 'v', 'V':
					sb.WriteString(fieldRegex["vhost"])
					fields = append(fields, "vhost")
				case 't':
					sb.WriteString(fieldRegex["apache_time"])
					fields = append(fields, "timestamp")
				case 'r':
					sb.WriteString(fieldRegex["request"])
					fields = append(fields, "request")
				case 'm':
					sb.WriteString(fieldRegex["method"])
					fields = append(fields, "method")
				case 'U':
					sb.WriteString(fieldRegex["uri"])
					fields = append(fields, "uri")
				case 'q':
					sb.WriteString(fieldRegex["query"])
					fields = append(fields, "query")
				case 'H':
					sb.WriteString(fieldRegex["protocol"])
					fields = append(fields, "protocol")
				case 's':
					sb.WriteString(fieldRegex["status"])
					fields = append(fields, "status")
				case 'b', 'B', 'O':
					sb.WriteString(fieldRegex["bytes"])
					fields = append(fields, "bytes")
				case 'D':
					sb.WriteString(fieldRegex["req_time_usec"])
					fields = append(fields, "req_time_usec")
				case 'T':
					sb.WriteString(fieldRegex["req_time_sec"])
					fields = append(fields, "req_time_sec")
				default:
					sb.WriteString(`(\S+)`)
					fields = append(fields, "")
				}
				continue
			}
		}
		sb.WriteString(regexp.QuoteMeta(string(pattern[i])))
		i++
	}

	re, err := regexp.Compile(sb.String())
	if err != nil {
		return nil, fmt.Errorf("compile apache pattern: %w", err)
	}
	return &customParser{pattern: pattern, re: re, fields: fields}, nil
}

func (p *customParser) Name() string { return "custom" }

func (p *customParser) Parse(line string) (*LogEntry, error) {
	line = cleanLine(line)
	m := p.re.FindStringSubmatch(line)
	if m == nil {
		return nil, fmt.Errorf("line does not match custom pattern")
	}

	entry := &LogEntry{}
	var xffIP string
	for idx, field := range p.fields {
		val := m[idx+1]
		switch field {
		case "":
		case "ip":
			entry.IP = ExtractClientIP(val)
		case "ip_xff":
			xffIP = ExtractClientIP(val)
		case "timestamp", "timestamp_iso", "msec":
			t, err := parseTimestamp(val)
			if err != nil {
				return nil, fmt.Errorf("parse time %q: %w", val, err)
			}
			entry.Timestamp = t
		case "request":
			parseRequestLine(entry, val)
		case "method":
			entry.Method = val
		case "uri":
			splitPathQuery(entry, val)
		case "query":
			entry.Query = strings.TrimPrefix(val, "?")
		case "protocol":
			entry.Protocol = val
		case "status":
			entry.Status, _ = strconv.Atoi(val)
		case "bytes":
			entry.BodyBytes = parseBodyBytes(val)
		case "referer":
			entry.Referer = val
			entry.RefererHost = ExtractRefererHost(val)
		case "user_agent":
			entry.UserAgent = val
		case "vhost":
			entry.VHost = normalizeVHost(val)
		case "req_time_sec":
			entry.RequestTimeMs = parseDurationSecondsToMs(val)
		case "req_time_usec":
			if us, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil && us >= 0 {
				entry.RequestTimeMs = us / 1000
			}
		}
	}
	if xffIP != "" {
		entry.IP = xffIP
	}
	return entry, nil
}

func isVarStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isVarChar(c byte) bool {
	return isVarStart(c) || (c >= '0' && c <= '9')
}

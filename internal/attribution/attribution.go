// Package attribution classifies User-Agents (OS, browser, bot/crawler/AI/CLI/monitor)
// and network ownership (cloud, CDN, residential/ISP, private) for request attribution.
package attribution

import (
	"net"
	"strings"
)

// ClientType represents the high-level actor category of a request.
const (
	ClientHuman   = "human"
	ClientSearch  = "search_bot"
	ClientAIBot   = "ai_bot"
	ClientSEOBot  = "seo_bot"
	ClientMonitor = "monitor"
	ClientCLI     = "cli"
	ClientBot     = "bot"
	ClientEmpty   = "empty"
)

// NetworkType represents the IP network class.
const (
	NetPrivate = "private"
	NetCloud   = "cloud"
	NetCDN     = "cdn"
	NetISP     = "isp"
	NetUnknown = "unknown"
)

// Result holds normalized client attribution derived from a User-Agent string.
type Result struct {
	OS         string `json:"os"`
	Browser    string `json:"browser"`
	ClientType string `json:"client_type"`
	BotName    string `json:"bot_name"`
}

type botRule struct {
	substr     string
	name       string
	clientType string
}

// Ordered specifically so AI bots, search engines, SEO crawlers, monitors, and CLI clients
// match before generic "bot" / "spider" catch-alls.
var botRules = []botRule{
	// AI crawlers
	{"gptbot", "GPTBot", ClientAIBot},
	{"oai-searchbot", "OAI-SearchBot", ClientAIBot},
	{"chatgpt-user", "ChatGPT-User", ClientAIBot},
	{"claudebot", "ClaudeBot", ClientAIBot},
	{"claude-web", "Claude-Web", ClientAIBot},
	{"anthropic-ai", "Anthropic", ClientAIBot},
	{"perplexitybot", "PerplexityBot", ClientAIBot},
	{"bytespider", "Bytespider", ClientAIBot},
	{"ccbot", "CCBot", ClientAIBot},
	{"meta-externalagent", "Meta-ExternalAgent", ClientAIBot},
	{"google-extended", "Google-Extended", ClientAIBot},
	{"amazonbot", "Amazonbot", ClientAIBot},
	{"cohere-ai", "Cohere", ClientAIBot},
	{"diffbot", "Diffbot", ClientAIBot},

	// Search engine bots
	{"googlebot", "Googlebot", ClientSearch},
	{"bingbot", "Bingbot", ClientSearch},
	{"duckduckbot", "DuckDuckBot", ClientSearch},
	{"baiduspider", "Baiduspider", ClientSearch},
	{"yandexbot", "YandexBot", ClientSearch},
	{"applebot", "Applebot", ClientSearch},
	{"sogou", "Sogou", ClientSearch},
	{"360spider", "360Spider", ClientSearch},
	{"petalbot", "PetalBot", ClientSearch},
	{"qwantify", "Qwantify", ClientSearch},

	// SEO / Audit crawlers
	{"ahrefsbot", "AhrefsBot", ClientSEOBot},
	{"semrushbot", "SemrushBot", ClientSEOBot},
	{"mj12bot", "MJ12bot", ClientSEOBot},
	{"dotbot", "DotBot", ClientSEOBot},
	{"dataforseobot", "DataForSeoBot", ClientSEOBot},
	{"screaming frog", "ScreamingFrog", ClientSEOBot},
	{"rogerbot", "Rogerbot", ClientSEOBot},
	{"blexbot", "BLEXBot", ClientSEOBot},

	// Uptime / Monitoring
	{"uptimerobot", "UptimeRobot", ClientMonitor},
	{"uptime-kuma", "UptimeKuma", ClientMonitor},
	{"pingdom", "Pingdom", ClientMonitor},
	{"better stack", "BetterStack", ClientMonitor},
	{"betteruptime", "BetterStack", ClientMonitor},
	{"statuscake", "StatusCake", ClientMonitor},
	{"prometheus", "Prometheus", ClientMonitor},
	{"datadog", "Datadog", ClientMonitor},
	{"hetrixtools", "HetrixTools", ClientMonitor},
	{"kube-probe", "kube-probe", ClientMonitor},

	// Social preview / feed fetchers
	{"facebookexternalhit", "Facebook", ClientBot},
	{"twitterbot", "Twitterbot", ClientBot},
	{"discordbot", "Discordbot", ClientBot},
	{"telegrambot", "TelegramBot", ClientBot},
	{"slackbot", "Slackbot", ClientBot},
	{"whatsapp", "WhatsApp", ClientBot},
	{"linkedinbot", "LinkedInBot", ClientBot},
	{"feedfetcher", "FeedFetcher", ClientBot},

	// CLI & HTTP libraries
	{"curl/", "curl", ClientCLI},
	{"wget/", "wget", ClientCLI},
	{"python-requests", "python-requests", ClientCLI},
	{"python-urllib", "python-urllib", ClientCLI},
	{"aiohttp", "aiohttp", ClientCLI},
	{"httpx", "httpx", ClientCLI},
	{"go-http-client", "Go-http-client", ClientCLI},
	{"axios/", "axios", ClientCLI},
	{"node-fetch", "node-fetch", ClientCLI},
	{"undici", "undici", ClientCLI},
	{"httpie", "HTTPie", ClientCLI},
	{"postmanruntime", "Postman", ClientCLI},
	{"java/", "Java", ClientCLI},
	{"okhttp", "OkHttp", ClientCLI},
	{"libwww-perl", "libwww-perl", ClientCLI},
	{"ruby", "Ruby", ClientCLI},
	{"php/", "PHP", ClientCLI},
	{"guzzlehttp", "Guzzle", ClientCLI},
	{"scrapy", "Scrapy", ClientCLI},
	{"headlesschrome", "HeadlessChrome", ClientBot},
}

// Classify parses a User-Agent string into OS, browser, client category, and bot identity.
func Classify(ua string) Result {
	trimmed := strings.TrimSpace(ua)
	if trimmed == "" || trimmed == "-" {
		return Result{
			OS:         "Unknown",
			Browser:    "Empty",
			ClientType: ClientEmpty,
		}
	}

	lower := strings.ToLower(trimmed)
	for _, r := range botRules {
		if strings.Contains(lower, r.substr) {
			return Result{
				OS:         detectOS(lower),
				Browser:    r.name,
				ClientType: r.clientType,
				BotName:    r.name,
			}
		}
	}

	if strings.Contains(lower, "bot") || strings.Contains(lower, "crawl") ||
		strings.Contains(lower, "spider") || strings.Contains(lower, "scraper") ||
		strings.Contains(lower, "slurp") || strings.Contains(lower, "scanner") {
		return Result{
			OS:         detectOS(lower),
			Browser:    "Bot",
			ClientType: ClientBot,
			BotName:    "Generic Bot",
		}
	}

	return Result{
		OS:         detectOS(lower),
		Browser:    detectBrowser(lower),
		ClientType: ClientHuman,
	}
}

func detectOS(lower string) string {
	switch {
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "ipod"):
		return "iOS"
	case strings.Contains(lower, "android"):
		return "Android"
	case strings.Contains(lower, "windows"):
		return "Windows"
	case strings.Contains(lower, "cros"):
		return "ChromeOS"
	case strings.Contains(lower, "mac os x") || strings.Contains(lower, "macintosh"):
		return "macOS"
	case strings.Contains(lower, "freebsd") || strings.Contains(lower, "openbsd") || strings.Contains(lower, "netbsd"):
		return "BSD"
	case strings.Contains(lower, "linux"):
		return "Linux"
	default:
		return "Other"
	}
}

func detectBrowser(lower string) string {
	switch {
	case strings.Contains(lower, "edg/") || strings.Contains(lower, "edga/") || strings.Contains(lower, "edgios/"):
		return "Edge"
	case strings.Contains(lower, "opr/") || strings.Contains(lower, "opera"):
		return "Opera"
	case strings.Contains(lower, "samsungbrowser"):
		return "Samsung"
	case strings.Contains(lower, "yabrowser"):
		return "Yandex"
	case strings.Contains(lower, "brave"):
		return "Brave"
	case strings.Contains(lower, "vivaldi"):
		return "Vivaldi"
	case strings.Contains(lower, "firefox/") || strings.Contains(lower, "fxios/"):
		return "Firefox"
	case (strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios/")) && !strings.Contains(lower, "chromium"):
		return "Chrome"
	case strings.Contains(lower, "chromium"):
		return "Chromium"
	case strings.Contains(lower, "safari/"):
		return "Safari"
	default:
		return "Other"
	}
}

var cdnKeywords = []string{
	"cloudflare", "fastly", "akamai", "cloudfront", "cdn77", "bunny", "edgecast", "stackpath", "imperva", "incapsula",
}

var cloudKeywords = []string{
	"amazon", "aws", "google cloud", "google llc", "microsoft", "azure",
	"digitalocean", "hetzner", "ovh", "linode", "vultr", "oracle",
	"alibaba", "aliyun", "tencent", "huawei", "scaleway", "contabo",
	"choopa", "leaseweb", "fly.io", "vercel", "render", "heroku",
	"rackspace", "softlayer", "ibm cloud", "upcloud", "kamatera", "hostinger",
	"datacamp", "m247", "frantech", "buyvm", "bandwagon", "it7",
}

// ClassifyNetwork labels an IP/org pair as private, cdn, cloud, isp, or unknown.
func ClassifyNetwork(ipStr, org string) string {
	if ip := net.ParseIP(ipStr); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return NetPrivate
		}
	}
	lower := strings.ToLower(strings.TrimSpace(org))
	if lower == "" {
		return NetUnknown
	}
	for _, kw := range cdnKeywords {
		if strings.Contains(lower, kw) {
			return NetCDN
		}
	}
	for _, kw := range cloudKeywords {
		if strings.Contains(lower, kw) {
			return NetCloud
		}
	}
	return NetISP
}

package attribution

import "testing"

func TestClassifyUserAgents(t *testing.T) {
	cases := []struct {
		name     string
		ua       string
		wantOS   string
		wantBr   string
		wantType string
		wantBot  string
	}{
		{
			name:     "iPhone Safari must be iOS not macOS",
			ua:       "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1",
			wantOS:   "iOS",
			wantBr:   "Safari",
			wantType: ClientHuman,
		},
		{
			name:     "macOS Chrome",
			ua:       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
			wantOS:   "macOS",
			wantBr:   "Chrome",
			wantType: ClientHuman,
		},
		{
			name:     "Windows Edge",
			ua:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0",
			wantOS:   "Windows",
			wantBr:   "Edge",
			wantType: ClientHuman,
		},
		{
			name:     "AI Crawler GPTBot",
			ua:       "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)",
			wantOS:   "Other",
			wantBr:   "GPTBot",
			wantType: ClientAIBot,
			wantBot:  "GPTBot",
		},
		{
			name:     "Search Engine Googlebot",
			ua:       "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
			wantOS:   "Other",
			wantBr:   "Googlebot",
			wantType: ClientSearch,
			wantBot:  "Googlebot",
		},
		{
			name:     "CLI curl",
			ua:       "curl/8.7.1",
			wantOS:   "Other",
			wantBr:   "curl",
			wantType: ClientCLI,
			wantBot:  "curl",
		},
		{
			name:     "Monitor UptimeKuma",
			ua:       "Uptime-Kuma/1.23.13",
			wantOS:   "Other",
			wantBr:   "UptimeKuma",
			wantType: ClientMonitor,
			wantBot:  "UptimeKuma",
		},
		{
			name:     "Empty dash",
			ua:       "-",
			wantOS:   "Unknown",
			wantBr:   "Empty",
			wantType: ClientEmpty,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.ua)
			if got.OS != tc.wantOS || got.Browser != tc.wantBr || got.ClientType != tc.wantType || got.BotName != tc.wantBot {
				t.Errorf("Classify() = %+v, want OS=%q Br=%q Type=%q Bot=%q", got, tc.wantOS, tc.wantBr, tc.wantType, tc.wantBot)
			}
		})
	}
}

func TestClassifyNetwork(t *testing.T) {
	if got := ClassifyNetwork("192.168.1.5", ""); got != NetPrivate {
		t.Errorf("private IP = %q", got)
	}
	if got := ClassifyNetwork("1.1.1.1", "Cloudflare, Inc."); got != NetCDN {
		t.Errorf("CDN = %q", got)
	}
	if got := ClassifyNetwork("3.1.2.3", "Amazon.com, Inc."); got != NetCloud {
		t.Errorf("Cloud = %q", got)
	}
	if got := ClassifyNetwork("203.0.113.5", "Chunghwa Telecom Co., Ltd."); got != NetISP {
		t.Errorf("ISP = %q", got)
	}
}

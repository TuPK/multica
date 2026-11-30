package handler

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// platformConsoleURLFromEnv parses PLATFORM_CONSOLE_ORIGIN (single origin or
// comma-separated origins) and returns the best matching http(s) origin for r,
// or the first valid normalized origin when none match r.Host directly.
func platformConsoleURLFromEnv(r *http.Request) string {
	raw := strings.TrimSpace(os.Getenv("PLATFORM_CONSOLE_ORIGIN"))
	if raw == "" {
		return ""
	}
	var candidates []string
	for _, part := range strings.Split(raw, ",") {
		if normalized := normalizePlatformOrigin(part); normalized != "" {
			candidates = append(candidates, normalized)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	if r != nil && r.Host != "" {
		reqHost := requestHostname(r.Host)
		for _, candidate := range candidates {
			if u, err := url.Parse(candidate); err == nil && strings.EqualFold(u.Hostname(), reqHost) {
				return candidate
			}
		}
	}
	return candidates[0]
}

func normalizePlatformOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return scheme + "://" + u.Host
}

func requestHostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return strings.Trim(host, "[]")
}

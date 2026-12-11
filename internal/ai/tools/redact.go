package tools

import "regexp"

// redactions are applied in order to every line a tool returns.
var redactions = []struct {
	pattern *regexp.Regexp
	with    string
}{
	// a@b.com
	{regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "[email]"},
	// Authorization: Bearer abc
	{regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`), "Bearer [redacted]"},
	// access_token=abc, "api_secret":"abc", password: abc
	{regexp.MustCompile(`(?i)("?\b(?:access_token|refresh_token|request_token|api_secret|api_key|password|secret)"?\s*[:=]\s*"?)[^"\s,}]+`), "${1}[redacted]"},
}

// redact hides personal data and secrets in text a tool returns, so they
// never reach the model. It backs up the [redacted] log types for a log line
// that forgot them.
func redact(s string) string {
	for _, r := range redactions {
		s = r.pattern.ReplaceAllString(s, r.with)
	}
	return s
}

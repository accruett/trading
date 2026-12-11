package tools

import "testing"

func TestRedact(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"email in message", "login failed for a.b+c@mail.example.com", "login failed for [email]"},
		{"email in JSON attrs", `{"user":"a@b.io"}`, `{"user":"[email]"}`},
		{"bearer token", "Authorization: Bearer abc.DEF-123_x", "Authorization: Bearer [redacted]"},
		{"key=value token", "refresh_token=abc123 next=1", "refresh_token=[redacted] next=1"},
		{"JSON secret", `{"api_secret":"s3cr3t","n":1}`, `{"api_secret":"[redacted]","n":1}`},
		{"key: value password", "password: hunter2", "password: [redacted]"},
		{"already redacted stays", `{"access_token":"[redacted]"}`, `{"access_token":"[redacted]"}`},
		{"token count is kept", `{"tokens":12}`, `{"tokens":12}`},
		{"instrument ids are kept", `{"token":"256265","exchange_token":"1001"}`, `{"token":"256265","exchange_token":"1001"}`},
		{"secret word without a value", "password reset failed", "password reset failed"},
		{"plain line", "ticker connected", "ticker connected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redact(tt.in); got != tt.want {
				t.Errorf("redact(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

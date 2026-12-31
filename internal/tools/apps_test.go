package tools

import "testing"

func TestWebURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://meet.google.com/abc": "https://meet.google.com/abc",
		"mail.google.com":             "https://mail.google.com",
		"--gpu-launcher=sh":           "https://--gpu-launcher=sh",
		"file:///etc/passwd":          "",
		"javascript://x":              "",
		"":                            "",
	} {
		if got, _ := webURL(raw); got != want {
			t.Errorf("webURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

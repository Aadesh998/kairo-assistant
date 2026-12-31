package policy

import (
	"path/filepath"
	"regexp"
	"strings"

	"kairo/internal/config"
)

var corePaths = []string{
	"~/.ssh",
	"~/.gnupg",
	"~/.aws",
	"~/.kube",
	"~/.docker/config.json",
	"~/.kairo/.env",
	"~/.kairo/google-token.json",
	"~/.kairo/whatsapp.db",
	"~/.codex/auth.json",
	"~/.local/state/omarchy/agent-accounts",
	"~/.config/BraveSoftware",
	"~/.config/google-chrome",
	"/etc/shadow",
}

var secretFile = regexp.MustCompile(`(?i)(\.pem\b|\.key\b|\.p12\b|\.pfx\b|id_rsa|id_ed25519|(^|[/\s])\.env(\.[a-z]+)?\b|credentials?\.json|token\.json|service[-_]account|/proc/\S*environ)`)

var protectedPaths []string

func Protect(paths []string) {
	protectedPaths = nil
	for _, p := range append(append([]string{}, corePaths...), paths...) {
		protectedPaths = append(protectedPaths, strings.TrimRight(config.Expand(p), "/"))
	}
}

func Protected(text string) bool {
	home := strings.TrimRight(config.Expand("~/"), "/") + "/"
	expanded := strings.NewReplacer("~/", home, "$HOME/", home, "${HOME}/", home).Replace(text)
	for _, p := range protectedPaths {
		if p != "" && strings.Contains(expanded, p) {
			return true
		}
	}
	return secretFile.MatchString(text)
}

// protectedPath is Protected for one path, seen through "..", relative names
// and symlinks.
func protectedPath(path, dir string) bool {
	path = resolve(path, dir)
	real, err := filepath.EvalSymlinks(path)
	return Protected(path) || err == nil && Protected(real)
}

func resolve(path, dir string) string {
	path = config.Expand(path)
	if path == "~" {
		path = config.Expand("~/")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(config.Expand(dir), path)
	}
	return filepath.Clean(path)
}

func ProtectedList() []string {
	return protectedPaths
}

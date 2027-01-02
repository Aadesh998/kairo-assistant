package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kairo/internal/config"
)

func TestLibrary(t *testing.T) {
	dir := t.TempDir()
	for name, front := range map[string]string{
		"mail":        "description: Sort email and write replies.",
		"go-testing":  "description: >\n  Go testing patterns,\n  table tests and fuzzing.\norigin: x",
		"web-testing": "description: \"Browser testing for web pages.\"",
		"pay":         "description: Pay with a wallet. Testing included.",
		"godot":       "description: Godot games.",
	} {
		os.Mkdir(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("---\nname: "+name+"\n"+front+"\n---\nBody of "+name), 0o644)
	}
	lib := Load(config.Skills{Paths: []string{dir}, Allow: []string{"mail"}, All: true, Deny: []string{"pay"}})
	if got := lib.Index(); !strings.HasPrefix(got, "- mail: Sort email") || strings.Contains(got, "go-testing") || !strings.Contains(got, "3 more skills") {
		t.Errorf("index = %s", got)
	}
	if got := lib.Find("Go testing"); !strings.HasPrefix(got, "- go-testing: Go testing patterns, table tests and fuzzing.\n") || !strings.Contains(got, "web-testing") || strings.Contains(got, "pay") || strings.Contains(got, "godot") {
		t.Errorf("find = %s", got)
	}
	if got := lib.Find("zebra"); got != "" {
		t.Errorf("found %s", got)
	}
	if body, err := lib.Body("go-testing"); err != nil || !strings.Contains(body, "Body of go-testing") || !strings.Contains(body, dir) {
		t.Errorf("body = %s, %v", body, err)
	}
	for _, name := range []string{"pay", "../mail", ""} {
		if _, err := lib.Body(name); err == nil {
			t.Errorf("%q must not load", name)
		}
	}
	if lib := Load(config.Skills{Paths: []string{dir}, Allow: []string{"mail"}}); lib.Find("testing") != "" {
		t.Error("without all, only the listed ones may be used")
	}
}

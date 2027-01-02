package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kairo/internal/config"
	"kairo/internal/skills"
)

func TestWithSkills(t *testing.T) {
	dir := t.TempDir()
	for name, size := range map[string]int{"small": 10, "huge": maxTask} {
		os.Mkdir(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("---\ndescription: x\n---\n"+strings.Repeat("b", size)), 0o644)
	}
	lib := skills.Load(config.Skills{Paths: []string{dir}})
	if got, err := withSkills(lib, "do it", "small"); err != nil || !strings.HasPrefix(got, "do it\n") || !strings.Contains(got, "bbbbbbbbbb\n</skill>") {
		t.Errorf("task = %s, %v", got, err)
	}
	if got, err := withSkills(lib, "do it", ""); err != nil || got != "do it" {
		t.Errorf("task = %s, %v", got, err)
	}
	for _, names := range []string{"small, missing", "huge"} {
		if _, err := withSkills(lib, "do it", names); err == nil {
			t.Errorf("%q must fail", names)
		}
	}
}

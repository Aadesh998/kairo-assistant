package policy

import "testing"

func TestPush(t *testing.T) {
	for command, want := range map[string]Level{
		"git push":                             Ask,
		"git push origin main":                 Ask,
		"git -C ~/app push -u origin feat/a-b": Ask,
		"git push --force-with-lease":          Never,
		"git -C ~/app push --force":            Never,
		"git push -uf origin main":             Never,
		"git push origin +main":                Never,
		"git push origin '+main'":              Never,
		"git push origin :main":                Never,
		"git push origin --delete main":        Never,
		"git push --mirror":                    Never,
	} {
		if got, _ := Check("run_command", map[string]any{"command": command}); got != want {
			t.Errorf("%q = %v, want %v", command, got, want)
		}
		if !Pushes(command) {
			t.Errorf("%q is a push", command)
		}
	}
	if Pushes("git log origin/main..HEAD") || Pushes("git status") {
		t.Error("reading is not a push")
	}
}

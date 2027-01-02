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

func TestCommitMessageIsNotACommand(t *testing.T) {
	Protect(nil)
	for command, want := range map[string]Level{
		`git commit -m "feat: skills, mail check and use" -- a.ts && git log -1 --format='%h %s'`: Ask,
		`git add a && git commit -am 'never run sudo rm -rf / or git push --force, hide .env'`:    Ask,
		`git commit -m "ok" && sudo ls`:                   Never,
		`git commit -m "ok"; mail x`:                      Never,
		`git commit -m "$(sudo ls)"`:                      Never,
		"git commit -m \"`mail x`\"":                      Never,
		`git commit -m ok -- .env`:                        Never,
		`git(){ eval "$3"; }; git commit -m "x; sudo ls"`: Never,
		`alias git=eval; git commit -m "x; sudo ls"`:      Never,
		`PATH=/tmp/x git commit -m "x; sudo ls"`:          Never,
		`echo "x; sudo ls"`:                               Never,
	} {
		if got, _ := Check("run_command", map[string]any{"command": command}); got != want {
			t.Errorf("%q = %v, want %v", command, got, want)
		}
	}
	if Pushes(`git commit -m "ready to push now"`) {
		t.Error("a message about a push is not a push")
	}
}

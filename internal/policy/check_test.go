package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	os.WriteFile(filepath.Join(home, ".ssh", "config"), nil, 0o600)
	os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(home, "notes"))
	Protect(nil)
	command := func(c string) map[string]any { return map[string]any{"command": c} }
	path := func(p string) map[string]any { return map[string]any{"path": p} }
	cases := []struct {
		tool string
		in   map[string]any
		want Level
	}{
		{"run_command", command("ls -la ~/Documents"), Safe},
		{"run_command", command("git log --oneline -n5"), Safe},
		{"run_command", command("find . -maxdepth 1 -type f"), Safe},
		{"run_command", command("ps aux"), Safe},
		{"run_command", command("df -h"), Safe},
		{"run_command", command("grep -n todo list.txt"), Safe},

		{"run_command", command("find /tmp/x -delete"), Ask},
		{"run_command", command("find /tmp/x -exec rm {} +"), Ask},
		{"run_command", command("echo payload | bash"), Ask},
		{"run_command", command("cat list | xargs rm"), Ask},
		{"run_command", command("ls\nrm notes.txt"), Ask},
		{"run_command", command("git branch -D feature"), Ask},
		{"run_command", command("git diff --output=x"), Ask},
		{"run_command", command("cat ~/.ka*/.e*"), Ask},
		{"run_command", command(`cat .s"s"h/config`), Ask},
		{"run_command", command("cat notes/config"), Ask},
		{"run_command", command("cat .aws/credentials"), Ask},
		{"run_command", command("grep -r token ."), Ask},
		{"run_command", command("git show HEAD:secret"), Ask},
		{"run_command", command("ps eww"), Ask},
		{"run_command", command("git show HEAD:.env"), Never},

		{"run_command", command("sudo ls"), Never},
		{"run_command", command("cat $HOME/.ssh/config"), Never},
		{"run_command", command("cat /proc/self/environ"), Never},
		{"run_command", map[string]any{"command": "cat config", "dir": "~/.ssh"}, Never},
		{"run_command", map[string]any{"command": "cat config", "dir": "~/notes"}, Never},

		{"open_app", command("slack"), Safe},
		{"open_app", command("bash -c 'touch x'"), Ask},
		{"open_app", command("a;b"), Ask},
		{"open_app", command("rm -rf ~/x"), Never},
		{"open_app", command("sudo ls"), Never},
		{"open_app", command("reboot"), Never},
		{"open_app", command("cat ~/.ssh/config"), Never},

		{"read_file", path("~/Documents/a.txt"), Safe},
		{"read_file", path("~/Documents/../.ssh/config"), Never},
		{"read_file", path("~/notes/config"), Never},
		{"read_file", path("/tmp/../etc/passwd"), Never},
		{"send_file", path("~/Documents/../.ssh/config"), Never},
		{"send_file", path("~/Documents/a.pdf"), Ask},
		{"delegate_task", map[string]any{"dir": "~/notes", "task": "x"}, Never},
	}
	for _, c := range cases {
		if got, _ := Check(c.tool, c.in); got != c.want {
			t.Errorf("Check(%s, %v) = %v, want %v", c.tool, c.in, got, c.want)
		}
	}
	if !Critical("open_app", command("bash -c x")) {
		t.Error("open_app with arguments must always ask")
	}
}

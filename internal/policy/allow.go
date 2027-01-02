package policy

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// powerful programs can do nearly anything, so a yes to one never lasts longer
// than the chat it was given in. An entry covers its subcommands too.
var powerful = []string{
	"python", "python2", "python3", "node", "deno", "bun", "perl", "ruby", "php", "lua", "awk", "gawk", "mawk", "sed", "ed", "vi", "vim", "nvim", "emacs",
	"ssh", "scp", "sftp", "rsync", "mosh", "tailscale", "curl", "wget", "nc", "ncat", "socat", "telnet", "ftp",
	"rm", "rmdir", "mv", "cp", "dd", "tee", "ln", "install", "truncate", "shred", "chmod", "chown", "tar", "unzip", "7z",
	"kill", "pkill", "killall", "crontab", "at", "batch", "systemd-run", "script", "expect", "gdb", "strace", "find", "flock", "nice", "ionice", "stdbuf", "busybox", "time",
	"npm", "pnpm", "yarn", "npx", "bunx", "pip", "pipx", "uv", "uvx", "make", "just", "cargo run", "go run", "go generate", "go install", "flutter run", "gh", "git push", "git config", "git rebase", "git filter-branch", "git submodule",
	"docker run", "docker exec", "docker compose", "docker cp", "docker build", "docker rm", "podman run", "podman exec", "podman cp", "podman build", "podman rm", "pacman", "yay", "paru", "flatpak",
	"sqlite3", "psql", "mysql", "mongosh", "redis-cli", "claude", "codex", "kairo", "hyprctl", "dbus-send", "busctl", "gdbus", "gsettings", "wtype", "ydotool", "xdotool",
}

// Lasting is false for a program whose yes ends with the chat.
func Lasting(name string) bool {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "sh "), "bash ")
	if script.MatchString(name) && !strings.Contains(name, "/") {
		return false
	}
	base, verb, _ := strings.Cut(name[strings.LastIndex(name, "/")+1:], " ")
	for _, p := range powerful {
		if p == base || p == base+" "+verb {
			return false
		}
	}
	// ./run.sh is another program in every folder.
	return !strings.Contains(name, "/") || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "~/")
}

// Pushes reports a git push. It can put a website live, so every one needs its
// own yes in a chat.
func Pushes(command string) bool {
	names, _ := Programs(command)
	return slices.Contains(names, "git push") || gitPush.MatchString(withoutMessages(command))
}

var gitPush = regexp.MustCompile(`\bgit\b[^;&|\n]*\spush\b`)

var (
	glob        = regexp.MustCompile(`[*?\[{]`)
	sourceFiles = regexp.MustCompile(`^(~/)?[\w/.-]*\*\.(go|py|ts|tsx|js|jsx|dart|rs|java|kt|c|h|cpp|cs|rb|php|html|css|md|log)$`) // no secrets have these names
	statusParam = regexp.MustCompile(`^[?!#$]$`)
)

// Open reports that everything a command works on can be read in its text, and
// that none of it is protected. Only such a command may run in a chat without a
// question: what is filled in later could be anything.
func Open(command, dir string) bool {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil || Secret(command) {
		return false
	}
	if dir == "" {
		dir = "~/"
	}
	dirs, open := []string{resolve(dir, "~/")}, true
	check := func(w *syntax.Word, prints bool) {
		text, _ := plain(w)
		for _, part := range w.Parts {
			if lit, ok := part.(*syntax.Lit); ok && glob.MatchString(lit.Value) && !sourceFiles.MatchString(text) {
				open = false
			}
		}
		syntax.Walk(w, func(node syntax.Node) bool {
			switch n := node.(type) {
			case *syntax.ParamExp:
				open = open && statusParam.MatchString(n.Param.Value)
			case *syntax.CmdSubst, *syntax.ArithmExp:
				open = open && prints
				return false // the commands in it are checked on their own
			case *syntax.ProcSubst, *syntax.ExtGlob:
				open = false
			}
			return open
		})
		for _, d := range dirs {
			if protectedPath(text, d) {
				open = false
			}
		}
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Redirect:
			if n.Word != nil && n.Op != syntax.DplOut && n.Op != syntax.DplIn {
				check(n.Word, false)
			}
		case *syntax.CallExpr:
			if len(n.Args) == 0 {
				break
			}
			name := n.Args[0].Lit()
			for _, w := range n.Args[1:] {
				check(w, name == "echo" || name == "printf")
				text, _ := plain(w)
				switch {
				case name == "jq" && strings.Contains(strings.ToLower(text), "env"),
					name == "ps" && text != "aux" && text != "-ef" && strings.Contains(text, "e"):
					open = false // prints the environment, which holds keys
				case name == "cd":
					for _, d := range slices.Clone(dirs) {
						dirs = append(dirs, resolve(text, d))
					}
					open = open && len(dirs) < 64
				}
			}
		}
		return open
	})
	return open
}

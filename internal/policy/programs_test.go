package policy

import (
	"strings"
	"testing"
)

func TestPrograms(t *testing.T) {
	Protect(nil)
	for command, want := range map[string]string{
		`f=$(ls -t ~/.claude/projects/x/*.jsonl | head -1); tail -n 3 "$f" | python3 -I -c 'import sys; print(1)'`: "python3",
		"python3 - <<'EOF'\nimport os\nos.remove('x')\nEOF":                                                        "python3",
		"curl -s localhost:8000 2>/dev/null && ffprobe a.mp4":                                                      "ffprobe",
		"git push origin main; git status":                                                                         "git push,git status",
		"ls | wc -l":                                                                                               "",
		"[ -f x ] && echo \"$(date)\" 2>&1":                                                                        "",
		"ls; $(echo rm) x":                                                                                         "?",
		"bash -c 'rm x'":                                                                                           "?",
		"ls | xargs rm":                                                                                            "?",
		"echo x > ~/.bashrc":                                                                                       "?",
		"find . -delete":                                                                                           "?",
		"find . -exec rm {} +":                                                                                     "?",
		"PATH=/tmp/x ls":                                                                                           "?",
		"ls() { rm x; }; ls":                                                                                       "?",
		"cat ~/.ka*/.e*":                                                                                           "?",
		`cat .s"s"h/../.env`:                                                                                       "?",
		"grep -r x ~":                                                                                              "?",
		`cat "$(rm x)"`:                                                                                            "rm",
		"diff <(rm x) y":                                                                                           "diff,rm",
		"ls &":                                                                                                     "",
		"nohup ./start.sh > shop.log 2>&1 &":                                                                       "./start.sh,writing to log files",
		"nohup bash -c x":                                                                                          "?",
		"echo x > ~/.ssh/a.log; rm y":                                                                              "writing to log files,rm",
		"sh /opt/start.sh && bash ./b.sh -x":                                                                       "sh /opt/start.sh,bash ./b.sh",
		"bash <(echo x)":                                                                                           "?",
		"sh ~/.ssh/x.sh":                                                                                           "?",
		`curl -s -o /dev/null -w "%{http_code}" --max-time 5 http://localhost:80/a`: "",
		"sed -n '1,80p;90p' a.go":        "",
		"sed -n 1,80p a.go -i":           "sed",
		"sed -n '1e rm x' a":             "sed",
		"sed -i 1,2p a":                  "sed",
		"sed -n 1p .env":                 "?",
		"curl localhost:80 example.com":  "curl",
		"curl -d x localhost":            "curl",
		"curl -o ~/.bashrc localhost":    "curl",
		"curl -w @/etc/hosts localhost":  "curl",
		`curl -w "%output{x}" localhost`: "curl",
		"curl localhost.example.com":     "curl",
		"curl localhost@example.com":     "curl",
		"echo 'unclosed":                 "?",
	} {
		names, known := Programs(command)
		got := strings.Join(names, ",")
		if !known {
			got = "?"
		}
		if got != want {
			t.Errorf("Programs(%q) = %q, want %q", command, got, want)
		}
	}
}

func TestOpen(t *testing.T) {
	Protect([]string{"~/Documents/work/keys"})
	for command, want := range map[string]bool{
		"ls -la ~/Documents | head -5":                                           true,
		`curl -s -o /dev/null -w "%{http_code}" localhost:80 || echo " down $?"`: true,
		"ps aux | grep kairo":                                                    true,
		"cd ~/Documents && cat notes.txt":                                        true,
		`find . -name "*.log"`:                                                   true,
		`echo "$(date)"`:                                                         true,
		"cd ~/Documents/work && cat keys/prod.txt":                               false,
		"cd ~/Documents; cd work; cat ./keys/../keys/a":                          false,
		"cat ~/Documents/work/ke*/prod.txt":                                      false,
		`cat "$F"`:                                                               false,
		`echo "$GOOGLE_CLIENT_SECRET"`:                                           false,
		`cat $(printf '.%s' env)`:                                                false,
		"cat < $F":                                                               false,
		"jq -n env":                                                              false,
		"ps eww":                                                                 false,
		"cat ~/.kairo/.env":                                                      false,
		"grep -n x internal/a/*.go":                                              true,
		"cat ~/.s*/*.md":                                                         false,
		"head ~/Documents/work/keys/*.md":                                        false,
		"cat *.json":                                                             false,
		"cat {a,b}":                                                              false,
		"echo my password":                                                       false,
	} {
		if got := Open(command, ""); got != want {
			t.Errorf("Open(%q) = %v, want %v", command, got, want)
		}
	}
	if Open("cat prod.txt", "~/Documents/work/keys") {
		t.Error("a protected folder is open")
	}
	for name, want := range map[string]bool{"systemctl status": true, "git commit": true, "/opt/x/start.sh": true, "./start.sh": false, "sh /opt/a.sh": true, "sh a.sh": false, "bash ./a.sh": false,
		"python3": false, "/usr/bin/python3": false, "git push": false, "docker ps": true, "docker run": false, "npm test": false} {
		if Lasting(name) != want {
			t.Errorf("Lasting(%q) = %v", name, !want)
		}
	}
}

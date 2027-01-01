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
		"curl -s localhost:8000 2>/dev/null && ffprobe a.mp4":                                                      "curl,ffprobe",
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
		"echo 'unclosed":                                                                                           "?",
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

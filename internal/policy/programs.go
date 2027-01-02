package policy

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// readers only look, so a job that has one yes may use them freely.
var readers = []string{"cd", "cut", "tr", "stat", "basename", "dirname", "sleep", "test", "[", "true", "false", "printf", "pgrep", "jq"}

// runners start other programs, so their name says nothing about what happens.
var runners = []string{"bash", "sh", "zsh", "fish", "eval", "source", ".", "exec", "command", "builtin", "xargs", "parallel", "env", "timeout", "watch", "trap"}

// writesLogs stands among the programs for output that goes to a .log file.
const writesLogs = "writing to log files"

// For these the first argument decides what happens.
var withVerb = []string{"git", "gh", "docker", "podman", "systemctl", "npm", "pnpm", "yarn", "make", "go", "cargo", "flutter", "pip", "uv", "kairo", "pacman"}

var (
	riskyVariable = regexp.MustCompile(`^(PATH|IFS|ENV|BASH_ENV|LD_.*|PYTHON.*|NODE_.*|GIT_.*)$`)
	logFile       = regexp.MustCompile(`^[\w~./-]*\w\.log$`)
	hiddenGlob    = regexp.MustCompile(`(^|/)\.[^/]*[*?\[{]`)
)

// Programs names what a shell command runs, leaving out the ones that only
// read. It is false when the command could do more than the names tell.
func Programs(command string) ([]string, bool) {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return nil, false
	}
	names, known := []string{}, true
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.FuncDecl:
			known = false
		case *syntax.Assign:
			if n.Name != nil && riskyVariable.MatchString(n.Name.Value) {
				known = false
			}
		case *syntax.Redirect:
			switch n.Op {
			case syntax.RdrIn, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc, syntax.DplIn, syntax.DplOut:
			default:
				known = known && n.Word != nil && (n.Word.Lit() == "/dev/null" || logFile.MatchString(n.Word.Lit()))
				if known && n.Word.Lit() != "/dev/null" && !slices.Contains(names, writesLogs) {
					names = append(names, writesLogs)
				}
			}
		case *syntax.CallExpr:
			if len(n.Args) > 0 {
				name, ok := program(n.Args)
				if !ok {
					known = false
				} else if name != "" && !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
		return known
	})
	return names, known
}

// program is empty for one that only reads.
func program(args []*syntax.Word) (string, bool) {
	name := args[0].Lit()
	if (name == "nohup" || name == "setsid") && len(args) > 1 { // they only start what follows
		return program(args[1:])
	}
	if name == "sh" || name == "bash" { // with a script it is that script, anything else is hidden
		if len(args) < 2 || !script.MatchString(args[1].Lit()) || Protected(args[1].Lit()) {
			return "", false
		}
		return name + " " + args[1].Lit(), true
	}
	if name == "curl" && looksLocally(args[1:]) {
		return "", true
	}
	if name == "sed" && printsLines(args[1:]) {
		return "", true
	}
	if name == "" || strings.ContainsAny(name, `*?[{\`) && name != "[" || slices.Contains(runners, name) {
		return "", false
	}
	for _, arg := range args[1:] {
		text, fixed := plain(arg)
		if Protected(text) || hiddenGlob.MatchString(text) {
			return "", false
		}
		switch {
		case name == "find" && strings.HasPrefix(text, "-") && !safeFind[text] && text != "-printf",
			name == "grep" && strings.HasPrefix(text, "-") && (strings.HasPrefix(text, "--") || strings.ContainsAny(text, "rRdf")),
			(name == "find" || name == "grep") && !fixed && strings.HasPrefix(text, "-"):
			return "", false
		}
	}
	if safeCommands[name] || slices.Contains(readers, name) {
		return "", true
	}
	if slices.Contains(withVerb, name) {
		if len(args) < 2 || args[1].Lit() == "" || strings.HasPrefix(args[1].Lit(), "-") {
			return "", false
		}
		name += " " + args[1].Lit()
	}
	return name, true
}

var (
	script     = regexp.MustCompile(`^[\w~./][\w~./-]*\.sh$`)
	localURL   = regexp.MustCompile(`^(https?://)?(localhost|127\.0\.0\.1)(:\d+)?(/[\w./?=&%-]*)?$`)
	quietFlags = regexp.MustCompile(`^(-[sSfiI]+|--silent|--show-error|--fail|--head|--include)$`)
)

var linesOnly = regexp.MustCompile(`^\d+(,\d+)?p(;\d+(,\d+)?p)*$`)

// printsLines is true for `sed -n 10,80p file`, the usual way to read a part.
func printsLines(args []*syntax.Word) bool {
	if len(args) < 2 || args[0].Lit() != "-n" {
		return false
	}
	lines, fixed := plain(args[1])
	for _, a := range args[2:] {
		text, whole := plain(a)
		if !whole || strings.HasPrefix(text, "-") || Protected(text) {
			return false
		}
	}
	return fixed && linesOnly.MatchString(lines)
}

// looksLocally is true for a curl that only loads a page from this computer.
func looksLocally(args []*syntax.Word) bool {
	pages := 0
	for i := 0; i < len(args); i++ {
		text, fixed := plain(args[i])
		next := ""
		if i+1 < len(args) {
			next, _ = plain(args[i+1])
		}
		switch {
		case !fixed:
			return false
		case localURL.MatchString(text):
			pages++
		case quietFlags.MatchString(text):
		case text == "-o" && next == "/dev/null", text == "-m", text == "--max-time", text == "--connect-timeout",
			text == "-w" && !strings.HasPrefix(next, "@") && !strings.Contains(next, "output{"): // those read and write files
			i++
		default:
			return false
		}
	}
	return pages > 0
}

// plain is a word without its quotes, and whether nothing in it is filled in later.
func plain(w *syntax.Word) (string, bool) {
	var b strings.Builder
	fixed := true
	add := func(parts []syntax.WordPart) {
		for _, p := range parts {
			switch p := p.(type) {
			case *syntax.Lit:
				b.WriteString(strings.ReplaceAll(p.Value, `\`, ""))
			case *syntax.SglQuoted:
				b.WriteString(p.Value)
				fixed = fixed && !p.Dollar
			case *syntax.DblQuoted:
			default:
				fixed = false
			}
		}
	}
	for _, p := range w.Parts {
		if q, ok := p.(*syntax.DblQuoted); ok {
			add(q.Parts)
		} else {
			add([]syntax.WordPart{p})
		}
	}
	return b.String(), fixed
}

// withoutMessages leaves out the text of git commit messages: it is never run,
// so "mail check" in one is not the mail program. Only fixed text is left out.
func withoutMessages(command string) string {
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return command
	}
	var messages []*syntax.Word
	usual := true
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.FuncDecl, *syntax.Assign:
			usual = false // git could be something else here
		case *syntax.CallExpr:
			if len(n.Args) < 4 || n.Args[0].Lit() != "git" || n.Args[1].Lit() != "commit" {
				if len(n.Args) > 0 && n.Args[0].Lit() == "alias" {
					usual = false
				}
				return true
			}
			for i, arg := range n.Args[:len(n.Args)-1] {
				if flag := arg.Lit(); flag != "-m" && flag != "-am" && flag != "--message" {
					continue
				}
				if _, fixed := plain(n.Args[i+1]); fixed {
					messages = append(messages, n.Args[i+1])
				}
			}
		}
		return true
	})
	if !usual {
		return command
	}
	for _, w := range slices.Backward(messages) {
		command = command[:w.Pos().Offset()] + "text" + command[w.End().Offset():]
	}
	return command
}

// Secret reports text that names or holds passwords, keys or protected files.
func Secret(text string) bool {
	return Protected(text) || secretWords.MatchString(text)
}

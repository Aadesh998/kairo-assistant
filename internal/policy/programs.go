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
var runners = []string{"bash", "sh", "zsh", "fish", "eval", "source", ".", "exec", "command", "builtin", "xargs", "parallel", "env", "nohup", "setsid", "timeout", "watch", "trap"}

// For these the first argument decides what happens.
var withVerb = []string{"git", "gh", "docker", "podman", "systemctl", "npm", "pnpm", "yarn", "make", "go", "cargo", "flutter", "pip", "uv", "kairo", "pacman"}

var (
	riskyVariable = regexp.MustCompile(`^(PATH|IFS|ENV|BASH_ENV|LD_.*|PYTHON.*|NODE_.*|GIT_.*)$`)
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
				known = known && n.Word != nil && n.Word.Lit() == "/dev/null"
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

// Secret reports text that names or holds passwords, keys or protected files.
func Secret(text string) bool {
	return Protected(text) || secretWords.MatchString(text)
}

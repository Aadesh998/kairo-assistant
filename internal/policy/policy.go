package policy

import (
	"encoding/json"
	"regexp"
	"strings"
)

type Level string

const (
	Safe  Level = "safe"
	Ask   Level = "ask"
	Never Level = "never"
)

var toolLevels = map[string]Level{
	"read_file":            Safe,
	"list_dir":             Safe,
	"list_windows":         Safe,
	"focus_window":         Safe,
	"switch_workspace":     Safe,
	"screenshot":           Safe,
	"open_url":             Safe,
	"open_app":             Safe,
	"desktop_notify":       Safe,
	"browser_read":         Safe,
	"add_task":             Safe,
	"list_habits":          Safe,
	"save_habit":           Safe,
	"list_tasks":           Safe,
	"complete_task":        Safe,
	"remember":             Safe,
	"recall":               Safe,
	"recent_activity":      Safe,
	"recent_mail":          Safe,
	"calendar_events":      Safe,
	"create_event":         Ask,
	"delegate_task":        Ask,
	"schedule_join":        Ask,
	"schedule_instruction": Safe,
	"finish_job":           Safe,
	"list_scheduled":       Safe,
	"cancel_scheduled":     Safe,
	"stop_running":         Safe,
	"use_skill":            Safe,
	"send_file":            Ask,
	"send_update":          Safe,
	"run_command":          Ask,
	"type_text":            Ask,
	"press_keys":           Ask,
	"join_meeting":         Ask,
}

var neverPatterns = []*regexp.Regexp{
	regexp.MustCompile("(^|[\\s;&|(`])sudo\\s"),
	regexp.MustCompile(`rm\s+-[a-zA-Z]*r[a-zA-Z]*f?\s+(/|~|\$HOME)\s*($|;|&)`),
	regexp.MustCompile(`rm\s+-[a-zA-Z]*f[a-zA-Z]*r?\s+(/|~|\$HOME)\s*($|;|&)`),
	regexp.MustCompile(`\bmkfs\b`),
	regexp.MustCompile(`\bdd\s+.*of=/dev/`),
	regexp.MustCompile(`\b(shutdown|reboot|poweroff)\b`),
	regexp.MustCompile(`:\(\)\s*\{`),
	regexp.MustCompile(`\.ssh/`),
	regexp.MustCompile(`curl[^|]*\|\s*(ba)?sh`),
	regexp.MustCompile(`wget[^|]*\|\s*(ba)?sh`),
	regexp.MustCompile(`\bchmod\s+-R\s+777\s+/`),
	regexp.MustCompile(`\brm\s+-[a-zA-Z]*r`),
	// A push that overwrites or deletes what is on the server.
	regexp.MustCompile(`\bgit\b.*\spush\b.*\s["']?(--(force|mirror|delete|prune)|-[a-zA-Z]*[fd]|\+|:)`),
	regexp.MustCompile(`\bgit\s+(reset\s+--hard|clean\s+-[a-z]*f)`),
	regexp.MustCompile(`\b(kubectl|terraform|pulumi|helm|eksctl)\b`),
	regexp.MustCompile(`\b(aws|gcloud|az|doctl|flyctl|vercel|netlify|wrangler)\s`),
	regexp.MustCompile(`\b(ssh|scp|sftp|rsync)\s.*@`),
	regexp.MustCompile(`\b(npm|pnpm|yarn)\s+publish\b|\bdocker\s+push\b`),
	regexp.MustCompile(`(?i)\b(drop\s+(table|database|schema)|truncate\s+table|delete\s+from)\b`),
	regexp.MustCompile(`\b(mail|sendmail|mutt|msmtp)\s`),
	regexp.MustCompile(`\b(env|printenv|export)\s*($|\|)`),
}

var safeCommands = map[string]bool{
	"ls": true, "cat": true, "pwd": true, "date": true, "whoami": true, "uptime": true,
	"df": true, "du": true, "free": true, "echo": true, "head": true, "tail": true,
	"wc": true, "grep": true, "find": true, "which": true, "ps": true, "uname": true,
}

var safeGit = map[string]bool{"status": true, "log": true, "diff": true, "show": true}

// A command runs without asking only when it is one plain line: no pipes,
// quotes, variables, globs or redirects that could hide something else.
var (
	plainCommand = regexp.MustCompile(`^[A-Za-z0-9 _./~=:,+@%-]+$`)
	plainFlag    = regexp.MustCompile(`^(-[A-Za-z0-9]+|--[a-z-]+(=[A-Za-z0-9]+)?)$`)
	appName      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

var safeFind = map[string]bool{
	"-name": true, "-iname": true, "-type": true, "-maxdepth": true, "-mindepth": true,
	"-size": true, "-mtime": true, "-mmin": true, "-empty": true, "-print": true,
}

func safeCommand(fields []string, dir string) bool {
	name, args := fields[0], fields[1:]
	if name == "git" {
		if len(args) == 0 || !safeGit[args[0]] {
			return false
		}
		args = args[1:]
	} else if !safeCommands[name] {
		return false
	}
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			// `ps e` prints the environment; `git show HEAD:file` names a file.
			if name == "ps" && arg != "aux" || name == "git" && strings.Contains(arg, ":") || protectedPath(arg, dir) {
				return false
			}
			continue
		}
		switch {
		case name == "find":
			if !safeFind[arg] {
				return false
			}
		case !plainFlag.MatchString(arg), strings.HasPrefix(arg, "--output"):
			return false
		case name == "grep" && (strings.HasPrefix(arg, "--") || strings.ContainsAny(arg, "rRdf")):
			return false // could read a whole folder, protected files included
		}
	}
	return true
}

func Check(tool string, in map[string]any) (Level, string) {
	text := func(key string) string {
		v, _ := in[key].(string)
		return v
	}
	switch tool {
	case "run_command":
		dir := text("dir")
		if dir == "" {
			dir = "~/"
		}
		if run := withoutMessages(text("command")); Protected(run) || never(run) || protectedPath(dir, "~/") {
			return Never, tool
		}
		return checkCommand(text("command"), dir)
	case "open_app":
		// The desktop runs this through a shell, so only a bare app name is safe.
		command := text("command")
		if Protected(command) || never(command) {
			return Never, tool
		}
		if !appName.MatchString(command) {
			return Ask, tool
		}
	case "delegate_task":
		if protectedPath(text("dir"), "") || Protected(text("task")) {
			return Never, tool
		}
		return Ask, "delegate_task:" + text("agent") + ":" + text("dir")
	case "send_file":
		if protectedPath(text("path"), "") {
			return Never, tool
		}
		return Ask, tool
	case "read_file", "list_dir":
		path := resolve(text("path"), "")
		if protectedPath(path, "") || strings.HasPrefix(path, "/etc") || strings.HasPrefix(path, "/boot") {
			return Never, tool
		}
	case "browser_read", "open_url":
		if strings.HasPrefix(strings.ToLower(text("url")), "file:") {
			return Never, tool
		}
	}
	return Default(tool), tool
}

// Default is the level of a tool before its arguments are known.
func Default(tool string) Level {
	if level, ok := toolLevels[tool]; ok {
		return level
	}
	return Ask
}

func never(command string) bool {
	for _, p := range neverPatterns {
		if p.MatchString(command) {
			return true
		}
	}
	return false
}

func checkCommand(command, dir string) (Level, string) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return Never, "run_command"
	}
	action := "run_command:" + fields[0]
	if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") && !strings.ContainsAny(fields[1], "/.~") {
		action += " " + fields[1]
	}
	if plainCommand.MatchString(command) && safeCommand(fields, dir) {
		return Safe, action
	}
	return Ask, action
}

var secretWords = regexp.MustCompile(`(?i)\b(passwords?|passwd|passcodes?|otp|pin\s*code|api[\s_-]?keys?|secret|tokens?|private[\s_-]?key|credentials?|cvv|card\s*number|ssn)\b|sk-[a-z0-9_-]{10,}|ghp_[a-z0-9]{20,}|AKIA[0-9A-Z]{16}`)

// Critical reports whether an Ask action still needs the owner's yes even when
// the owner asked for it directly, and is never learned: shell commands, handing work to another
// agent, and anything that touches secrets (.env, passwords, keys, tokens).
func Critical(tool string, in map[string]any) bool {
	switch tool {
	case "run_command", "open_app", "delegate_task":
		return true
	}
	data, _ := json.Marshal(in)
	text := string(data)
	return Protected(text) || secretWords.MatchString(text)
}

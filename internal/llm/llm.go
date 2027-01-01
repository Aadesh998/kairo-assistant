// Package llm runs Claude Code and Codex as subprocesses, signed in with the
// owner's own subscriptions. Kairo's tools reach them over MCP; their built-in
// tools are turned off so everything goes through Kairo's policy.
package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"kairo/internal/config"
)

const (
	Claude = "claude"
	Codex  = "codex"
)

type Client struct {
	Model      string
	Effort     string
	CodexModel string

	late sync.Map     // what still runs after the answer: session id to its cancel
	paid atomic.Int64 // until when Claude would bill extra usage, as Unix time
}

type Turn struct {
	Resume string // engine's own session id, empty for a new one
	System string
	Prompt string
	Socket string // Kairo's MCP socket, empty for no tools

	// Suggest gets Claude's guess of the next request, a moment after Run
	// returned the answer. Codex has none.
	Suggest func(text string)
}

type Result struct {
	Text    string
	Session string
}

// LimitError means what the subscription includes is used up.
type LimitError struct {
	Engine string
	Until  time.Time // zero when the engine did not say
}

func (e *LimitError) Error() string {
	text := e.Engine + " usage limit reached"
	if !e.Until.IsZero() {
		text += ", it resets at " + e.Until.Local().Format("Mon 15:04")
	}
	return text
}

var limitText = regexp.MustCompile(`(?i)(usage|session|weekly|5-hour|rate)[ _-]limit|hit your .{0,40}limit|out of credits`)

// codexOff are Codex features that act outside Kairo's tools.
var codexOff = []string{"shell_tool", "unified_exec", "apps", "browser_use", "browser_use_external", "computer_use",
	"multi_agent", "plugins", "image_generation", "goals", "hooks", "view_image"}

func (c *Client) Run(ctx context.Context, engine string, t Turn) (Result, error) {
	if engine == Codex {
		return c.codex(ctx, t)
	}
	return c.claude(ctx, t)
}

// Ask is a single question without tools or history.
func (c *Client) Ask(ctx context.Context, system, prompt string) (string, error) {
	t := Turn{System: system, Prompt: prompt}
	r, err := c.claude(ctx, t)
	var limit *LimitError
	if errors.As(err, &limit) {
		r, err = c.codex(ctx, t)
	}
	return r.Text, err
}

// maxLate is how long Claude may take for a suggestion after the answer.
const maxLate = 20 * time.Second

// claude returns as soon as the answer is there.
func (c *Client) claude(ctx context.Context, t Turn) (Result, error) {
	if stop, ok := c.late.LoadAndDelete(t.Resume); ok {
		stop.(context.CancelFunc)() // the next request is here, nobody needs the guess
	}
	if t.Suggest == nil {
		return c.runClaude(ctx, t, func(Result) {})
	}
	type end struct {
		res Result
		err error
	}
	first := make(chan end, 2)
	own, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, cancel)
	go func() {
		defer cancel()
		res, err := c.runClaude(own, t, func(res Result) {
			if !stop() {
				return // the owner stopped it
			}
			time.AfterFunc(maxLate, cancel)
			c.late.Store(res.Session, cancel)
			first <- end{res, nil}
		})
		stop()
		c.late.Delete(res.Session)
		first <- end{res, err}
	}()
	e := <-first
	return e.res, e.err
}

func (c *Client) runClaude(ctx context.Context, t Turn, answered func(Result)) (Result, error) {
	if until := time.Unix(c.paid.Load(), 0); time.Now().Before(until) {
		return Result{Session: t.Resume}, &LimitError{Engine: Claude, Until: until}
	}
	system, err := os.CreateTemp("", "kairo-system-*")
	if err != nil {
		return Result{}, err
	}
	defer os.Remove(system.Name())
	_, err = system.WriteString(t.System)
	system.Close()
	if err != nil {
		return Result{}, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--system-prompt-file", system.Name(),
		"--tools", "", "--setting-sources", "", "--strict-mcp-config"}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	if c.Effort != "" {
		args = append(args, "--effort", c.Effort)
	}
	if t.Socket == "" {
		args = append(args, "--no-session-persistence")
	} else {
		exe, err := os.Executable()
		if err != nil {
			return Result{}, err
		}
		servers, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"kairo": map[string]any{"command": exe, "args": []string{"mcp", t.Socket}}}})
		args = append(args, "--mcp-config", string(servers), "--allowedTools", "mcp__kairo")
	}
	if t.Resume != "" {
		args = append(args, "--resume", t.Resume)
	}
	if t.Suggest != nil {
		args = append(args, "--prompt-suggestions")
	}
	res := Result{Session: t.Resume}
	var failed error
	var until time.Time
	limited := false
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	err = stream(ctx, Claude, args, t.Prompt, func(line []byte) {
		var e struct {
			Type      string `json:"type"`
			Error     string `json:"error"`
			SessionID string `json:"session_id"`
			IsError   bool   `json:"is_error"`
			Result    string `json:"result"`
			Suggested string `json:"suggestion"`
			RateLimit struct {
				Status   string `json:"status"`
				ResetsAt int64  `json:"resetsAt"`
				Paid     bool   `json:"isUsingOverage"`
			} `json:"rate_limit_info"`
		}
		if json.Unmarshal(line, &e) != nil {
			return
		}
		if e.SessionID != "" {
			res.Session = e.SessionID
		}
		switch e.Type {
		case "rate_limit_event":
			if e.RateLimit.Status == "rejected" {
				limited = true
				until = time.Unix(e.RateLimit.ResetsAt, 0)
			}
			if e.RateLimit.Paid { // extra usage is billed on top of the subscription
				limited = true
				until = time.Unix(e.RateLimit.ResetsAt, 0)
				c.paid.Store(e.RateLimit.ResetsAt)
				cancel()
			}
		case "assistant":
			limited = limited || e.Error == "rate_limit"
		case "result":
			res.Text = strings.TrimSpace(e.Result)
			failed = nil
			if e.IsError {
				failed = errors.New("claude: " + e.Result)
			} else if !limited {
				answered(res)
			}
		case "prompt_suggestion":
			if t.Suggest != nil {
				t.Suggest(e.Suggested)
			}
		}
	})
	if failed == nil {
		failed = err
	}
	if failed != nil && (limited || limitText.MatchString(failed.Error())) {
		return res, &LimitError{Engine: Claude, Until: until}
	}
	return res, failed
}

func (c *Client) codex(ctx context.Context, t Turn) (Result, error) {
	args := []string{"exec"}
	prompt := t.Prompt
	if t.Resume != "" {
		args = append(args, "resume")
	} else {
		prompt = "<instructions>\n" + t.System + "\n</instructions>\n\n" + prompt
	}
	args = append(args, "--json", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules",
		"-c", `approval_policy="never"`, "-c", `sandbox_mode="read-only"`)
	for _, f := range codexOff {
		args = append(args, "--disable", f)
	}
	if c.CodexModel != "" {
		args = append(args, "--model", c.CodexModel)
	}
	if t.Socket == "" {
		args = append(args, "--ephemeral")
	} else {
		exe, err := os.Executable()
		if err != nil {
			return Result{}, err
		}
		command, _ := json.Marshal(exe)
		list, _ := json.Marshal([]string{"mcp", t.Socket})
		args = append(args, "-c", "mcp_servers.kairo.command="+string(command), "-c", "mcp_servers.kairo.args="+string(list),
			"-c", "mcp_servers.kairo.tool_timeout_sec=3600", "-c", `mcp_servers.kairo.default_tools_approval_mode="approve"`)
	}
	if t.Resume != "" {
		args = append(args, t.Resume)
	}
	args = append(args, "-")
	res := Result{Session: t.Resume}
	var failed error
	err := stream(ctx, Codex, args, prompt, func(line []byte) {
		var e struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if json.Unmarshal(line, &e) != nil {
			return
		}
		switch e.Type {
		case "thread.started":
			res.Session = e.ThreadID
		case "item.completed":
			if e.Item.Type == "agent_message" {
				res.Text = strings.TrimSpace(e.Item.Text)
			}
		case "turn.completed":
			failed = nil
		case "error":
			failed = errors.New("codex: " + e.Message)
		case "turn.failed":
			failed = errors.New("codex: " + e.Error.Message)
		}
	})
	if failed == nil {
		failed = err
	}
	if failed != nil && limitText.MatchString(failed.Error()) {
		return res, &LimitError{Engine: Codex}
	}
	return res, failed
}

// stream runs an engine and hands each line it prints to on.
func stream(ctx context.Context, name string, args []string, input string, on func([]byte)) error {
	dir := config.Path("engine")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir // Claude Code finds a session again only from the same folder
	cmd.Env = append(os.Environ(), "MCP_TOOL_TIMEOUT=3600000")
	cmd.Stdin = strings.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var errText strings.Builder
	cmd.Stderr = &errText
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	reader := bufio.NewReader(out)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			on(line)
		}
		if err != nil {
			if err != io.EOF && ctx.Err() == nil {
				cmd.Cancel()
			}
			break
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text := strings.TrimSpace(errText.String())
		if len(text) > 500 {
			text = text[len(text)-500:]
		}
		return fmt.Errorf("%s: %v: %s", name, err, text)
	}
	return nil
}

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"kairo/internal/approval"
	"kairo/internal/channels"
	"kairo/internal/chat"
	"kairo/internal/config"
	"kairo/internal/learning"
	"kairo/internal/llm"
	"kairo/internal/mcp"
	"kairo/internal/memory"
	"kairo/internal/persona"
	"kairo/internal/policy"
	"kairo/internal/skills"
	"kairo/internal/store"
	"kairo/internal/tools"
)

type Input struct {
	Text       string
	Origin     string
	Session    string // empty for the origin's own session
	Reason     string
	Autonomous bool
}

type Agent struct {
	Config    *config.Config
	Persona   *persona.Persona
	Store     *store.Store
	LLM       *llm.Client
	Tools     *tools.Registry
	Approvals *approval.Broker
	Learner   *learning.Learner
	Notifier  *channels.Notifier
	Memory    *memory.Manager
	OnStep    func(session, text string)
	OnEvent   func(e chat.Event)
	Skills    *skills.Library

	mu     sync.Mutex
	runs   map[*run]struct{}
	locks  map[string]chan struct{}
	last   []string
	screen chan struct{}
}

type run struct {
	session string
	cancel  context.CancelFunc
}

type turn struct {
	session string
	calls   int
	screen  bool
	actions []string
	auto    []string
	done    []string // finished tool calls, for the engine that takes over
}

// screenTools act on whatever is in front, so one request keeps the screen
// until it ends.
var screenTools = map[string]bool{
	"focus_window": true, "switch_workspace": true, "type_text": true, "press_keys": true,
	"open_app": true, "open_url": true, "join_meeting": true,
}

func (a *Agent) Handle(ctx context.Context, in Input) string {
	reply, _ := a.Run(ctx, in)
	return reply
}

// Run is Handle that also returns the actions (tool calls) the turn took.
// Requests in one session run in order; different sessions run side by side.
func (a *Agent) Run(ctx context.Context, in Input) (string, []string) {
	if in.Session == "" {
		in.Session = in.Origin
	}
	ctx, lock, finish := a.begin(ctx, in.Session)
	defer finish()
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return "Stopped before I started.", nil
	}

	sess, err := a.Store.OpenSession(in.Session, strings.ToUpper(in.Session[:1])+in.Session[1:])
	if err != nil {
		a.Store.Log("error", "session: "+err.Error())
		return "Sorry, I could not open this session: " + err.Error(), nil
	}
	if sess.Title == "" {
		a.Store.SetSessionTitle(sess.ID, title(in.Text))
	}
	a.Store.Log(in.Origin, "> "+in.Text)
	a.mu.Lock()
	last := a.last
	a.mu.Unlock()
	if !in.Autonomous {
		go a.Memory.Capture(context.WithoutCancel(ctx), in.Text, last)
	}
	asked := a.message(sess.ID, "user", in.Text)
	t := &turn{session: sess.ID}
	reply := a.think(ctx, in, &sess, asked, t)
	answered := a.message(sess.ID, "assistant", reply)
	if sess.ClaudeSeen == asked {
		sess.ClaudeSeen = answered
	}
	if sess.CodexSeen == asked {
		sess.CodexSeen = answered
	}
	a.Store.SaveEngineState(sess)
	a.Store.Log("reply", reply)
	a.mu.Lock()
	a.last = t.actions
	a.mu.Unlock()
	voiceUpdate := in.Origin == "voice" && a.Config.Notify.VoiceCommands
	if in.Autonomous || len(t.auto) > 0 || voiceUpdate {
		a.sendUpdate(context.WithoutCancel(ctx), in, reply, t)
	}
	return reply, t.actions
}

// think answers with Claude, or with Codex while Claude's limit is reached.
func (a *Agent) think(ctx context.Context, in Input, sess *store.Session, asked int64, t *turn) string {
	defer func() {
		if t.screen {
			<-a.screen
		}
	}()
	engine := sess.Engine
	if engine == "auto" {
		engine = llm.Claude
		if until := a.ClaudeLimitedUntil(); time.Now().Before(until) {
			engine = llm.Codex
			a.step(sess.ID, "Using Codex: Claude's limit resets at "+until.Local().Format("Mon 15:04"))
		}
	}
	res, err := a.ask(ctx, engine, in, sess, asked, t)
	var limit *llm.LimitError
	if errors.As(err, &limit) && engine == llm.Claude {
		until := limit.Until
		if until.IsZero() {
			until = time.Now().Add(30 * time.Minute)
		}
		a.Store.Set("claude_limited_until", until.Format(time.RFC3339))
		if sess.Engine == "auto" {
			a.step(sess.ID, "Claude's usage limit is reached, continuing with Codex")
			res, err = a.ask(ctx, llm.Codex, in, sess, asked, t)
		}
	}
	if ctx.Err() != nil {
		return "Stopped."
	}
	if err != nil {
		a.Store.Log("error", err.Error())
		return "Sorry, I could not finish: " + err.Error()
	}
	if res.Text == "" {
		return "I stopped without a final answer, so please check the result."
	}
	return res.Text
}

// ask runs one engine, telling it what happened in the session without it.
func (a *Agent) ask(ctx context.Context, engine string, in Input, sess *store.Session, asked int64, t *turn) (llm.Result, error) {
	id, seen := &sess.ClaudeID, &sess.ClaudeSeen
	if engine == llm.Codex {
		id, seen = &sess.CodexID, &sess.CodexSeen
	}
	calls := t.calls
	send := func() (llm.Result, error) {
		folder, err := os.MkdirTemp(config.Home(), "run-")
		if err != nil {
			return llm.Result{}, err
		}
		defer os.RemoveAll(folder)
		socket := filepath.Join(folder, "mcp")
		closeTools, err := mcp.Serve(ctx, socket, a.Tools.Specs(), func(ctx context.Context, name string, input map[string]any) mcp.Result {
			return a.runTool(ctx, in, name, input, t)
		})
		if err != nil {
			return llm.Result{}, err
		}
		defer closeTools()
		return a.LLM.Run(ctx, engine, llm.Turn{
			Resume: *id,
			System: a.stablePrompt(),
			Prompt: a.volatilePrompt(in) + a.missed(sess.ID, *seen, asked) + unfinished(t) + "\n<request>\n" + in.Text + "\n</request>",
			Socket: socket,
		})
	}
	res, err := send()
	var limit *llm.LimitError
	if err != nil && *id != "" && ctx.Err() == nil && !errors.As(err, &limit) && t.calls == calls {
		// The engine may have deleted its old session; start it again from ours.
		a.Store.Log("error", err.Error()+"; starting a new "+engine+" session")
		*id, *seen = "", 0
		res, err = send()
	}
	if res.Session != "" && !errors.As(err, &limit) {
		*id, *seen = res.Session, asked
	}
	return res, err
}

func (a *Agent) missed(session string, seen, asked int64) string {
	list, _ := a.Store.MessagesAfter(session, seen, 60)
	var b strings.Builder
	for _, m := range list {
		if m.ID < asked {
			text := m.Text
			if len(text) > 4000 {
				text = strings.ToValidUTF8(text[:4000], "") + "…"
			}
			b.WriteString(m.Role + ": " + text + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\nEarlier in this conversation (already handled, do not repeat it):\n" + b.String()
}

func unfinished(t *turn) string {
	if len(t.done) == 0 {
		return ""
	}
	return "\nThis request was interrupted. These tool calls already ran; check their effect and do not repeat them:\n- " + strings.Join(t.done, "\n- ") + "\n"
}

func (a *Agent) begin(parent context.Context, session string) (context.Context, chan struct{}, func()) {
	ctx, cancel := context.WithCancel(parent)
	r := &run{session, cancel}
	a.mu.Lock()
	if a.runs == nil {
		a.runs = map[*run]struct{}{}
		a.locks = map[string]chan struct{}{}
		a.screen = make(chan struct{}, 1)
	}
	a.runs[r] = struct{}{}
	lock := a.locks[session]
	if lock == nil {
		lock = make(chan struct{}, 1)
		a.locks[session] = lock
	}
	a.mu.Unlock()
	a.event(chat.Event{Kind: "status", Session: session})
	return ctx, lock, func() {
		cancel()
		a.mu.Lock()
		delete(a.runs, r)
		a.mu.Unlock()
		a.event(chat.Event{Kind: "status", Session: session})
	}
}

// Running reports whether the session has a request running or waiting.
func (a *Agent) Running(session string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for r := range a.runs {
		if r.session == session {
			return true
		}
	}
	return false
}

// Stop cancels the requests of one session, or all of them when it is empty.
func (a *Agent) Stop(session string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for r := range a.runs {
		if session == "" || r.session == session {
			r.cancel()
		}
	}
}

func (a *Agent) ClaudeLimitedUntil() time.Time {
	until, _ := time.Parse(time.RFC3339, a.Store.Get("claude_limited_until"))
	return until
}

func (a *Agent) LastActions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.last
}

func (a *Agent) event(e chat.Event) {
	if a.OnEvent != nil {
		a.OnEvent(e)
	}
}

func (a *Agent) message(session, role, text string) int64 {
	id := a.Store.AddMessage(session, role, text)
	a.event(chat.Event{Kind: "message", Session: session})
	return id
}

func (a *Agent) step(session, text string) {
	a.message(session, "step", text)
	if a.OnStep != nil {
		a.OnStep(session, text)
	}
}

func title(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 48 {
		return string(r[:47]) + "…"
	}
	return string(r)
}

func (a *Agent) runTool(ctx context.Context, in Input, name string, input map[string]any, t *turn) mcp.Result {
	detail := describe(name, input)
	fail := func(text string) mcp.Result { return mcp.Result{Text: text, IsError: true} }
	tool, ok := a.Tools.Get(name)
	if !ok {
		return fail("unknown tool")
	}
	t.calls++
	if t.calls > a.Config.MaxToolCalls {
		return fail(fmt.Sprintf("Limit of %d tool calls reached. Stop now and tell the owner what is finished and what is not.", a.Config.MaxToolCalls))
	}
	level, action := policy.Check(name, input)
	switch level {
	case policy.Never:
		a.Store.Log("blocked", detail)
		a.step(t.session, "Blocked: "+detail)
		return fail("Blocked by Kairo's safety policy. Do not try this again.")
	case policy.Ask:
		critical := policy.Critical(name, input)
		if !in.Autonomous && !critical {
			// The owner asked for this directly; only critical actions need a second yes.
		} else if auto, score := a.Learner.Auto(action); auto && !critical {
			t.auto = append(t.auto, fmt.Sprintf("%s (learned from your approvals, score %.2f)", detail, score))
		} else {
			ask := question(name, input)
			if len(ask) > maxQuestion {
				return fail("This is too long for the owner to check in one message. Split it into smaller steps or shorten it.")
			}
			answer := a.Approvals.Ask(ctx, approval.Request{Action: action, Question: ask, Reason: in.Reason, Session: t.session})
			if answer != approval.Yes {
				if answer == approval.No {
					a.Learner.Reward(action, -1, "denied")
				}
				a.Store.Log("denied", detail+" ("+answer+")")
				a.step(t.session, "Not approved ("+answer+"): "+detail)
				return fail("The owner did not approve this action (" + answer + "). Do not retry it.")
			}
			a.Learner.Reward(action, 1, "approved")
		}
	}
	if screenTools[name] && !t.screen {
		select {
		case a.screen <- struct{}{}:
			t.screen = true
		case <-ctx.Done():
			return fail("stopped")
		}
	}
	a.step(t.session, stepLabel(name, input))
	res, err := tool.Run(ctx, input)
	t.actions = append(t.actions, action)
	if err != nil {
		a.Store.Log("tool", detail+" failed: "+err.Error())
		t.done = append(t.done, detail+" (failed)")
		a.message(t.session, "step", "Failed: "+err.Error())
		return fail("error: " + err.Error())
	}
	a.Store.Log("tool", detail)
	t.done = append(t.done, detail)
	if strings.TrimSpace(res.Text) == "" {
		res.Text = "ok"
	}
	return mcp.Result{Text: res.Text, PNG: res.Image}
}

func (a *Agent) sendUpdate(ctx context.Context, in Input, reply string, t *turn) {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🤖 %s · %s\n%s", a.Config.Name, time.Now().Format("15:04"), reply))
	if in.Reason != "" {
		b.WriteString("\nWhy: " + in.Reason)
	}
	for _, note := range t.auto {
		b.WriteString("\nDone without asking: " + note)
	}
	a.Notifier.Send(ctx, channels.Update{
		Text:    b.String(),
		Buttons: []channels.Button{{Label: "👍 Good", Data: "/good"}, {Label: "👎 Don't do this", Data: "/bad"}},
	})
}

func stepLabel(name string, input map[string]any) string {
	arg := func(key string) string {
		v, _ := input[key].(string)
		if len(v) > 60 {
			v = v[:60] + "…"
		}
		return v
	}
	switch name {
	case "open_app":
		return "Opening " + arg("command") + "…"
	case "open_url", "browser_read":
		return "Opening " + arg("url") + "…"
	case "run_command":
		return "Running " + arg("command") + "…"
	case "screenshot":
		return "Looking at your screen…"
	case "list_windows", "focus_window", "switch_workspace":
		return "Checking your windows…"
	case "type_text", "press_keys":
		return "Typing…"
	case "join_meeting", "schedule_join":
		return "Setting up the meeting…"
	case "delegate_task":
		return "Handing to Claude Code: " + arg("task")
	case "calendar_events", "create_event":
		return "Checking your calendar…"
	case "recent_mail":
		return "Reading your mail…"
	case "add_task", "list_tasks", "complete_task":
		return "Updating your tasks…"
	case "remember", "recall":
		return "Checking my memory…"
	}
	return strings.ReplaceAll(name, "_", " ") + "…"
}

// maxQuestion keeps a whole question inside one Telegram or Slack message.
const maxQuestion = 2500

// question shows the owner everything that will run, never cut short.
func question(name string, input map[string]any) string {
	if command, ok := input["command"].(string); ok {
		text := "May I run this?\n" + command
		if dir, _ := input["dir"].(string); dir != "" {
			text += "\nin " + dir
		}
		return text
	}
	keys := slices.Sorted(maps.Keys(input))
	text := "May I " + strings.ReplaceAll(name, "_", " ") + "?"
	for _, key := range keys {
		value, ok := input[key].(string)
		if !ok {
			data, _ := json.Marshal(input[key])
			value = string(data)
		}
		// Indented, so a value cannot pass itself off as another field.
		text += "\n" + strings.ReplaceAll(key, "_", " ") + ": " + strings.ReplaceAll(value, "\n", "\n  ")
	}
	return text
}

func describe(name string, input map[string]any) string {
	data, _ := json.Marshal(input)
	text := string(data)
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	return name + " " + text
}

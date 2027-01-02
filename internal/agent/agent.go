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
	Files      []int64    // uploads that came with it
	Job        *tools.Job // the scheduled job this is a run of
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
	reply  int64
	screen chan struct{}
	// programs allowed in one chat, until Kairo restarts
	granted map[string][]string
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
	suggest chan string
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
		if in.Job != nil {
			in.Job.End(tools.JobCancelled, "")
		}
		return "Stopped before I started.", nil
	}

	sess, err := a.Store.OpenSession(in.Session, strings.ToUpper(in.Session[:1])+in.Session[1:])
	if err != nil {
		a.Store.Log("error", "session: "+err.Error())
		return "Sorry, I could not open this session: " + err.Error(), nil
	}
	if sess.Title == "" {
		name := in.Text
		if f := a.files(in.Files); strings.TrimSpace(name) == "" && len(f) > 0 {
			name = f[0].Name
		}
		a.Store.SetSessionTitle(sess.ID, title(name))
	}
	a.Store.Log(in.Origin, "> "+in.Text)
	a.mu.Lock()
	last := a.last
	a.mu.Unlock()
	if !in.Autonomous {
		go a.Memory.Capture(context.WithoutCancel(ctx), in.Text, last)
	}
	// The event comes last, so the apps load the message with everything on it.
	asked := a.Store.AddMessage(sess.ID, "user", in.Text)
	a.Store.SetMessageReason(asked, in.Reason)
	a.Store.Suggest(sess.ID, "", asked)
	for _, id := range in.Files {
		a.Store.AttachFile(id, sess.ID, asked)
	}
	a.event(chat.Event{Kind: "message", Session: sess.ID})
	ctx = tools.WithSession(ctx, sess.ID)
	if in.Job != nil {
		ctx = tools.WithJob(ctx, in.Job)
	}
	t := &turn{session: sess.ID}
	if in.Origin == "app" {
		t.suggest = make(chan string, 1)
	}
	reply := a.think(ctx, in, &sess, asked, t)
	answered := a.Store.AddMessage(sess.ID, "assistant", reply)
	a.Store.SetMessageActions(answered, t.actions)
	a.Store.AttachSent(sess.ID, answered)
	a.event(chat.Event{Kind: "message", Session: sess.ID})
	if sess.ClaudeSeen == asked {
		sess.ClaudeSeen = answered
	}
	if sess.CodexSeen == asked {
		sess.CodexSeen = answered
	}
	a.Store.SaveEngineState(sess)
	a.Store.Log("reply", reply)
	if t.suggest != nil {
		go func() {
			select {
			case text := <-t.suggest:
				a.Store.Suggest(sess.ID, text, answered)
				a.event(chat.Event{Kind: "status", Session: sess.ID})
			case <-time.After(30 * time.Second): // most turns have none
			}
		}()
	}
	a.mu.Lock()
	a.last, a.reply = t.actions, answered
	a.mu.Unlock()
	voiceUpdate := in.Origin == "voice" && a.Config.Notify.VoiceCommands
	finished := true // a check that found nothing new, or a failure, is not news here
	if in.Job != nil {
		state, _ := in.Job.Outcome()
		finished = state == tools.JobDone
	}
	if finished && (in.Autonomous || len(t.auto) > 0 || voiceUpdate) {
		a.sendUpdate(context.WithoutCancel(ctx), in, reply, answered, t)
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
		if in.Job != nil {
			in.Job.End(tools.JobCancelled, "")
		}
		return "Stopped."
	}
	if err != nil {
		if in.Job != nil {
			in.Job.End(tools.JobFailed, err.Error())
		}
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
		var suggest func(string)
		if t.suggest != nil {
			suggest = func(text string) {
				if text = strings.Join(strings.Fields(text), " "); text == "" || len(text) > 300 {
					return
				}
				select {
				case t.suggest <- text:
				default:
				}
			}
		}
		return a.LLM.Run(ctx, engine, llm.Turn{
			Suggest: suggest,
			Resume:  *id,
			System:  a.stablePrompt(),
			Prompt:  a.volatilePrompt(in) + a.missed(sess.ID, *seen, asked) + unfinished(t) + "\n<request>\n" + in.Text + attached(a.files(in.Files)) + "\n</request>",
			Socket:  socket,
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
	files := a.Store.SessionFiles(session)
	var b strings.Builder
	for _, m := range list {
		if m.ID < asked {
			text := m.Text
			if len(text) > 4000 {
				text = strings.ToValidUTF8(text[:4000], "") + "…"
			}
			b.WriteString(m.Role + ": " + text + attached(files[m.ID]) + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\nEarlier in this conversation (already handled, do not repeat it):\n" + b.String()
}

func (a *Agent) files(ids []int64) []store.File {
	var list []store.File
	for _, id := range ids {
		if f, err := a.Store.File(id); err == nil && f.ID != 0 {
			list = append(list, f)
		}
	}
	return list
}

func attached(files []store.File) string {
	if len(files) == 0 {
		return ""
	}
	text := "\n\nAttached files, already saved on this computer. Open them with read_file if the request needs it. Without a request, only say what arrived and where. Never run or install one unless asked:"
	for _, f := range files {
		text += "\n- " + f.Name + " (" + f.Kind + "): " + f.Path
	}
	return text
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

// LastReply is the message id of the newest reply, 0 if there is none yet.
func (a *Agent) LastReply() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reply
}

// Post adds a message from Kairo to a chat, for work that ends later.
func (a *Agent) Post(session, text string) {
	a.message(session, "assistant", text)
	a.event(chat.Event{Kind: "activity"})
}

// command adds a line to the command log.
func (a *Agent) command(session, name, about string, input map[string]any, status string) int64 {
	text, _ := input["command"].(string)
	if text == "" { // delegate_task writes its own line
		return 0
	}
	defer a.event(chat.Event{Kind: "activity"})
	return a.Store.AddCommand(session, about, text, status)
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
	about, _ := input[tools.Why].(string)
	about = strings.Join(strings.Fields(about), " ") // one line, so it cannot pass itself off as the question
	delete(input, tools.Why)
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
	mustAsk := a.Learner.MustAsk(action)
	if mustAsk && level == policy.Safe {
		level = policy.Ask
	}
	switch level {
	case policy.Never:
		a.Store.Log("blocked", detail)
		a.step(t.session, "Blocked: "+detail)
		a.command(t.session, name, about, input, "blocked")
		return fail("Blocked by Kairo's safety policy. Do not try this again.")
	case policy.Ask:
		critical := policy.Critical(name, input)
		shell, _ := input["command"].(string)
		pushes := name == "run_command" && policy.Pushes(shell)
		if pushes && in.Autonomous {
			a.Store.Log("blocked", detail)
			a.step(t.session, "Blocked: "+detail)
			a.command(t.session, name, about, input, "blocked")
			return fail("Kairo pushes only when the owner asks for it in a chat. Do not try this again; tell the owner it is ready to push.")
		}
		// A yes inside a job covers the same programs for the rest of that job.
		var programs []string
		covers := false
		// In a chat the owner can allow programs from now on. What runs on its
		// own never uses that: nobody is there to notice.
		var missing []string
		open := false
		if name == "run_command" && !pushes && !policy.Secret(shell) {
			names, known := policy.Programs(shell)
			dir, _ := input["dir"].(string)
			if in.Job != nil {
				programs, covers = names, known
			} else if !in.Autonomous && !mustAsk && known && policy.Open(shell, dir) {
				open, missing = true, a.notAllowed(t.session, names)
			}
		}
		if !in.Autonomous && !critical && !mustAsk {
			// The owner asked for this directly; only critical actions need a second yes.
		} else if auto, score := a.Learner.Auto(action); auto && !critical {
			t.auto = append(t.auto, fmt.Sprintf("%s (learned from your approvals, score %.2f)", detail, score))
		} else if covers && !mustAsk && in.Job.Allows(programs) {
			// Listed in the chat and under Activity like every other command.
		} else if open && len(missing) == 0 {
			// It only reads, or the owner allowed these programs.
		} else {
			ask := question(name, input)
			if len(ask)+len(about) > maxQuestion {
				return fail("This is too long for the owner to check in one message. Split it into smaller steps or shorten it.")
			}
			reason := in.Reason
			if covers {
				reason += ". Your yes also covers later commands of this job that " + strings.TrimSuffix("use "+strings.Join(programs, ", ")+" or ", "use  or ") + "only read"
			}
			request := approval.Request{Action: action, About: about, Question: ask, Reason: reason, Session: t.session}
			if open {
				request.Always = offer(missing)
			}
			answer := a.Approvals.Ask(ctx, request)
			if answer == approval.Always && open {
				a.allow(t.session, missing)
				answer = approval.Yes
			}
			if answer != approval.Yes {
				if in.Job != nil {
					why := "You did not allow a step it needs."
					if answer == approval.Timeout {
						why = "It needed your OK, and you did not answer in time."
					}
					in.Job.Deny(why)
				}
				if answer == approval.No {
					a.Learner.Reward(action, -1, "denied")
				}
				a.Store.Log("denied", detail+" ("+answer+")")
				a.step(t.session, "Not approved ("+answer+"): "+detail)
				a.command(t.session, name, about, input, "denied")
				return fail("The owner did not approve this action (" + answer + "). Do not retry it.")
			}
			a.Learner.Reward(action, 1, "approved")
			if covers {
				in.Job.Allow(programs)
			}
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
	label := stepLabel(name, input)
	if about != "" {
		label = about + "\n" + label
	}
	a.step(t.session, label)
	command := a.command(t.session, name, about, input, "running")
	res, err := tool.Run(ctx, input)
	if command != 0 {
		status := "done"
		if ctx.Err() != nil {
			status = "stopped"
		} else if err != nil || res.Failed {
			status = "failed"
		}
		a.Store.EndCommand(command, status)
		a.event(chat.Event{Kind: "activity"})
	}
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
	return mcp.Result{Text: res.Text, Image: res.Image}
}

func (a *Agent) sendUpdate(ctx context.Context, in Input, reply string, id int64, t *turn) {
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
		Page:    in.Session,
		Buttons: []channels.Button{{Label: "👍 Perfect", Data: fmt.Sprintf("/good %d", id)}, {Label: "👎 Ask me first", Data: fmt.Sprintf("/bad %d", id)}},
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
		command, _ := input["command"].(string)
		return "Running " + command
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

// maxQuestion keeps a whole question inside one Telegram message.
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

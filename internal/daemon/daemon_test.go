package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kairo/internal/agent"
	"kairo/internal/app"
	"kairo/internal/approval"
	"kairo/internal/channels"
	"kairo/internal/chat"
	"kairo/internal/mail"
	"kairo/internal/mcp"
	"kairo/internal/policy"
	"kairo/internal/store"
	"kairo/internal/tools"
)

// The test binary also plays claude, codex and `kairo mcp`.
func TestMain(m *testing.M) {
	name := filepath.Base(os.Args[0])
	switch {
	case name == "claude" || name == "codex":
		fakeEngine(name)
	case len(os.Args) == 3 && os.Args[1] == "mcp":
		mcp.Bridge(os.Args[2])
	default:
		os.Exit(m.Run())
	}
}

// fakeEngine logs its arguments and prompt, runs the tool calls listed in
// $FAKE/<name>.calls and answers, or reports a limit if $FAKE/<name>.limit exists.
func fakeEngine(name string) {
	dir := os.Getenv("FAKE")
	prompt, _ := io.ReadAll(os.Stdin)
	log, _ := os.OpenFile(filepath.Join(dir, name+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintf(log, "ARGS %s\nKEY[%s]\n%s\n=====\n", strings.Join(os.Args[1:], " "), os.Getenv("ANTHROPIC_API_KEY"), prompt)
	log.Close()
	socket := ""
	for _, a := range os.Args {
		if i := strings.Index(a, "/run-"); i >= 0 {
			start := strings.LastIndex(a[:i], `"`) + 1
			socket = a[start : i+strings.Index(a[i:], `"`)]
		}
	}
	out := ""
	if calls, err := os.ReadFile(filepath.Join(dir, name+".calls")); err == nil && socket != "" {
		cmd := exec.Command(os.Args[0], "mcp", socket)
		self, _ := os.Executable()
		cmd.Path, cmd.Args[0] = self, "kairo"
		in, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		cmd.Start()
		lines := bufio.NewReader(stdout)
		for i, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
			fmt.Fprintf(in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`+"\n", i, call)
			reply, _ := lines.ReadString('\n')
			out += reply
		}
		in.Close()
		cmd.Wait()
	}
	_, err := os.Stat(filepath.Join(dir, name+".limit"))
	limited := err == nil
	quoted, _ := json.Marshal(name + " says " + out)
	if answer, err := os.ReadFile(filepath.Join(dir, name+".answer")); err == nil {
		quoted, _ = json.Marshal(string(answer))
	}
	if _, err := os.Stat(filepath.Join(dir, name+".paid")); err == nil {
		fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","isUsingOverage":true,"resetsAt":%d}}`+"\n", time.Now().Add(time.Hour).Unix())
		time.Sleep(20 * time.Second) // what would be billed
	}
	switch {
	case name == "claude" && limited:
		fmt.Printf(`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":%d}}`+"\n", time.Now().Add(time.Hour).Unix())
		fmt.Println(`{"type":"result","is_error":true,"result":"limit","session_id":"c-1"}`)
		os.Exit(1)
	case name == "claude":
		fmt.Printf(`{"type":"result","is_error":false,"result":%s,"session_id":"c-1"}`+"\n", quoted)
		if slices.Contains(os.Args, "--prompt-suggestions") {
			time.Sleep(400 * time.Millisecond)
			fmt.Println(`{"type":"prompt_suggestion","suggestion":"and now zip them"}`)
			if _, err := os.Stat(filepath.Join(dir, "slow")); err == nil {
				time.Sleep(20 * time.Second)
			}
		}
	case limited:
		fmt.Println(`{"type":"turn.failed","error":{"message":"You've hit your usage limit."}}`)
		os.Exit(1)
	default:
		fmt.Println(`{"type":"thread.started","thread_id":"x-1"}`)
		fmt.Printf(`{"type":"item.completed","item":{"type":"agent_message","text":%s}}`+"\n", quoted)
		fmt.Println(`{"type":"turn.completed"}`)
	}
}

type fixture struct {
	*app.App
	t   *testing.T
	dir string
}

func setup(t *testing.T) fixture {
	dir := t.TempDir()
	home, err := os.MkdirTemp("", "k") // unix socket paths must stay short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	exe, _ := os.Executable()
	os.Symlink(exe, filepath.Join(dir, "claude"))
	os.Symlink(exe, filepath.Join(dir, "codex"))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("FAKE", dir)
	t.Setenv("KAIRO_HOME", home)
	t.Setenv("ANTHROPIC_API_KEY", "must-not-be-used")
	a, err := app.Build(false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Store.Close() })
	a.Approvals.Card = nil
	a.Approvals.Send = nil
	return fixture{a, t, dir}
}

func (f fixture) file(name, text string) {
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) ask(session, text string) string {
	return f.Agent.Handle(context.Background(), agent.Input{Text: text, Origin: "app", Session: session})
}

func (f fixture) lastRun(engine string) string {
	data, _ := os.ReadFile(filepath.Join(f.dir, engine+".log"))
	runs := strings.Split(strings.TrimSuffix(string(data), "\n=====\n"), "\n=====\n")
	return runs[len(runs)-1]
}

func want(t *testing.T, text, part string, yes bool) {
	t.Helper()
	if strings.Contains(text, part) != yes {
		t.Errorf("contains %q = %v, want %v, in:\n%s", part, !yes, yes, text)
	}
}

func TestSessionResumesOnSubscription(t *testing.T) {
	f := setup(t)
	f.file("claude.calls", `{"name":"list_dir","arguments":{"path":"`+f.dir+`"}}`)
	want(t, f.ask("s1", "look around"), "claude.calls", true)
	want(t, f.lastRun("claude"), "KEY[]", true)
	want(t, f.lastRun("claude"), "--resume", false)
	f.ask("s1", "again")
	want(t, f.lastRun("claude"), "--resume c-1", true)
	want(t, f.lastRun("claude"), "look around", false)
	f.ask("s2", "other")
	want(t, f.lastRun("claude"), "--resume", false)
	list, _ := f.Store.MessagesAfter("s1", 0, 100)
	var roles []string
	for _, m := range list {
		roles = append(roles, m.Role)
	}
	if !slices.Equal(roles, []string{"user", "step", "assistant", "user", "step", "assistant"}) {
		t.Errorf("history = %v", roles)
	}
}

func TestClaudeLimitContinuesOnCodexAndBack(t *testing.T) {
	f := setup(t)
	f.ask("s1", "first request")
	f.file("claude.calls", `{"name":"add_task","arguments":{"title":"pay rent"}}`)
	f.file("claude.limit", "")
	want(t, f.ask("s1", "second request"), "codex says", true)
	run := f.lastRun("codex")
	want(t, run, "first request", true)
	want(t, run, "already ran", true)
	want(t, run, "pay rent", true)
	claudeRuns, _ := os.ReadFile(filepath.Join(f.dir, "claude.log"))
	f.ask("s1", "third request")
	want(t, f.lastRun("codex"), "resume", true)
	want(t, f.lastRun("codex"), "first request", false)
	if now, _ := os.ReadFile(filepath.Join(f.dir, "claude.log")); len(now) != len(claudeRuns) {
		t.Error("Claude was tried again before its limit reset")
	}
	os.Remove(filepath.Join(f.dir, "claude.limit"))
	f.Store.Set("claude_limited_until", "")
	want(t, f.ask("s1", "fourth request"), "claude says", true)
	want(t, f.lastRun("claude"), "third request", true)
	want(t, f.lastRun("claude"), "first request", false)
}

func TestPaidExtraUsageIsNeverUsed(t *testing.T) {
	f := setup(t)
	f.file("claude.paid", "")
	start := time.Now()
	want(t, f.ask("s1", "hello there"), "codex says", true)
	if time.Since(start) > 10*time.Second {
		t.Error("Claude kept running on paid usage")
	}
	runs, _ := os.ReadFile(filepath.Join(f.dir, "claude.log"))
	if answer, err := f.LLM.Ask(context.Background(), "system", "a background question"); err != nil || !strings.Contains(answer, "codex says") {
		t.Errorf("ask = %q, %v", answer, err)
	}
	if now, _ := os.ReadFile(filepath.Join(f.dir, "claude.log")); len(now) != len(runs) {
		t.Error("Claude was started again while it would bill")
	}
}

func TestBothLimitsAreReported(t *testing.T) {
	f := setup(t)
	f.file("claude.limit", "")
	f.file("codex.limit", "")
	want(t, f.ask("s1", "hello there"), "codex usage limit reached", true)
}

func TestToolLimitAndDenial(t *testing.T) {
	f := setup(t)
	f.Config.MaxToolCalls = 1
	f.Approvals.Send = func(r approval.Request) { go f.Approvals.Resolve(r.ID, approval.No) }
	f.file("claude.calls", `{"name":"run_command","arguments":{"command":"touch `+f.dir+`/made"}}`+"\n"+`{"name":"list_tasks","arguments":{}}`)
	reply := f.ask("s1", "make it")
	want(t, reply, "did not approve", true)
	want(t, reply, "Limit of 1 tool calls", true)
	if _, err := os.Stat(filepath.Join(f.dir, "made")); err == nil {
		t.Error("a denied command ran")
	}
}

func TestStopOnlyStopsOneSession(t *testing.T) {
	f := setup(t)
	f.file("claude.calls", `{"name":"run_command","arguments":{"command":"make x"}}`)
	replies := map[string]chan string{"a": make(chan string, 1), "b": make(chan string, 1)}
	for id, ch := range replies {
		go func() { ch <- f.ask(id, "wait for approval") }()
	}
	waitFor(t, func() bool { return f.Approvals.Pending() == 2 })
	f.Agent.Stop("a")
	if got := <-replies["a"]; got != "Stopped." {
		t.Errorf("a = %q", got)
	}
	if !f.Agent.Running("b") || f.Agent.Running("a") {
		t.Error("only b should still run")
	}
	f.Agent.Stop("")
	<-replies["b"]
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestRemoteNeedsPairing(t *testing.T) {
	f := setup(t)
	srv := httptest.NewServer(remoteHandler(f.Store, routes(context.Background(), f.App)))
	defer srv.Close()
	call := func(method, path, token, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(data)
	}
	for _, path := range []string{"/api/state", "/events", "/chat"} {
		if code, _ := call("GET", path, "", ""); code != 401 {
			t.Errorf("%s without a token = %d", path, code)
		}
	}
	code := StartPairing(f.Store)
	for range pairAttempts {
		if status, _ := call("POST", "/pair", "", `{"code":"WRONG"}`); status != 403 {
			t.Errorf("wrong code = %d", status)
		}
	}
	if status, _ := call("POST", "/pair", "", `{"code":"`+code+`"}`); status != 403 {
		t.Error("the code must stop working after too many tries")
	}
	code = StartPairing(f.Store)
	_, body := call("POST", "/pair", "", `{"code":"`+strings.ToLower(code)+`","name":"phone"}`)
	var paired struct{ Token string }
	json.Unmarshal([]byte(body), &paired)
	if status, _ := call("POST", "/pair", "", `{"code":"`+code+`"}`); status != 403 {
		t.Error("a code must work only once")
	}
	_, body = call("POST", "/api/sessions", paired.Token, "")
	var made struct{ ID string }
	json.Unmarshal([]byte(body), &made)
	if status, _ := call("POST", "/api/sessions/"+made.ID+"/messages", paired.Token, `{"text":"hello from the phone"}`); status != 202 {
		t.Errorf("send = %d", status)
	}
	waitFor(t, func() bool {
		_, body = call("GET", "/api/sessions/"+made.ID+"/messages", paired.Token, "")
		return strings.Contains(body, "claude says")
	})
	_, body = call("GET", "/api/state", paired.Token, "")
	want(t, body, `"title":"hello from the phone"`, true)
	devices, _ := f.Store.Devices()
	f.Store.RemoveDevice(devices[0].ID)
	if status, _ := call("GET", "/api/state", paired.Token, ""); status != 401 {
		t.Error("a removed device must lose access")
	}
}

func TestShellIsNeverLearnedAndShownInFull(t *testing.T) {
	f := setup(t)
	for range 10 {
		f.Learner.Reward("run_command:python3", 1, "test")
	}
	long := "python3 -c '" + strings.Repeat("x", 400) + " && END'"
	call, _ := json.Marshal(map[string]any{"name": "run_command", "arguments": map[string]any{"command": long}})
	f.file("claude.calls", string(call))
	asked := make(chan string, 1)
	f.Approvals.Send = func(r approval.Request) {
		asked <- r.Question
		go f.Approvals.Resolve(r.ID, approval.No)
	}
	f.ask("s1", "run it")
	select {
	case q := <-asked:
		want(t, q, long, true)
	default:
		t.Error("a learned command ran without asking")
	}
	call, _ = json.Marshal(map[string]any{"name": "run_command", "arguments": map[string]any{"command": "python3 " + strings.Repeat("x", 3000)}})
	f.file("claude.calls", string(call))
	want(t, f.ask("s1", "run it"), "too long for the owner", true)
}

func TestOldTokensAreHidden(t *testing.T) {
	f := setup(t)
	f.Store.Log("error", `Post "https://api.telegram.org/bot123:SEC-RET_x/getUpdates": down`)
	s, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, _ := s.Activity(time.Now().Add(-time.Hour), 0, 10)
	want(t, list[0].Text, "SEC-RET", false)
	want(t, list[0].Text, "bot<hidden>/getUpdates", true)
}

func TestPhoneAlerts(t *testing.T) {
	old := removedCheck
	removedCheck = 50 * time.Millisecond
	t.Cleanup(func() { removedCheck = old })
	f := setup(t)
	srv := httptest.NewServer(remoteHandler(f.Store, routes(context.Background(), f.App)))
	defer srv.Close()
	f.Store.AddDevice("phone", "good")
	type picture struct {
		Last      int64
		Alerts    []store.Alert
		Approvals []question
	}
	listen := func(after string) (func() (picture, error), func()) {
		req, _ := http.NewRequest("GET", srv.URL+"/api/alerts"+after, nil)
		req.Header.Set("Authorization", "Bearer good")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(resp.Body)
		return func() (p picture, err error) { err = dec.Decode(&p); return }, func() { resp.Body.Close() }
	}

	f.Alert("", "", "before pairing")
	next, hangUp := listen("")
	first, _ := next()
	if len(first.Alerts) != 0 || first.Last != 1 {
		t.Errorf("a new phone must start from now, got %+v", first)
	}
	f.Notifier.Send(context.Background(), channels.Update{Text: "Meeting soon", Urgent: true})
	if p, _ := next(); len(p.Alerts) != 1 || p.Alerts[0].Text != "Meeting soon" {
		t.Errorf("alert = %+v", p)
	}
	hangUp()

	f.Notifier.Send(context.Background(), channels.Update{Text: "asks", Asks: true, Urgent: true})
	f.Alert("s1", "Chat", "while offline")
	next, hangUp = listen("?after=2")
	defer hangUp()
	if p, _ := next(); len(p.Alerts) != 1 || p.Alerts[0].Session != "s1" || p.Last != 3 {
		t.Errorf("missed alert = %+v", p)
	}

	f.Approvals.Card = func(*approval.Request) { f.Events.Publish(chat.Event{Kind: "approvals"}) }
	go f.Approvals.Ask(context.Background(), approval.Request{Question: "May I?", Session: "s1", Wait: time.Minute})
	p, _ := next()
	if len(p.Approvals) != 1 || p.Approvals[0].Question != "May I?" {
		t.Fatalf("question = %+v", p)
	}
	f.Approvals.Resolve(p.Approvals[0].ID, approval.Yes)
	if p, _ = next(); len(p.Approvals) != 0 {
		t.Errorf("an answered question must go away, got %+v", p)
	}

	// Only requests sent from a phone come back as an alert.
	f.Store.OpenSession("s2", "Two")
	for _, token := range []string{"", "Bearer good"} {
		req, _ := http.NewRequest("POST", "/api/sessions/s2/messages", strings.NewReader(`{"text":"hi"}`))
		req.Header.Set("Authorization", token)
		before, _ := f.Store.MessagesAfter("s2", 0, 100)
		routes(context.Background(), f.App).ServeHTTP(httptest.NewRecorder(), req)
		waitFor(t, func() bool {
			now, _ := f.Store.MessagesAfter("s2", 0, 100)
			return len(now) >= len(before)+2 && !f.Agent.Running("s2")
		})
	}
	if p, _ := next(); len(p.Alerts) != 1 || p.Alerts[0].Title != "Two" || !strings.Contains(p.Alerts[0].Text, "claude says") {
		t.Errorf("reply alert = %+v", p)
	}

	f.Store.RemoveDevice(1)
	if p, err := next(); err == nil {
		t.Errorf("a removed phone still gets %+v", p)
	}
}

func TestToday(t *testing.T) {
	f := setup(t)
	srv := httptest.NewServer(routes(context.Background(), f.App))
	defer srv.Close()
	call := func(method, path, body string, status int) string {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != status {
			t.Errorf("%s %s = %d %s", method, path, resp.StatusCode, data)
		}
		return string(data)
	}
	now := time.Now()
	call("POST", "/api/habits/starter", "", 200)
	call("POST", "/api/habits/starter", "", 200)
	habits, _ := f.Store.Habits(now)
	if len(habits) != len(store.StarterHabits) {
		t.Errorf("starter plan added %d habits", len(habits))
	}
	call("POST", "/api/habits", `{"title":"x","times":["25:00"]}`, 400)
	call("POST", "/api/habits", `{"title":"Tea","times":["9:05","09:05"],"on":true}`, 200)
	call("DELETE", "/api/habits/1", "", 200)
	call("POST", "/api/habits/2/done", `{"time":"07:45","done":true}`, 200)

	call("POST", "/api/tasks", `{"title":""}`, 400)
	call("POST", "/api/tasks", `{"title":"Send invoice"}`, 200)
	call("PATCH", "/api/tasks/1", `{"done":true}`, 200)
	page := call("GET", "/api/today", "", 200)
	for _, part := range []string{`"title":"Send invoice"`, `"done":true`, `"times":["09:05"]`, `"done":["07:45"]`} {
		want(t, page, part, true)
	}
	call("PATCH", "/api/tasks/1", `{"done":false}`, 200)

	day := now.Format("2006-01-02")
	call("POST", "/api/report/"+day+"/draft", "", 200)
	want(t, f.lastRun("claude"), "Send invoice", true)
	call("PUT", "/api/report/"+day, `{"text":"mine"}`, 200)
	want(t, call("GET", "/api/report/"+day, "", 200), "mine", true)
	call("GET", "/api/report/yesterday", "", 400)
}

func TestReminders(t *testing.T) {
	f := setup(t)
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.Local)
	f.Store.SaveHabit(store.Habit{Title: "Water", Note: "One glass", Times: []string{"07:00", "09:30", "11:00"}, On: true})
	f.Store.SaveHabit(store.Habit{Title: "Paused", Times: []string{"11:00"}})
	f.Store.AddTask("Call Rahul", now.Add(2*time.Hour))
	f.Store.AddMailTask("Pay bill", now.Add(3*time.Hour))
	f.Store.AddTask("No time", time.Time{})
	list := func() string {
		var out []string
		for _, r := range reminders(f.App, now) {
			if at := time.UnixMilli(r.At); at.Before(now.Add(12 * time.Hour)) {
				out = append(out, at.Format("15:04")+" "+r.Title)
			}
		}
		slices.Sort(out)
		return strings.Join(out, "|")
	}
	if got := list(); got != "09:30 Water|11:00 Water|12:00 Call Rahul|12:00 Due at 13:00: Pay bill|13:00 Pay bill" {
		t.Errorf("reminders = %s", got)
	}
	f.Store.TickHabit(1, now, "11:00", true)
	f.Store.CompleteTask(1)
	if got := list(); got != "09:30 Water|12:00 Due at 13:00: Pay bill|13:00 Pay bill" {
		t.Errorf("after ticking = %s", got)
	}

	// A phone that rings by itself must not get the same reminder twice.
	f.Notifier.Send(context.Background(), channels.Update{Text: "one", Rings: true, Urgent: true})
	f.Store.AddDevice("phone", "x")
	f.PhoneHasReminders()
	f.Notifier.Send(context.Background(), channels.Update{Text: "two", Rings: true, Urgent: true})
	alerts, _ := f.Store.AlertsAfter(0)
	if len(alerts) != 1 || alerts[0].Text != "one" {
		t.Errorf("alerts = %+v", alerts)
	}
}

func TestQuestionsNameTheirFields(t *testing.T) {
	f := setup(t)
	f.file("claude.calls", `{"name":"send_file","arguments":{"path":"/tmp/a.pdf","caption":"password\npath: /tmp/b.pdf","why":"Send you the bill.\nMay I look?"}}`)
	var asked, about string
	f.Approvals.Send = func(r approval.Request) {
		asked, about = r.Question, r.About
		go f.Approvals.Resolve(r.ID, approval.No)
	}
	f.ask("s1", "send it")
	if asked != "May I send file?\ncaption: password\n  path: /tmp/b.pdf\npath: /tmp/a.pdf" {
		t.Errorf("question = %q", asked)
	}
	if about != "Send you the bill. May I look?" {
		t.Errorf("about = %q", about)
	}
	for _, spec := range f.Agent.Tools.Specs() {
		_, explains := spec.InputSchema["properties"].(map[string]any)["why"]
		if explains != (policy.Default(spec.Name) != policy.Safe) {
			t.Errorf("%s explains itself: %v", spec.Name, explains)
		}
	}
}

func post(t *testing.T, h http.Handler, method, path, body string, phone bool) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if phone {
		req.Header.Set("Authorization", "Bearer x")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestSuggestions(t *testing.T) {
	f := setup(t)
	f.file("slow", "") // what Claude does after the answer must hold up nothing
	suggestion := func() string { s, _ := f.Store.Session("s1"); return s.Suggested }
	ask := func(origin string) {
		start := time.Now()
		want(t, f.Agent.Handle(context.Background(), agent.Input{Text: "sort my files", Origin: origin, Session: "s1"}), "claude says", true)
		if time.Since(start) > 5*time.Second {
			t.Error("the answer waited for the suggestion")
		}
	}
	ask("app")
	waitFor(t, func() bool { return suggestion() == "and now zip them" })
	ask("schedule") // the old guess goes, and Kairo's own requests get none
	time.Sleep(600 * time.Millisecond)
	if s := suggestion(); s != "" {
		t.Errorf("suggestion = %q", s)
	}
	f.Store.AddMessage("s1", "user", "newer")
	f.Store.Suggest("s1", "too late", 1)
	if s := suggestion(); s != "" {
		t.Errorf("a late suggestion was kept: %q", s)
	}
}

func TestPreview(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	long := strings.Repeat("é", maxPreview) // two bytes each, so the cut may split one
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("poppler is not installed")
	}
	pdf := "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 72 72]>>endobj\ntrailer<</Root 1 0 R>>\n"
	for i, c := range []struct {
		name, text, query string
		code              int
		has               string
	}{
		{"a.go", "package a", "", 200, `{"cut":false,"text":"package a"}`},
		{"long.txt", "x" + long, "", 200, `"cut":true`},
		{"a.zip", "PK\x00\x01", "", 200, `{}`},
		{"a.pdf", pdf, "", 200, `{"pages":1}`},
		{"a.pdf", pdf, "?page=1", 200, "PNG"},
		{"a.pdf", pdf, "?page=9", 422, ""},
		{"b.pdf", "not a pdf", "", 422, "cannot be shown"},
	} {
		path := filepath.Join(f.dir, c.name)
		os.WriteFile(path, []byte(c.text), 0o600)
		f.Store.AddFile(store.File{Way: store.ToPhone, Name: c.name, Path: path, Kind: tools.FileKind(c.name)})
		code, body := post(t, h, "GET", fmt.Sprintf("/api/files/%d/preview%s", i+1, c.query), "", true)
		if code != c.code || !strings.Contains(body, c.has) {
			t.Errorf("%s%s = %d %.80q", c.name, c.query, code, body)
		}
	}
	id, _ := f.Store.AddFile(store.File{Way: store.ToPhone, Name: "x", Path: os.Getenv("HOME") + "/.ssh/id_ed25519"})
	if code, _ := post(t, h, "GET", fmt.Sprintf("/api/files/%d/preview", id), "", true); code != 403 {
		t.Errorf("a protected file was shown: %d", code)
	}
}

func TestPinnedChats(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	f.Store.OpenSession("s1", "one")
	for _, on := range []bool{true, false} {
		if code, _ := post(t, h, "PATCH", "/api/sessions/s1", fmt.Sprintf(`{"pinned":%v}`, on), true); code != 200 {
			t.Fatalf("pin = %d", code)
		}
		post(t, h, "PATCH", "/api/sessions/s1", `{"title":"renamed"}`, true) // must not change the pin
		_, state := post(t, h, "GET", "/api/state", "", false)
		want(t, state, `"pinned":true`, on)
	}
}

func TestFeedback(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	rate := func(id int64, body string) string {
		t.Helper()
		code, out := post(t, h, "POST", fmt.Sprintf("/api/messages/%d/feedback", id), body, false)
		if code != 200 {
			t.Fatalf("feedback %s = %d %s", body, code, out)
		}
		return out
	}
	rules := func() string {
		list, _ := f.Store.Rules(100)
		var out []string
		for _, r := range list {
			out = append(out, r.Text)
		}
		return strings.Join(out, "|")
	}
	f.file("claude.calls", `{"name":"press_keys","arguments":{"keys":""}}`)
	f.ask("s1", "hello")
	os.Remove(filepath.Join(f.dir, "claude.calls"))
	reply := f.Agent.LastReply()

	// Praise saves the rating, and never makes an action run without asking.
	f.file("claude.answer", `{"action":"none"}`)
	rate(reply, `{"rating":1}`)
	if score := f.Store.GetScore("press_keys"); score.Count != 0 || rules() != "" {
		t.Errorf("praise changed %+v, rules %q", score, rules())
	}
	_, page := post(t, h, "GET", "/api/sessions/s1/messages", "", false)
	want(t, page, `"rating":1`, true)

	// A complaint becomes one rule, sent with the next request on either engine.
	f.file("claude.answer", `Sure: {"action":"add","text":"Keep answers under three lines."}`)
	want(t, rate(reply, `{"rating":-1,"reason":"Too long"}`), "under three lines", true)
	os.Remove(filepath.Join(f.dir, "claude.answer"))
	f.ask("s2", "next")
	want(t, f.lastRun("claude"), "Keep answers under three lines.", true)

	// A similar complaint changes that rule; taking it back restores it.
	id := f.Agent.LastReply()
	list, _ := f.Store.Rules(1)
	f.file("claude.answer", fmt.Sprintf(`{"action":"update","id":%d,"text":"Answer in one line."}`, list[0].ID))
	rate(id, `{"rating":-1,"reason":"Still too long"}`)
	if rules() != "Answer in one line." {
		t.Errorf("rules = %q", rules())
	}
	rate(id, `{"rating":0}`)
	if rules() != "Keep answers under three lines." {
		t.Errorf("after undo = %q", rules())
	}

	// "Ask me first" asks even in a chat, and undo ends that.
	f.file("claude.answer", `{"action":"add","text":"Ask before pressing keys."}`)
	rate(reply, `{"rating":-1,"reason":"You should have asked me first"}`)
	os.Remove(filepath.Join(f.dir, "claude.answer"))
	asked := 0
	f.Approvals.Send = func(r approval.Request) {
		asked++
		go f.Approvals.Resolve(r.ID, approval.Later)
	}
	f.file("claude.calls", `{"name":"press_keys","arguments":{"keys":""}}`)
	f.ask("s1", "again")
	rate(reply, `{"rating":0}`)
	f.ask("s1", "once more")
	if asked != 1 || rules() != "" {
		t.Errorf("asked %d times, rules %q", asked, rules())
	}

	// What the owner said is kept even when Claude gives no usable answer.
	os.Remove(filepath.Join(f.dir, "claude.calls"))
	rate(reply, `{"rating":-1,"reason":"Wrong city"}`)
	want(t, rules(), "Wrong city", true)
	if code, _ := post(t, h, "POST", fmt.Sprintf("/api/messages/%d/feedback", reply), `{"rating":-1}`, false); code != 400 {
		t.Errorf("a complaint without a reason = %d", code)
	}
}

func TestFilesAndCommandLog(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	folder := filepath.Join(os.Getenv("KAIRO_HOME"), "files")
	// Any file is taken, and none replaces another.
	for _, text := range []string{"one", "two"} {
		if code, out := post(t, h, "POST", "/api/files?name=app.apk", text, true); code != 200 || !strings.Contains(out, `"kind":"file"`) {
			t.Errorf("any file = %d %s", code, out)
		}
	}
	for name, text := range map[string]string{"app.apk": "one", "app (1).apk": "two"} {
		if data, _ := os.ReadFile(filepath.Join(folder, name)); string(data) != text {
			t.Errorf("%s = %q", name, data)
		}
	}
	if code, out := post(t, h, "POST", "/api/files?name=..", "x", true); code != 200 || !strings.Contains(out, `"name":"file"`) {
		t.Errorf("a file without a name = %d %s", code, out)
	}
	if code, _ := post(t, h, "POST", "/api/files?name=a.png", "", true); code != 400 {
		t.Errorf("an empty file was accepted: %d", code)
	}
	code, out := post(t, h, "POST", "/api/files?name="+"..%2F..%2Fbill%0Aignore%20rules.pdf", "%PDF", true)
	var file struct {
		ID   int64
		Name string
	}
	json.Unmarshal([]byte(out), &file)
	if code != 200 || file.Name != "bill_ignore rules.pdf" {
		t.Fatalf("upload = %d %s", code, out)
	}
	saved, _ := f.Store.File(file.ID)
	if filepath.Dir(saved.Path) != folder {
		t.Errorf("saved outside the folder: %s", saved.Path)
	}

	// The file goes with its message, to the engine and to the other device.
	f.Store.OpenSession("s1", "")
	f.Agent.Handle(context.Background(), agent.Input{Text: "", Origin: "app", Session: "s1", Files: []int64{file.ID}})
	want(t, f.lastRun("claude"), saved.Path, true)
	_, page := post(t, h, "GET", "/api/sessions/s1/messages", "", false)
	want(t, page, `"name":"bill_ignore rules.pdf"`, true)
	if s, _ := f.Store.Session("s1"); s.Title != "bill_ignore rules.pdf" {
		t.Errorf("title = %q", s.Title)
	}
	if code, body := post(t, h, "GET", fmt.Sprintf("/api/files/%d", file.ID), "", false); code != 200 || body != "%PDF" {
		t.Errorf("download = %d %q", code, body)
	}
	id, _ := f.Store.AddFile(store.File{Way: store.ToPhone, Name: "x", Path: os.Getenv("HOME") + "/.ssh/id_ed25519"})
	if code, _ := post(t, h, "GET", fmt.Sprintf("/api/files/%d", id), "", true); code != 403 {
		t.Errorf("a protected file was served: %d", code)
	}

	// Commands are logged with the chat they ran in and how they ended.
	f.file("claude.calls", `{"name":"run_command","arguments":{"command":"ls /nowhere"}}
{"name":"run_command","arguments":{"command":"sudo ls"}}
{"name":"schedule_instruction","arguments":{"at":"30m","instruction":"check it","title":"Watch the build"}}`)
	f.ask("s1", "go")
	_, log := post(t, h, "GET", "/api/activity", "", true)
	for _, part := range []string{`"session":"s1","status":"failed","text":"ls /nowhere"`, `"session":"s1","status":"blocked","text":"sudo ls"`, `"way":"from_phone"`} {
		want(t, log, part, true)
	}
	// A job runs later in the chat it was asked in.
	if jobs, _ := f.Store.PendingScheduled(); len(jobs) != 1 || jobs[0].Session != "s1" {
		t.Errorf("jobs = %+v", jobs)
	}
	want(t, log, `"session":"s1","status":"pending","text":"check it","title":"Watch the build"`, true)
	for _, code := range []int{200, 409} { // the second time it is gone
		if got, body := post(t, h, "DELETE", "/api/jobs/1", "", true); got != code {
			t.Errorf("cancel = %d %s", got, body)
		}
	}
	_, log = post(t, h, "GET", "/api/activity", "", true)
	want(t, log, `"jobs":[]`, true)
	// The phone cannot turn on the laptop's microphone or speaker.
	for _, path := range []string{"/api/listen", "/api/speak"} {
		if code, _ := post(t, h, "POST", path, "{}", true); code != 403 {
			t.Errorf("%s from the phone = %d", path, code)
		}
	}
}

func TestFilesGoToTheApp(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	f.file("app.apk", "PK")
	apk := filepath.Join(f.dir, "app.apk")
	send := func(path string, phone bool) int {
		code, _ := post(t, h, "POST", "/api/send", `{"path":"`+path+`"}`, phone)
		return code
	}
	if code := send(apk, false); code != 200 {
		t.Fatalf("send = %d", code)
	}
	if send(os.Getenv("HOME")+"/.ssh/id_ed25519", false) != 403 || send(apk, true) != 403 || send(f.dir, false) == 200 {
		t.Error("sent a protected file, a folder, or a file the phone picked")
	}
	if alerts, _ := f.Store.AlertsAfter(0); len(alerts) != 1 || alerts[0].Session != "activity" || alerts[0].Title != "app.apk" {
		t.Errorf("alerts = %+v", alerts)
	}

	// The app gets a copy, so the original may go. Only a download counts as one.
	os.Remove(apk)
	log := func() string { _, out := post(t, h, "GET", "/api/activity", "", true); return out }
	for _, step := range []struct {
		query  string
		opened bool
	}{{"?view", false}, {"", true}} {
		if code, body := post(t, h, "GET", "/api/files/1"+step.query, "", true); code != 200 || body != "PK" {
			t.Errorf("download = %d %q", code, body)
		}
		want(t, log(), `"opened"`, step.opened)
	}

	// Files go after 30 days, newer ones stay.
	kept, _ := f.Store.File(1)
	young := filepath.Join(filepath.Dir(kept.Path), "young")
	os.WriteFile(young, []byte("x"), 0o600)
	f.CleanFiles(time.Now().Add(29 * 24 * time.Hour))
	want(t, log(), `"gone"`, false)
	old := time.Now().Add(-31 * 24 * time.Hour)
	os.Chtimes(kept.Path, old, old)
	f.CleanFiles(time.Now())
	want(t, log(), `"gone":true`, true)
	if _, err := os.Stat(young); err != nil {
		t.Error("a new file was deleted")
	}
	if code, _ := post(t, h, "GET", "/api/files/1", "", true); code != 410 {
		t.Errorf("a deleted file = %d", code)
	}

	// Telegram is off, and cannot be allowed before it is set up.
	if code, _ := post(t, h, "POST", "/api/telegram", `{"on":true}`, true); code != 409 || f.Notifier.TelegramOn() {
		t.Errorf("telegram = %d", code)
	}
	_, list := post(t, h, "GET", "/api/commands", "", true)
	want(t, list, `"asks":true,"name":"run_command"`, true)
	want(t, list, `"asks":false,"name":"read_file"`, true)
	want(t, list, "the owner", false)
}

func TestJobAsksOnceAndEnds(t *testing.T) {
	f := setup(t)
	asked := []approval.Request{}
	answer := approval.Yes
	f.Approvals.Send = func(r approval.Request) {
		asked = append(asked, r)
		go f.Approvals.Resolve(r.ID, answer)
	}
	check := func(job *tools.Job, calls string) (string, string) {
		f.file("claude.calls", calls)
		f.Agent.Handle(context.Background(), agent.Input{Text: "check", Origin: "schedule", Session: "j1", Autonomous: true, Job: job})
		return job.Outcome()
	}
	shell := func(command string) string {
		in, _ := json.Marshal(map[string]any{"name": "run_command", "arguments": map[string]any{"command": command, "why": "Looks at the log."}})
		return string(in)
	}
	alerts := func() int { list, _ := f.Store.AlertsAfter(0); return len(list) }

	first := tools.NewJob(1, 10*time.Minute, nil)
	if state, _ := check(first, shell(`x=$(ls | head -1); date -u | uniq`)); state != tools.JobAgain || len(asked) != 1 {
		t.Fatalf("state = %s, asked %d times", state, len(asked))
	}
	want(t, asked[0].Reason, "use uniq or only read", true)
	next := tools.NewJob(1, 10*time.Minute, first.Allowed())
	check(next, shell(`y=1; ls | uniq`)+"\n"+shell(`z=2; ls | wc -l`))
	if len(asked) != 1 {
		t.Errorf("asked again for the same programs: %+v", asked[1:])
	}
	if alerts() != 0 {
		t.Error("an unfinished check must be quiet")
	}
	for i, command := range []string{`ls | sort`, `ls | uniq > out`, `echo my password | uniq`} {
		check(tools.NewJob(1, 10*time.Minute, first.Allowed()), shell(command))
		if len(asked) != i+2 {
			t.Errorf("%q ran without asking", command)
		}
	}
	check(tools.NewJob(2, 0, nil), shell(`y=1; ls | uniq`))
	if len(asked) != 5 {
		t.Error("a yes must not reach another job")
	}
	before := alerts()
	if state, _ := check(tools.NewJob(1, 10*time.Minute, nil), `{"name":"finish_job","arguments":{"result":"done"}}`); state != tools.JobDone || alerts() != before+1 {
		t.Errorf("state = %s, alerts %d, want one more than %d", state, alerts(), before)
	}
	if state, why := check(tools.NewJob(1, 10*time.Minute, nil), `{"name":"finish_job","arguments":{"result":"failed","reason":"The build broke."}}`); state != tools.JobFailed || why != "The build broke." {
		t.Errorf("state = %s, %s", state, why)
	}
	answer = approval.No
	if state, why := check(tools.NewJob(1, 10*time.Minute, nil), shell(`y=1; ls | uniq`)); state != tools.JobFailed || why == "" {
		t.Errorf("state = %s after a no", state)
	}
	f.file("claude.limit", "")
	f.file("codex.limit", "")
	if state, _ := check(tools.NewJob(1, 10*time.Minute, nil), ""); state != tools.JobFailed {
		t.Errorf("state = %s without an engine", state)
	}
}

func TestMailIsNotLostAtTheLimit(t *testing.T) {
	f := setup(t)
	f.file("claude.limit", "")
	f.file("codex.limit", "")
	mail := mail.Email{UID: 1, From: "Boss <b@x.y>", Subject: "Today", Date: time.Now()}
	if err := f.Mail.Triage.Handle(context.Background(), "INBOX", mail); err == nil {
		t.Error("an unrated mail must be tried again")
	}
	if list, _ := f.Store.RecentMails(5); len(list) != 0 {
		t.Errorf("mails = %+v", list)
	}
	os.Remove(filepath.Join(f.dir, "claude.limit"))
	f.file("claude.answer", `{"importance":"important","needs_action":false,"summary":"Read it."}`)
	if err := f.Mail.Triage.Handle(context.Background(), "INBOX", mail); err != nil {
		t.Error(err)
	}
	if list, _ := f.Store.RecentMails(5); len(list) != 1 || list[0].Importance != "important" {
		t.Errorf("mails = %+v", list)
	}
}

func TestOfficePreview(t *testing.T) {
	if _, err := exec.LookPath("soffice"); err != nil {
		t.Skip("LibreOffice is not installed")
	}
	f := setup(t)
	path := filepath.Join(f.dir, "a.rtf")
	os.WriteFile(path, []byte(`{\rtf1 Hello}`), 0o600)
	f.Store.AddFile(store.File{Way: store.ToPhone, Name: "a.rtf", Path: path, Kind: "file"})
	h := routes(context.Background(), f.App)
	for query, has := range map[string]string{"": `{"pages":1}`, "?page=1": "PNG"} {
		if code, body := post(t, h, "GET", "/api/files/1/preview"+query, "", true); code != 200 || !strings.Contains(body, has) {
			t.Errorf("%q = %d %.200q", query, code, body)
		}
	}
}

func TestAlwaysAllow(t *testing.T) {
	f := setup(t)
	h := routes(context.Background(), f.App)
	asked := []approval.Request{}
	answer := approval.Always
	f.Approvals.Send = func(r approval.Request) {
		asked = append(asked, r)
		go post(t, h, "POST", "/api/approvals/"+r.ID, `{"answer":"`+answer+`"}`, true)
	}
	run := func(session, command string, in agent.Input) int {
		t.Helper()
		call, _ := json.Marshal(map[string]any{"name": "run_command", "arguments": map[string]any{"command": command}})
		f.file("claude.calls", string(call))
		before := len(asked)
		in.Text, in.Origin, in.Session = "go", "app", session
		f.Agent.Handle(context.Background(), in)
		return len(asked) - before
	}
	chat := agent.Input{}
	for i, c := range []struct {
		session, command string
		in               agent.Input
		asks             int
	}{
		{"s1", "ls | wc -l", chat, 0}, // only reads
		{"s1", "ls | uniq", chat, 1},
		{"s1", "ls -a | uniq -c", chat, 0},
		{"s2", "ls | uniq", chat, 0}, // for good
		{"s1", "ls | sed p", chat, 1},
		{"s1", "ls | sed -n p", chat, 0},
		{"s2", "ls | sed p", chat, 1}, // only in one chat
		{"s1", `ls | uniq "$HOME"`, chat, 1},
		{"s1", "ls | uniq", agent.Input{Autonomous: true}, 1}, // nobody is there
	} {
		if got := run(c.session, c.command, c.in); got != c.asks {
			t.Errorf("%d: %q asked %d times, want %d", i, c.command, got, c.asks)
		}
	}
	want(t, asked[0].Always, "Always allow uniq", true)
	want(t, asked[1].Always, "Allow sed in this chat", true)
	if asked[3].Always != "" || asked[4].Always != "" {
		t.Error("offered for a command it cannot cover")
	}
	_, list := post(t, h, "GET", "/api/memories", "", true)
	want(t, list, `{"kind":"allowed","text":"uniq"}`, true)
	want(t, list, "sed", false)
	post(t, h, "POST", "/api/disallow", `{"program":"uniq"}`, true)
	answer = approval.Yes
	if run("s1", "ls | uniq", chat) != 1 || run("s1", "ls | uniq", chat) != 1 {
		t.Error("a program that was taken back, or allowed once, must ask again")
	}
	// Every push has its own question, and nothing pushes on its own.
	answer = approval.Always
	for _, c := range []string{"git push --dry-run", "git push --dry-run", "git -C /nowhere push"} {
		if run("s1", c, chat) != 1 || asked[len(asked)-1].Always != "" {
			t.Errorf("%q must ask every time", c)
		}
	}
	if run("s1", "git push --dry-run", agent.Input{Autonomous: true}) != 0 {
		t.Error("a push on its own must be blocked, not ask")
	}
	asks := len(asked)
	run("s1", "sudo ls", chat)
	if len(asked) != asks {
		t.Error("a blocked command must stay blocked, not ask")
	}
}

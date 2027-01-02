package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kairo/internal/agent"
	"kairo/internal/app"
	"kairo/internal/approval"
	"kairo/internal/chat"
	"kairo/internal/llm"
	"kairo/internal/store"
)

const maxMessage = 100 << 10

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func sessionJSON(a *app.App, s store.Session) map[string]any {
	return map[string]any{"id": s.ID, "title": s.Title, "engine": s.Engine, "updated": s.UpdatedAt, "running": a.Agent.Running(s.ID), "pinned": s.Pinned, "suggestion": s.Suggested}
}

// addSessionRoutes is what the desktop and phone apps use.
func addSessionRoutes(ctx context.Context, a *app.App, mux *http.ServeMux) {
	session := func(w http.ResponseWriter, r *http.Request) (store.Session, bool) {
		s, err := a.Store.Session(r.PathValue("id"))
		if err != nil {
			http.Error(w, "no such session", http.StatusNotFound)
		}
		return s, err == nil
	}
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		list, err := a.Store.Sessions()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sessions := []any{}
		for _, s := range list {
			sessions = append(sessions, sessionJSON(a, s))
		}
		approvals := []any{}
		for _, q := range a.Approvals.Waiting() {
			approvals = append(approvals, map[string]any{"id": q.ID, "session": q.Session, "about": q.About, "question": q.Question, "reason": q.Reason, "always": q.Always})
		}
		owner := a.Config.Owner
		if owner == "Your Name" { // the default config
			owner = ""
		}
		out := map[string]any{"name": a.Config.Name, "owner": owner, "sessions": sessions, "approvals": approvals,
			"telegram": a.Notifier.TelegramOn()}
		if until := a.Agent.ClaudeLimitedUntil(); time.Now().Before(until) {
			out["claude_limited_until"] = until
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		s, err := a.Store.OpenSession(store.NewSessionID(), "")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, sessionJSON(a, s))
	})
	mux.HandleFunc("PATCH /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		s, ok := session(w, r)
		var in struct {
			Title  string `json:"title"`
			Engine string `json:"engine"`
			Pinned *bool  `json:"pinned"`
		}
		if !ok || !readJSON(w, r, &in) {
			return
		}
		switch in.Engine {
		case "":
		case "auto", llm.Claude, llm.Codex:
			a.Store.SetSessionEngine(s.ID, in.Engine)
		default:
			http.Error(w, "engine must be auto, claude or codex", http.StatusBadRequest)
			return
		}
		if title := strings.TrimSpace(in.Title); title != "" {
			a.Store.SetSessionTitle(s.ID, title)
		}
		if in.Pinned != nil {
			a.Store.PinSession(s.ID, *in.Pinned)
		}
		a.Events.Publish(chat.Event{Kind: "status", Session: s.ID}) // the other devices show it too
		s, _ = a.Store.Session(s.ID)
		writeJSON(w, sessionJSON(a, s))
	})
	mux.HandleFunc("GET /api/sessions/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		s, ok := session(w, r)
		if !ok {
			return
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		list, err := a.Store.MessagesAfter(s.ID, after, 500)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		out := []any{}
		ratings, files := a.Store.Ratings(s.ID), a.Store.SessionFiles(s.ID)
		for _, m := range list {
			one := map[string]any{"id": m.ID, "role": m.Role, "text": m.Text, "at": m.At, "reason": m.Reason, "rating": ratings[m.ID]}
			attached := []any{}
			for _, f := range files[m.ID] {
				attached = append(attached, fileJSON(f, r))
			}
			one["files"] = attached
			out = append(out, one)
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/sessions/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		s, ok := session(w, r)
		var in struct {
			Text  string  `json:"text"`
			Files []int64 `json:"files"`
		}
		if !ok || !readJSON(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.Text) == "" && len(in.Files) == 0 {
			http.Error(w, "empty message", http.StatusBadRequest)
			return
		}
		phone := fromPhone(r)
		go func() {
			reply := a.Agent.Handle(ctx, agent.Input{Text: in.Text, Origin: "app", Session: s.ID, Files: in.Files})
			if now, err := a.Store.Session(s.ID); phone && reply != "" && err == nil {
				a.Alert(s.ID, now.Title, reply)
			}
		}()
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("POST /api/sessions/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		if s, ok := session(w, r); ok {
			a.Agent.Stop(s.ID)
		}
	})
	mux.HandleFunc("GET /api/alerts", streamAlerts(ctx, a))
	mux.HandleFunc("POST /api/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Answer string `json:"answer"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Answer != approval.Always && in.Answer != approval.Yes && in.Answer != approval.No && in.Answer != approval.Later {
			http.Error(w, "answer must be yes, no, later or always", http.StatusBadRequest)
			return
		}
		if !a.Approvals.Resolve(r.PathValue("id"), in.Answer) {
			http.Error(w, "that question is no longer waiting", http.StatusGone)
		}
	})
}

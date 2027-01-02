package daemon

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"kairo/internal/app"
	"kairo/internal/chat"
)

// addLearnedRoutes takes feedback on replies and shows what Kairo learned.
func addLearnedRoutes(ctx context.Context, a *app.App, mux *http.ServeMux) {
	number := func(r *http.Request) int64 {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return id
	}
	mux.HandleFunc("POST /api/messages/{id}/feedback", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Rating int
			Reason string
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Rating < -1 || in.Rating > 1 || in.Rating < 0 && strings.TrimSpace(in.Reason) == "" {
			http.Error(w, "say what was wrong", http.StatusBadRequest)
			return
		}
		learned, err := a.Memory.Rate(ctx, number(r), in.Rating, in.Reason)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		a.Events.Publish(chat.Event{Kind: "learned"})
		writeJSON(w, map[string]string{"learned": learned})
	})
	mux.HandleFunc("GET /api/memories", func(w http.ResponseWriter, r *http.Request) {
		out := []any{}
		list, err := a.Store.Memories(500)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for _, m := range list {
			out = append(out, map[string]any{"id": m.ID, "kind": m.Kind, "text": m.Text})
		}
		for _, p := range a.Agent.Allowed() {
			out = append(out, map[string]any{"kind": "allowed", "text": p})
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /api/disallow", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Program string }
		if !readJSON(w, r, &in) {
			return
		}
		a.Agent.Disallow(in.Program)
		a.Events.Publish(chat.Event{Kind: "learned"})
	})
	mux.HandleFunc("PATCH /api/memories/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		if !readJSON(w, r, &in) {
			return
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			http.Error(w, "it cannot be empty", http.StatusBadRequest)
			return
		}
		if err := a.Store.SetMemory(number(r), text); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		a.Events.Publish(chat.Event{Kind: "learned"})
	})
	mux.HandleFunc("DELETE /api/memories/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Store.DeleteMemory(number(r)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		a.Events.Publish(chat.Event{Kind: "learned"})
	})
}

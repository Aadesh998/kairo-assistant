package daemon

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"kairo/internal/app"
	"kairo/internal/chat"
	"kairo/internal/report"
	"kairo/internal/store"
	"kairo/internal/tools"
)

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func taskJSON(t store.Task) map[string]any {
	out := map[string]any{"id": t.ID, "title": t.Title, "done": t.Status == "done", "mail": t.Source == "mail"}
	if !t.DueAt.IsZero() {
		out["due"] = t.DueAt
	}
	return out
}

// addTodayRoutes serves the Today page: meetings, tasks, mail, health, report.
func addTodayRoutes(ctx context.Context, a *app.App, mux *http.ServeMux) {
	changed := func(w http.ResponseWriter, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		a.Events.Publish(chat.Event{Kind: "today"})
	}
	number := func(r *http.Request) int64 {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return id
	}
	mux.HandleFunc("GET /api/today", func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		day := startOfDay(now)
		events, meetings := []map[string]any{}, []store.Event{}
		if a.Config.Calendar.Enabled {
			meetings, _ = a.Store.EventsBetween(day, day.AddDate(0, 0, 1))
		}
		for _, e := range meetings {
			events = append(events, map[string]any{"title": e.Title, "start": e.Start, "end": e.End, "all_day": e.AllDay, "link": e.Link, "location": e.Location})
		}
		open, err := a.Store.OpenTasks()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		done, _ := a.Store.TasksDoneOn(day)
		tasks := []map[string]any{}
		for _, t := range append(open, done...) {
			tasks = append(tasks, taskJSON(t))
		}
		mails := []map[string]any{}
		recent, _ := a.Store.RecentMails(30)
		for _, m := range recent {
			if m.At.After(now.AddDate(0, 0, -3)) {
				mails = append(mails, map[string]any{"from": m.From, "subject": m.Subject, "summary": m.Summary, "importance": m.Importance, "action": m.NeedsAction, "at": m.At})
			}
		}
		habits, _ := a.Store.Habits(now)
		writeJSON(w, map[string]any{"events": events, "calendar_on": a.Config.Calendar.Enabled, "tasks": tasks,
			"mails": mails, "mail_on": a.Config.Mail.Enabled, "habits": habits})
	})

	mux.HandleFunc("POST /api/tasks", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Title, Due string }
		if !readJSON(w, r, &in) {
			return
		}
		due, err := tools.ParseDue(in.Due)
		if err == nil && in.Title == "" {
			err = fmt.Errorf("a task needs a title")
		}
		if err == nil {
			_, err = a.Store.AddTask(in.Title, due)
		}
		changed(w, err)
	})
	mux.HandleFunc("PATCH /api/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Done bool }
		if !readJSON(w, r, &in) {
			return
		}
		if in.Done {
			changed(w, a.Store.CompleteTask(number(r)))
		} else {
			changed(w, a.Store.ReopenTask(number(r)))
		}
	})

	mux.HandleFunc("POST /api/habits", func(w http.ResponseWriter, r *http.Request) {
		var h store.Habit
		if readJSON(w, r, &h) {
			changed(w, a.Store.SaveHabit(h))
		}
	})
	mux.HandleFunc("POST /api/habits/starter", func(w http.ResponseWriter, r *http.Request) {
		if have, err := a.Store.Habits(time.Now()); err != nil || len(have) > 0 {
			changed(w, err) // a second tap must not add everything twice
			return
		}
		for _, h := range store.StarterHabits {
			h.On = true
			if err := a.Store.SaveHabit(h); err != nil {
				changed(w, err)
				return
			}
		}
		changed(w, nil)
	})
	mux.HandleFunc("DELETE /api/habits/{id}", func(w http.ResponseWriter, r *http.Request) {
		changed(w, a.Store.RemoveHabit(number(r)))
	})
	mux.HandleFunc("POST /api/habits/{id}/done", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Time string
			Done bool
		}
		if readJSON(w, r, &in) {
			changed(w, a.Store.TickHabit(number(r), time.Now(), in.Time, in.Done))
		}
	})

	day := func(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
		d, err := time.ParseInLocation("2006-01-02", r.PathValue("day"), time.Local)
		if err != nil {
			http.Error(w, "the day must be YYYY-MM-DD", http.StatusBadRequest)
		}
		return d, err == nil
	}
	mux.HandleFunc("GET /api/report/{day}", func(w http.ResponseWriter, r *http.Request) {
		if d, ok := day(w, r); ok {
			writeJSON(w, map[string]string{"text": a.Store.Report(d)})
		}
	})
	mux.HandleFunc("PUT /api/report/{day}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		if d, ok := day(w, r); ok && readJSON(w, r, &in) {
			changed(w, a.Store.SaveReport(d, in.Text))
		}
	})
	mux.HandleFunc("POST /api/report/{day}/draft", func(w http.ResponseWriter, r *http.Request) {
		d, ok := day(w, r)
		if !ok {
			return
		}
		text, err := report.Draft(ctx, a.Store, a.Persona, a.LLM, d)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		a.Events.Publish(chat.Event{Kind: "today"})
		writeJSON(w, map[string]string{"text": text})
	})
}

type reminder struct {
	Key   string `json:"key"`
	At    int64  `json:"at"`   // unix milliseconds
	Kind  string `json:"kind"` // health, task or meeting
	Title string `json:"title"`
	Text  string `json:"text"`
}

// reminders lists what the phone should ring for by itself in the next two
// days, so it works while this computer is off. A finished one drops out,
// which also takes its notification away.
func reminders(a *app.App, now time.Time) []reminder {
	list := []reminder{}
	add := func(key string, at time.Time, keep time.Duration, kind, title, text string) {
		if at.After(now.Add(-keep)) && at.Before(now.Add(48*time.Hour)) {
			list = append(list, reminder{fmt.Sprintf("%s %d", key, at.Unix()), at.UnixMilli(), kind, title, text})
		}
	}
	for offset := range 3 {
		day := startOfDay(now).AddDate(0, 0, offset)
		habits, _ := a.Store.Habits(day)
		for _, h := range habits {
			for _, clock := range h.Times {
				if t, err := time.Parse("15:04", clock); err == nil && h.On && !slices.Contains(h.Done, clock) {
					at := time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), 0, 0, day.Location())
					add(fmt.Sprintf("habit %d", h.ID), at, 2*time.Hour, "health", h.Title, h.Note)
				}
			}
		}
	}
	tasks, _ := a.Store.OpenTasks()
	for _, t := range tasks {
		if t.DueAt.IsZero() {
			continue
		}
		if early := t.DueAt.Add(-store.MailTaskNotice); t.Source == "mail" && now.Before(t.DueAt) {
			add(fmt.Sprintf("early %d", t.ID), early, store.MailTaskNotice, "task", "Due at "+t.DueAt.Format("15:04")+": "+t.Title, "From your mail")
		}
		add(fmt.Sprintf("task %d", t.ID), t.DueAt, 24*time.Hour, "task", t.Title, "Due now")
	}
	if cfg := a.Config.Calendar; cfg.Enabled {
		events, _ := a.Store.EventsBetween(now, now.Add(48*time.Hour))
		for _, e := range events {
			if !e.AllDay {
				lead := time.Duration(cfg.RemindMinutes) * time.Minute
				add("event "+e.ID, e.Start.Add(-lead), lead, "meeting", e.Title, "Starts at "+e.Start.Format("15:04"))
			}
		}
	}
	return list
}

package scheduler

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strings"
	"time"

	"kairo/internal/agent"
	"kairo/internal/app"
	"kairo/internal/channels"
	"kairo/internal/chat"
	"kairo/internal/persona"
	"kairo/internal/report"
)

type Scheduler struct {
	app *app.App
}

func Run(ctx context.Context, a *app.App) {
	s := &Scheduler{app: a}
	s.recoverJobs(ctx)
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		s.check(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// online reports whether the internet works; it often takes a while after waking.
var online = func() bool {
	conn, err := net.DialTimeout("tcp", "api.anthropic.com:443", 3*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// claim takes a run that is due, once, and only when it can work: without
// internet it stays due and is tried again.
func (s *Scheduler) claim(key string) bool {
	return !s.app.Store.RoutineDone(key) && online() && !s.app.Store.RoutineRan(key)
}

func RunRoutine(ctx context.Context, a *app.App, r persona.Routine) {
	(&Scheduler{app: a}).runRoutine(ctx, r, 0)
}

func (s *Scheduler) check(ctx context.Context, now time.Time) {
	routines := s.app.Persona.Routine
	if at := s.app.Config.Report.At; at != "" {
		routines = append(slices.Clone(routines), persona.Routine{At: at, Days: s.app.Config.Report.Days, Do: "daily_report"})
	}
	for _, r := range routines {
		if late, due := r.Due(now); due && s.claim(r.Key(now)) {
			go s.runRoutine(ctx, r, late)
		}
	}
	if key := "files#" + now.Format("2006-01-02"); !s.app.Store.RoutineDone(key) && !s.app.Store.RoutineRan(key) {
		go s.app.CleanFiles(now)
	}
	s.reminders(ctx, now)
	s.habits(ctx, now)
	s.jobs(ctx, now)
	s.calendar(ctx, now)
	if at := s.app.Config.Memory.CompactAt; at != "" && now.Format("15:04") >= at && s.claim("compact#"+now.Format("2006-01-02")) {
		go func() {
			if err := s.app.Memory.Compact(ctx); err != nil {
				s.app.Store.Log("error", "memory compact: "+err.Error())
			}
		}()
	}
}

func (s *Scheduler) runRoutine(ctx context.Context, r persona.Routine, late time.Duration) {
	label, note := r.At+" "+r.Label(), ""
	if late >= 10*time.Minute {
		label += " (late, " + strings.TrimSuffix(late.Round(time.Minute).String(), "0s") + ")"
		note = " This was due at " + r.At + " but the computer was off or asleep then. Fit the greeting and content to the current time, and leave out what is already over."
	}
	s.app.Store.Log("routine", label)
	switch r.Do {
	case "join_meeting":
		s.meeting(ctx, r)
	case "greet_and_brief":
		s.autonomous(ctx, r, s.app.Persona.Greeting+" Greet me and give me a short spoken brief for today: my calendar meetings, important mail and open tasks."+note)
	case "evening_summary":
		s.autonomous(ctx, r, "Give me a short evening summary: check recent_activity for what you did today and list what is still pending."+note)
	case "daily_report":
		s.report(ctx)
	default:
		if r.Prompt != "" {
			s.autonomous(ctx, r, r.Prompt+note)
		}
	}
}

func (s *Scheduler) autonomous(ctx context.Context, r persona.Routine, prompt string) {
	reply := s.app.Agent.Handle(ctx, agent.Input{
		Text:       prompt,
		Origin:     "routine",
		Reason:     fmt.Sprintf("your routine at %s (%s)", r.At, r.Label()),
		Autonomous: true,
	})
	s.app.Announce(reply)
}

func (s *Scheduler) report(ctx context.Context) {
	a, now := s.app, time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if a.Store.Report(day) != "" {
		return // the owner already wrote or edited today's
	}
	if _, err := report.Draft(ctx, a.Store, a.Persona, a.LLM, day); err != nil {
		a.Store.Log("error", "daily report: "+err.Error())
		return
	}
	a.Events.Publish(chat.Event{Kind: "today"})
	a.Notifier.Send(ctx, channels.Update{Text: "📝 Your daily report is drafted\nCheck it in Today before you share it.", Page: "today"})
}

// habits reminds of health habits. One that is over 15 minutes old is skipped,
// so a computer that wakes up does not send the whole day at once.
func (s *Scheduler) habits(ctx context.Context, now time.Time) {
	list, err := s.app.Store.Habits(now)
	if err != nil {
		return
	}
	for _, h := range list {
		for _, clock := range h.Times {
			at, err := time.Parse("15:04", clock)
			late := time.Duration(now.Hour()*60+now.Minute()-at.Hour()*60-at.Minute()) * time.Minute
			if err != nil || !h.On || late < 0 || late >= 15*time.Minute || slices.Contains(h.Done, clock) ||
				s.app.Store.RoutineRan(fmt.Sprintf("habit#%d#%s#%s", h.ID, now.Format("2006-01-02"), clock)) {
				continue
			}
			go exec.Command("notify-send", "-a", "Kairo", h.Title, h.Note).Run()
			if !s.app.PhoneRings() {
				s.app.Notifier.Send(ctx, channels.Update{
					Text:    h.Title + "\n" + h.Note,
					Page:    "today",
					Buttons: []channels.Button{{Label: "✅ Done", Data: fmt.Sprintf("/habit %d %s", h.ID, clock)}},
				})
			}
		}
	}
}

func (s *Scheduler) reminders(ctx context.Context, now time.Time) {
	soon, _ := s.app.Store.SoonTasks(now)
	for _, t := range soon {
		s.app.Store.MarkWarned(t.ID)
		s.app.Notifier.Send(ctx, channels.Update{
			Text:    fmt.Sprintf("⏳ Due at %s: %s", t.DueAt.Format("15:04"), t.Title),
			Buttons: []channels.Button{{Label: "✅ Done", Data: fmt.Sprintf("/done %d", t.ID)}},
			Urgent:  true, Rings: true, Page: "today",
		})
	}
	due, err := s.app.Store.DueTasks(now)
	if err != nil {
		return
	}
	for _, t := range due {
		s.app.Store.MarkReminded(t.ID)
		s.app.Store.Log("reminder", t.Title)
		s.app.Notifier.Send(ctx, channels.Update{
			Text: fmt.Sprintf("⏰ Reminder: %s", t.Title),
			Buttons: []channels.Button{
				{Label: "✅ Done", Data: fmt.Sprintf("/done %d", t.ID)},
				{Label: "⏰ 10 min", Data: fmt.Sprintf("/snooze %d 10", t.ID)},
			},
			Urgent: true, Rings: true, Page: "today",
		})
		s.app.Announce("Reminder: " + t.Title)
	}
}

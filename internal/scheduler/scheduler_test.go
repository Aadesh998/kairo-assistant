package scheduler

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kairo/internal/app"
	"kairo/internal/persona"
	"kairo/internal/store"
)

func TestMissedJobs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KAIRO_HOME", home)
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("notify: {quiet_from: \"\", quiet_to: \"\"}\n"), 0o600)
	t.Setenv("PATH", t.TempDir()) // no claude or codex: only the scheduling matters here
	a, err := app.Build(false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store.Close()
	up := true
	real := online
	online = func() bool { return up }
	defer func() { online = real }()

	brief := persona.Routine{At: "09:30", Do: "greet_and_brief", Days: []string{"mon", "tue", "wed", "thu", "fri"}}
	evening := persona.Routine{At: "18:30", Do: "evening_summary"}
	a.Persona.Routine = []persona.Routine{brief, evening}
	a.Config.Memory.CompactAt = ""
	a.Config.Report.At = ""
	s := &Scheduler{app: a}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	at := func(day int, clock string) time.Time {
		c, _ := time.Parse("15:04", clock)
		return time.Date(2027, 1, day, c.Hour(), c.Minute(), 5, 0, time.Local) // 4 Jan 2027 is a Monday
	}
	// runs lists the routines that started so far.
	runs := func() []string {
		time.Sleep(50 * time.Millisecond)
		var out []string
		list, _ := a.Store.Activity(time.Now().Add(-time.Hour), 0, 200)
		for _, e := range list {
			if e.Kind == "routine" && !strings.HasPrefix(e.Text, ">") {
				out = append(out, e.Text)
			}
		}
		return out
	}
	step := func(what string, now time.Time, want int) {
		t.Helper()
		s.check(ctx, now)
		if got := runs(); len(got) != want {
			t.Fatalf("%s: runs = %q, want %d", what, got, want)
		}
	}
	step("too early", at(4, "09:29"), 0)
	step("on time", at(4, "09:30"), 1)
	step("only once", at(4, "09:31"), 1)
	up = false
	step("just woke, no internet yet", at(5, "11:00"), 1)
	up = true
	step("late", at(5, "11:01"), 2)
	a.Persona.Routine = []persona.Routine{evening, brief}
	step("reordered list", at(5, "11:02"), 2)
	step("too late", at(6, "13:31"), 2)
	step("weekend", at(9, "10:00"), 2)
	if all := strings.Join(runs(), "\n"); !strings.Contains(all, "09:30 greet_and_brief (late, 1h31m)") {
		t.Errorf("runs = %q", all)
	}

	a.Store.AddScheduled(at(4, "10:00"), "join", "Stand-up", "https://meet.google.com/x", "")
	s.jobs(ctx, at(5, "09:00"))
	if left, _ := a.Store.PendingScheduled(); len(left) != 0 {
		t.Error("an old meeting must not stay waiting")
	}
	list, _ := a.Store.AlertsAfter(0)
	if len(list) == 0 || !strings.Contains(list[len(list)-1].Text, "Missed Stand-up at 10:00, 4 Jan") {
		t.Errorf("alerts = %+v", list)
	}
}

func TestMeetingRoutineIsNotJoinedLate(t *testing.T) {
	r := persona.Routine{At: "10:00", Do: "join_meeting", AskMinutesBefore: 2}
	for clock, want := range map[string]bool{"09:57": false, "09:58": true, "10:04": true, "10:05": false, "11:00": false} {
		c, _ := time.Parse("15:04", clock)
		if _, due := r.Due(c); due != want {
			t.Errorf("due at %s = %v", clock, due)
		}
	}
}

func TestHabitsRingOnceAndNotLate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KAIRO_HOME", home)
	t.Setenv("PATH", t.TempDir())
	os.WriteFile(filepath.Join(home, "config.yaml"), []byte("notify: {quiet_from: \"\", quiet_to: \"\"}\n"), 0o600)
	a, err := app.Build(false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Store.Close()
	a.Store.SaveHabit(store.Habit{Title: "Water", Note: "One glass", Times: []string{"08:00", "11:00", "15:00"}, On: true})
	s := &Scheduler{app: a}
	for _, minute := range []int{59, 60, 61, 80} { // 10:59, 11:00, 11:01, 11:20
		s.habits(context.Background(), time.Date(2027, 1, 4, 10, minute, 0, 0, time.Local))
	}
	s.habits(context.Background(), time.Date(2027, 1, 4, 15, 20, 0, 0, time.Local)) // woke too late
	list, _ := a.Store.AlertsAfter(0)
	if len(list) != 1 || list[0].Text != "Water\nOne glass" || list[0].Session != "today" {
		t.Errorf("alerts = %+v", list)
	}
}

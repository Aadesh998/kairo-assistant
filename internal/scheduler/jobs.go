package scheduler

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"time"

	"kairo/internal/agent"
	"kairo/internal/channels"
	"kairo/internal/chat"
	"kairo/internal/store"
	"kairo/internal/tools"
)

// maxJoinLate stops a computer that wakes up later from opening an old meeting.
const maxJoinLate = 30 * time.Minute

func (s *Scheduler) jobs(ctx context.Context, now time.Time) {
	due, err := s.app.Store.DueScheduled(now)
	if err != nil || len(due) == 0 || !online() {
		return
	}
	for _, j := range due {
		if j.Kind == "join" && now.Sub(j.RunAt) > maxJoinLate {
			s.app.Store.SetScheduledStatus(j.ID, "missed")
			s.app.Notifier.Send(ctx, channels.Update{Text: fmt.Sprintf("⏭ Missed %s at %s: the computer was off or asleep.", cmp.Or(j.Title, "a meeting"), j.RunAt.Format("15:04, 2 Jan"))})
			continue
		}
		s.app.Store.SetScheduledStatus(j.ID, "running")
		go s.runJob(ctx, j)
	}
}

func (s *Scheduler) runJob(parent context.Context, j store.Scheduled) {
	a := s.app
	ctx, cancel := context.WithCancel(parent)
	defer a.Track(cancel)()
	switch j.Kind {
	case "join":
		title := j.Title
		if title == "" {
			title = "the meeting"
		}
		joined, err := tools.JoinMeeting(ctx, a.Config.Browser, j.Payload)
		if err != nil {
			if ctx.Err() != nil {
				a.Store.SetScheduledStatus(j.ID, "cancelled")
				a.Store.Log("meeting", "join of "+title+" stopped by you")
				return
			}
			a.Store.SetScheduledStatus(j.ID, "failed")
			a.Store.Log("error", "scheduled join: "+err.Error())
			a.Notifier.Send(ctx, channels.Update{Text: fmt.Sprintf("❌ Could not join %s: %s\n%s", title, err, j.Payload), Urgent: true})
			exec.Command("notify-send", "-u", "critical", "-a", "Kairo", "❌ Could not join "+title, j.Payload).Run()
			a.Announce("I could not join " + title + ".")
			return
		}
		a.Store.SetScheduledStatus(j.ID, "done")
		message := fmt.Sprintf("✅ Joined %s (mic and camera off), waiting for you", title)
		if !joined {
			message = fmt.Sprintf("📅 %s is open in your browser with mic and camera off. Click Join now.", title)
		}
		a.Store.Log("meeting", message)
		a.Notifier.Send(ctx, channels.Update{Text: message, Urgent: !joined})
		exec.Command("notify-send", "-u", "critical", "-a", "Kairo", message).Run()
		a.Announce(message)
	case "instruction":
		job := tools.NewJob(j.ID, j.Every, j.Allowed)
		a.Agent.Handle(ctx, agent.Input{
			Job:        job,
			Text:       j.Payload,
			Origin:     "schedule",
			Session:    j.Session, // where it was asked, or the schedule's own chat
			Reason:     "you scheduled this for " + j.RunAt.Format("15:04"),
			Autonomous: true,
		})
		if parent.Err() != nil {
			return // Kairo itself ends; recoverJobs looks at it after the start
		}
		switch state, problem := job.Outcome(); state {
		case tools.JobAgain:
			wait, next := backoff(j.Every, j.Pause, rand.Float64())
			a.Store.RepeatScheduled(j.ID, time.Now().Add(wait), next, job.Allowed())
		case tools.JobFailed:
			if a.Store.EndScheduled(j.ID, state, problem) {
				s.jobFailed(parent, j, problem)
			}
		default:
			a.Store.EndScheduled(j.ID, state, "")
		}
		a.Events.Publish(chat.Event{Kind: "activity"})
	}
}

// maxPause is the longest pause of a job, unless the owner asked for a longer one.
const maxPause = time.Hour

// backoff returns how long to wait now, and the doubled pause for the time
// after. The wait moves by up to 10% (random is 0 to 1), so jobs that started
// together do not all check at the same moment.
func backoff(every, pause time.Duration, random float64) (wait, next time.Duration) {
	return time.Duration(float64(pause) * (0.9 + 0.2*random)), min(2*pause, max(every, maxPause))
}

func (s *Scheduler) jobFailed(ctx context.Context, j store.Scheduled, problem string) {
	title := cmp.Or(j.Title, "a scheduled job")
	s.app.Store.Log("error", fmt.Sprintf("job #%d (%s) failed: %s", j.ID, title, problem))
	s.app.Notifier.Send(ctx, channels.Update{
		Text:   fmt.Sprintf("❌ Job stopped: %s\n%s\nIt will not run again. Open the chat to review it.", title, problem),
		Urgent: true, Page: cmp.Or(j.Session, "schedule"),
	})
	exec.Command("notify-send", "-u", "critical", "-a", "Kairo", "❌ Job stopped: "+title, problem).Run()
}

// recoverJobs looks after jobs that were at work when Kairo ended. A repeating
// one goes on. One that runs once may be half done, so it is not started again.
func (s *Scheduler) recoverJobs(ctx context.Context) {
	list, _ := s.app.Store.InterruptedScheduled()
	for _, j := range list {
		if j.Every > 0 {
			s.app.Store.RepeatScheduled(j.ID, time.Now(), j.Pause, j.Allowed)
			continue
		}
		problem := "Kairo or the computer stopped while it was running, so it may be half done."
		if s.app.Store.EndScheduled(j.ID, "failed", problem) && time.Since(j.RunAt) < 24*time.Hour {
			s.jobFailed(ctx, j, problem)
		}
	}
}

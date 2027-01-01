package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"kairo/internal/store"
)

func scheduleTools(s *store.Store, stopJobs func() int) []Tool {
	return []Tool{
		finishJob,
		{
			Name:        "stop_running",
			Description: "Immediately stop a meeting join or scheduled job that is running right now, for example when the owner says 'don't join'.",
			Params:      map[string]any{},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				if stopJobs == nil {
					return Result{Text: "nothing running"}, nil
				}
				return Result{Text: fmt.Sprintf("stopped %d running job(s)", stopJobs())}, nil
			},
		},
		{
			Name:        "schedule_join",
			Description: "Join a meeting automatically at a later time, with mic and camera off, and wait there for the owner. The owner approves now, so at that time Kairo joins without asking again.",
			Params: map[string]any{
				"url":   prop("string", "Meeting URL"),
				"at":    prop("string", "When to join: 'HH:MM', 'YYYY-MM-DD HH:MM' or a duration like '30m'"),
				"title": prop("string", "Meeting name"),
			},
			Required: []string{"url", "at"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				at, err := ParseDue(str(in, "at"))
				if err != nil {
					return Result{}, err
				}
				id, err := s.AddScheduled(at, "join", str(in, "title"), str(in, "url"), SessionOf(ctx), 0)
				return Result{Text: fmt.Sprintf("job #%d: will join %s at %s", id, str(in, "url"), at.Format("Mon 15:04"))}, err
			},
		},
		{
			Name:        "schedule_instruction",
			Description: "Do something at a later time: the instruction is given to Kairo at that time and run like a normal request in this same chat. Use this instead of shell timers or sleep. To watch something until it is finished, or to do something regularly, set repeat: Kairo then runs it again by itself until it is finished, so never schedule the next check yourself.",
			Params: map[string]any{
				"at":          prop("string", "When: 'HH:MM', 'YYYY-MM-DD HH:MM' or a duration like '30m'"),
				"instruction": prop("string", "What Kairo should do at that time"),
				"title":       prop("string", "Name of the job for the owner's list, 2 to 6 plain words, for example 'Watch the training build'"),
				"repeat":      prop("string", "Run it again until it is finished. This is the first pause, for example '10m'; it doubles after each unfinished run, up to 1h (or this pause if longer). At least 2m. Leave it out to run once"),
			},
			Required: []string{"at", "instruction", "title"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				at, err := ParseDue(str(in, "at"))
				if err != nil {
					return Result{}, err
				}
				var every time.Duration
				text := ""
				if repeat := str(in, "repeat"); repeat != "" {
					if every, err = time.ParseDuration(repeat); err != nil || every < 2*time.Minute {
						return Result{}, errors.New("repeat must be a duration of at least 2m, for example 10m or 1h")
					}
					text = ", then again after about " + Every(every) + " and with growing pauses, until it is finished"
				}
				id, err := s.AddScheduled(at, "instruction", cmp.Or(firstLine(str(in, "title")), firstLine(str(in, "instruction"))), str(in, "instruction"), SessionOf(ctx), every)
				return Result{Text: fmt.Sprintf("job #%d scheduled for %s%s", id, at.Format("Mon 15:04"), text)}, err
			},
		},
		{
			Name:        "list_scheduled",
			Description: "List pending scheduled jobs (meeting joins and later instructions).",
			Params:      map[string]any{},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				list, err := s.PendingScheduled()
				if err != nil {
					return Result{}, err
				}
				return Result{Text: FormatScheduled(list)}, nil
			},
		},
		{
			Name:        "cancel_scheduled",
			Description: "Cancel a pending scheduled job by id.",
			Params:      map[string]any{"id": prop("integer", "Job id")},
			Required:    []string{"id"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				if j := jobOf(ctx); j != nil && j.ID == num(in, "id") {
					return Result{}, errors.New("this is the job you are running; end it with finish_job")
				}
				return Result{Text: "cancelled"}, s.CancelScheduled(num(in, "id"))
			},
		},
	}
}

func FormatScheduled(list []store.Scheduled) string {
	if len(list) == 0 {
		return "nothing scheduled"
	}
	var lines []string
	for _, j := range list {
		line := fmt.Sprintf("#%d %s %s %s", j.ID, j.RunAt.Format("Mon 02 Jan 15:04"), j.Kind, j.Title)
		if j.Every > 0 {
			line += ", repeats until finished"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// Every writes a pause in words, for example "1 h 30 min".
func Every(d time.Duration) string {
	var parts []string
	if h := int(d.Hours()); h > 0 {
		parts = append(parts, fmt.Sprintf("%d h", h))
	}
	if m := int(d.Round(time.Minute).Minutes()) % 60; m > 0 {
		parts = append(parts, fmt.Sprintf("%d min", m))
	}
	return strings.Join(parts, " ")
}

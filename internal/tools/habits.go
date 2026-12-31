package tools

import (
	"context"
	"fmt"
	"strings"
	"time"

	"kairo/internal/store"
)

func habitTools(s *store.Store) []Tool {
	return []Tool{
		{
			Name:        "list_habits",
			Description: "List the owner's daily health reminders (water, meals, skin care, exercise, sleep) and what is done today.",
			Params:      map[string]any{},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				list, err := s.Habits(time.Now())
				if err != nil {
					return Result{}, err
				}
				lines := []string{}
				for _, h := range list {
					state := ""
					if !h.On {
						state = " (off)"
					}
					lines = append(lines, fmt.Sprintf("#%d %s%s at %s; done today: %s. %s", h.ID, h.Title, state, strings.Join(h.Times, ","), strings.Join(h.Done, ","), h.Note))
				}
				if len(lines) == 0 {
					return Result{Text: "no health reminders yet"}, nil
				}
				return Result{Text: strings.Join(lines, "\n")}, nil
			},
		},
		{
			Name:        "save_habit",
			Description: "Add a daily health reminder, or change one by id. General wellbeing only: for symptoms, medicine or a skin condition tell the owner to ask a doctor.",
			Params: map[string]any{
				"id":    prop("integer", "Reminder id to change; leave out to add one"),
				"title": prop("string", "Short title, like 'Drink water'"),
				"note":  prop("string", "One short practical sentence"),
				"times": prop("string", "Daily times as HH:MM, comma separated"),
				"off":   prop("boolean", "True to pause it"),
			},
			Required: []string{"title", "note", "times"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				off, _ := in["off"].(bool)
				return Result{Text: "saved"}, s.SaveHabit(store.Habit{ID: num(in, "id"), Title: str(in, "title"), Note: str(in, "note"), Times: strings.Split(str(in, "times"), ","), On: !off})
			},
		},
	}
}

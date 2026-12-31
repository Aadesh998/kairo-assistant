package store

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Habit is a daily health reminder at one or more times.
type Habit struct {
	ID    int64    `json:"id"`
	Title string   `json:"title"`
	Note  string   `json:"note"`
	Times []string `json:"times"`
	On    bool     `json:"on"`
	Done  []string `json:"done"` // the times ticked off on the day asked for
}

const dayFormat = "2006-01-02"

func (h *Habit) check() error {
	h.Title = strings.TrimSpace(h.Title)
	if h.Title == "" {
		return fmt.Errorf("a reminder needs a title")
	}
	var times []string
	for _, text := range h.Times {
		t, err := time.Parse("15:04", strings.TrimSpace(text))
		if err != nil {
			return fmt.Errorf("cannot read the time %q, use HH:MM", text)
		}
		times = append(times, t.Format("15:04"))
	}
	if len(times) == 0 {
		return fmt.Errorf("a reminder needs at least one time")
	}
	slices.Sort(times)
	h.Times = slices.Compact(times)
	return nil
}

// SaveHabit adds a habit, or changes it when it has an ID.
func (s *Store) SaveHabit(h Habit) error {
	if err := h.check(); err != nil {
		return err
	}
	times := strings.Join(h.Times, ",")
	if h.ID == 0 {
		_, err := s.db.Exec(`INSERT INTO habits (title, note, times, enabled) VALUES (?, ?, ?, ?)`, h.Title, h.Note, times, h.On)
		return err
	}
	res, err := s.db.Exec(`UPDATE habits SET title = ?, note = ?, times = ?, enabled = ? WHERE id = ?`, h.Title, h.Note, times, h.On, h.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("no reminder %d", h.ID)
	}
	return nil
}

func (s *Store) RemoveHabit(id int64) error {
	_, err := s.db.Exec(`DELETE FROM habits WHERE id = ?`, id)
	return err
}

// Habits lists all habits by their first time, with what was done on day.
func (s *Store) Habits(day time.Time) ([]Habit, error) {
	rows, err := s.db.Query(`SELECT id, title, note, times, enabled,
		coalesce((SELECT group_concat(time) FROM habit_done WHERE habit = id AND day = ?), '') FROM habits ORDER BY times, id`, day.Format(dayFormat))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Habit{}
	for rows.Next() {
		var h Habit
		var times, done string
		if err := rows.Scan(&h.ID, &h.Title, &h.Note, &times, &h.On, &done); err != nil {
			return nil, err
		}
		h.Times = strings.Split(times, ",")
		h.Done = strings.FieldsFunc(done, func(r rune) bool { return r == ',' })
		list = append(list, h)
	}
	return list, rows.Err()
}

func (s *Store) TickHabit(id int64, day time.Time, at string, done bool) error {
	query := `DELETE FROM habit_done WHERE habit = ? AND day = ? AND time = ?`
	if done {
		query = `INSERT OR IGNORE INTO habit_done (habit, day, time) VALUES (?, ?, ?)`
	}
	_, err := s.db.Exec(query, id, day.Format(dayFormat), at)
	return err
}

// StarterHabits is a plain, general day plan; the owner changes it to fit.
var StarterHabits = []Habit{
	{Title: "Drink water", Note: "One glass. Have more if it is hot or you exercised.", Times: []string{"07:30", "11:00", "15:00", "17:00", "19:00"}},
	{Title: "Morning skin care", Note: "Gentle cleanser, moisturiser, then sunscreen SPF 30 or higher.", Times: []string{"07:45"}},
	{Title: "Breakfast", Note: "Include some protein: eggs, paneer, curd, sprouts or dal.", Times: []string{"08:30"}},
	{Title: "Stand up and stretch", Note: "Walk for 5 minutes and rest your eyes on something far away.", Times: []string{"11:30", "16:00"}},
	{Title: "Lunch", Note: "Half the plate vegetables, a quarter protein, a quarter roti or rice.", Times: []string{"13:30"}},
	{Title: "Healthy snack", Note: "Fruit, nuts or roasted chana instead of fried food.", Times: []string{"17:15"}},
	{Title: "Walk or exercise", Note: "30 minutes. A brisk walk counts.", Times: []string{"19:15"}},
	{Title: "Dinner", Note: "Keep it lighter than lunch, 2 to 3 hours before sleep.", Times: []string{"20:30"}},
	{Title: "Night skin care", Note: "Wash off sunscreen and dirt, then moisturise.", Times: []string{"22:00"}},
	{Title: "Get ready to sleep", Note: "Put the screens away and aim for 7 to 8 hours.", Times: []string{"22:45"}},
}

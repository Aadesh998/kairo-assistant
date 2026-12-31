package store

import "time"

type Task struct {
	ID     int64
	Title  string
	DueAt  time.Time
	Status string
	Source string // "mail" for tasks found in an email
}

// MailTaskNotice is the extra warning before a deadline that came from an email.
const MailTaskNotice = time.Hour

func (s *Store) AddTask(title string, due time.Time) (int64, error) {
	return s.addTask(title, due, "")
}

func (s *Store) AddMailTask(title string, due time.Time) (int64, error) {
	return s.addTask(title, due, "mail")
}

func (s *Store) addTask(title string, due time.Time, source string) (int64, error) {
	dueText := ""
	if !due.IsZero() {
		dueText = due.Format(timeFormat)
	}
	res, err := s.db.Exec(`INSERT INTO tasks (title, due_at, created_at, source) VALUES (?, ?, ?, ?)`, title, dueText, now(), source)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) OpenTasks() ([]Task, error) {
	return s.queryTasks(`SELECT id, title, due_at, status, source FROM tasks WHERE status = 'open' ORDER BY due_at = '', due_at`)
}

func (s *Store) DueTasks(at time.Time) ([]Task, error) {
	return s.queryTasks(
		`SELECT id, title, due_at, status, source FROM tasks WHERE status = 'open' AND reminded != 1 AND due_at != '' AND due_at <= ?`,
		at.Format(timeFormat))
}

// SoonTasks are mail tasks close to their deadline that got no warning yet.
func (s *Store) SoonTasks(at time.Time) ([]Task, error) {
	return s.queryTasks(
		`SELECT id, title, due_at, status, source FROM tasks WHERE status = 'open' AND source = 'mail' AND reminded = 0 AND due_at > ? AND due_at <= ?`,
		at.Format(timeFormat), at.Add(MailTaskNotice).Format(timeFormat))
}

func (s *Store) TasksDoneOn(day time.Time) ([]Task, error) {
	return s.queryTasks(`SELECT id, title, due_at, status, source FROM tasks WHERE status = 'done' AND done_at >= ? AND done_at < ? ORDER BY done_at`,
		day.Format(timeFormat), day.AddDate(0, 0, 1).Format(timeFormat))
}

func (s *Store) MarkWarned(id int64) error {
	_, err := s.db.Exec(`UPDATE tasks SET reminded = 2 WHERE id = ?`, id)
	return err
}

func (s *Store) ReopenTask(id int64) error {
	_, err := s.db.Exec(`UPDATE tasks SET status = 'open', done_at = '' WHERE id = ?`, id)
	return err
}

func (s *Store) MarkReminded(id int64) error {
	_, err := s.db.Exec(`UPDATE tasks SET reminded = 1 WHERE id = ?`, id)
	return err
}

func (s *Store) CompleteTask(id int64) error {
	_, err := s.db.Exec(`UPDATE tasks SET status = 'done', done_at = ? WHERE id = ?`, now(), id)
	return err
}

func (s *Store) SnoozeTask(id int64, until time.Time) error {
	_, err := s.db.Exec(`UPDATE tasks SET due_at = ?, reminded = 0 WHERE id = ?`, until.Format(timeFormat), id)
	return err
}

func (s *Store) queryTasks(query string, args ...any) ([]Task, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Task
	for rows.Next() {
		var t Task
		var due string
		if err := rows.Scan(&t.ID, &t.Title, &due, &t.Status, &t.Source); err != nil {
			return nil, err
		}
		t.DueAt = parseTime(due)
		list = append(list, t)
	}
	return list, nil
}

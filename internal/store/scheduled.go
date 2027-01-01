package store

import (
	"fmt"
	"strings"
	"time"
)

type Scheduled struct {
	ID      int64
	RunAt   time.Time
	Kind    string
	Title   string
	Payload string
	Status  string
	Session string        // the chat it was asked in
	Every   time.Duration // the first pause between two runs, zero for a job that runs once
	Pause   time.Duration // the pause after the next run, which grows
	Allowed []string      // programs the owner said yes to in this job
	Problem string        // why it failed
}

const (
	scheduledColumns = `id, run_at, kind, title, payload, status, session, repeat, pause, allowed, problem`
	waiting          = `(status = 'pending' OR status = 'running' AND repeat != '')`
)

func (s *Store) AddScheduled(runAt time.Time, kind, title, payload, session string, every time.Duration) (int64, error) {
	repeat := ""
	if every > 0 {
		repeat = every.String()
	}
	res, err := s.db.Exec(`INSERT INTO scheduled (run_at, kind, title, payload, created_at, session, repeat) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		runAt.Format(timeFormat), kind, title, payload, now(), session, repeat)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DueScheduled(at time.Time) ([]Scheduled, error) {
	return s.queryScheduled(`SELECT `+scheduledColumns+` FROM scheduled WHERE status = 'pending' AND run_at <= ? ORDER BY run_at`, at.Format(timeFormat))
}

// PendingScheduled lists the jobs that will run, and the repeating ones at work right now.
func (s *Store) PendingScheduled() ([]Scheduled, error) {
	return s.queryScheduled(`SELECT ` + scheduledColumns + ` FROM scheduled WHERE ` + waiting + ` ORDER BY run_at`)
}

func (s *Store) SetScheduledStatus(id int64, status string) error {
	_, err := s.db.Exec(`UPDATE scheduled SET status = ? WHERE id = ?`, status, id)
	return err
}

// FailedScheduled lists what failed since then, newest first.
func (s *Store) FailedScheduled(since time.Time) ([]Scheduled, error) {
	return s.queryScheduled(`SELECT `+scheduledColumns+` FROM scheduled WHERE status = 'failed' AND run_at >= ? ORDER BY run_at DESC LIMIT 10`, since.Format(timeFormat))
}

// InterruptedScheduled lists jobs that were at work when Kairo ended.
func (s *Store) InterruptedScheduled() ([]Scheduled, error) {
	return s.queryScheduled(`SELECT ` + scheduledColumns + ` FROM scheduled WHERE status = 'running'`)
}

// RepeatScheduled plans the next run of a running job, unless it was cancelled meanwhile.
func (s *Store) RepeatScheduled(id int64, at time.Time, pause time.Duration, allowed []string) error {
	_, err := s.db.Exec(`UPDATE scheduled SET status = 'pending', run_at = ?, pause = ?, allowed = ? WHERE id = ? AND status = 'running'`, at.Format(timeFormat), pause.String(), strings.Join(allowed, "\n"), id)
	return err
}

// EndScheduled ends a running job. It is false when the owner cancelled it meanwhile.
func (s *Store) EndScheduled(id int64, status, problem string) bool {
	res, err := s.db.Exec(`UPDATE scheduled SET status = ?, problem = ? WHERE id = ? AND status = 'running'`, status, problem, id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// CancelScheduled stops a job that has not started yet, or a repeating one.
func (s *Store) CancelScheduled(id int64) error {
	res, err := s.db.Exec(`UPDATE scheduled SET status = 'cancelled' WHERE id = ? AND `+waiting, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("job #%d is not waiting any more", id)
	}
	return nil
}

func (s *Store) HasJoinFor(link string) bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM scheduled WHERE kind = 'join' AND payload = ? AND status != 'cancelled'`, link).Scan(&n)
	return n > 0
}

func (s *Store) queryScheduled(query string, args ...any) ([]Scheduled, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Scheduled
	for rows.Next() {
		var j Scheduled
		var at, every, pause, allowed string
		if err := rows.Scan(&j.ID, &at, &j.Kind, &j.Title, &j.Payload, &j.Status, &j.Session, &every, &pause, &allowed, &j.Problem); err != nil {
			return nil, err
		}
		j.RunAt = parseTime(at)
		j.Every, _ = time.ParseDuration(every)
		if j.Pause, err = time.ParseDuration(pause); err != nil {
			j.Pause = j.Every
		}
		if allowed != "" {
			j.Allowed = strings.Split(allowed, "\n")
		}
		list = append(list, j)
	}
	return list, nil
}

package store

import "time"

// Alert is something the phone app should notify about.
type Alert struct {
	ID      int64  `json:"id"`
	Session string `json:"session"`
	Title   string `json:"title"`
	Text    string `json:"text"`
}

// AddAlert keeps an alert for a week, so a phone that is offline gets it later.
func (s *Store) AddAlert(session, title, text string) error {
	if r := []rune(text); len(r) > 1000 {
		text = string(r[:1000]) + "…"
	}
	if _, err := s.db.Exec(`DELETE FROM alerts WHERE at < ?`, time.Now().UTC().Add(-7*24*time.Hour).Format(time.RFC3339)); err != nil {
		return err
	}
	_, err := s.db.Exec(`INSERT INTO alerts (at, session, title, text) VALUES (?, ?, ?, ?)`,
		time.Now().UTC().Format(time.RFC3339), session, title, text)
	return err
}

// AlertsAfter returns up to 20 of the newest alerts after id, oldest first.
func (s *Store) AlertsAfter(id int64) ([]Alert, error) {
	rows, err := s.db.Query(`SELECT * FROM (SELECT id, session, title, text FROM alerts WHERE id > ? ORDER BY id DESC LIMIT 20) ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.Session, &a.Title, &a.Text); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) LastAlert() (id int64) {
	s.db.QueryRow(`SELECT coalesce(max(seq), 0) FROM sqlite_sequence WHERE name = 'alerts'`).Scan(&id)
	return id
}

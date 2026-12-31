package store

import "time"

// Report returns the daily report written for day, empty if there is none.
func (s *Store) Report(day time.Time) (text string) {
	s.db.QueryRow(`SELECT text FROM reports WHERE day = ?`, day.Format(dayFormat)).Scan(&text)
	return text
}

func (s *Store) SaveReport(day time.Time, text string) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO reports (day, text, at) VALUES (?, ?, ?)`, day.Format(dayFormat), text, now())
	return err
}

// RequestsOn lists what the owner asked Kairo on day, without its own routines.
func (s *Store) RequestsOn(day time.Time) ([]string, error) {
	rows, err := s.db.Query(`SELECT substr(text, 1, 200) FROM messages WHERE role = 'user' AND thread NOT IN ('routine', 'schedule') AND at >= ? AND at < ? ORDER BY id DESC LIMIT 40`,
		day.Format(timeFormat), day.AddDate(0, 0, 1).Format(timeFormat))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return nil, err
		}
		list = append(list, text)
	}
	return list, rows.Err()
}

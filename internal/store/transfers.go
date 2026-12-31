package store

import "time"

// The ways a file can go.
const (
	FromPhone = "from_phone"
	ToPhone   = "to_phone"
	OnLaptop  = "laptop" // attached in the desktop app
)

const ViaApp = "app"

// File is a file in a chat, and its line in the transfer log.
type File struct {
	ID       int64
	At       time.Time
	Session  string
	Message  int64 // the message it belongs to, 0 while it is not sent
	Way      string
	Name     string
	Path     string
	Kind     string // image, pdf, audio or file
	Size     int64
	OpenedAt time.Time // when the phone first fetched it
	Via      string    // ViaApp when the phone app fetches it by itself
}

const fileColumns = `id, at, session, message, way, name, path, kind, size, opened_at, via`

func (s *Store) AddFile(f File) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO files (at, session, message, way, name, path, kind, size, via) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now(), f.Session, f.Message, f.Way, f.Name, f.Path, f.Kind, f.Size, f.Via)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) File(id int64) (File, error) {
	list, err := s.queryFiles(`SELECT `+fileColumns+` FROM files WHERE id = ?`, id)
	if err != nil || len(list) == 0 {
		return File{}, err
	}
	return list[0], nil
}

func (s *Store) Files(limit int) ([]File, error) {
	return s.queryFiles(`SELECT `+fileColumns+` FROM files ORDER BY id DESC LIMIT ?`, limit)
}

// FilesForPhone are the files after id that the phone app should fetch.
func (s *Store) FilesForPhone(id int64) ([]File, error) {
	return s.queryFiles(`SELECT `+fileColumns+` FROM files WHERE id > ? AND way = ? AND via = ? ORDER BY id`, id, ToPhone, ViaApp)
}

func (s *Store) LastFile() (id int64) {
	s.db.QueryRow(`SELECT coalesce(max(seq), 0) FROM sqlite_sequence WHERE name = 'files'`).Scan(&id)
	return id
}

// SessionFiles are the files of one chat by message.
func (s *Store) SessionFiles(session string) map[int64][]File {
	out := map[int64][]File{}
	list, _ := s.queryFiles(`SELECT `+fileColumns+` FROM files WHERE session = ? AND message > 0 ORDER BY id`, session)
	for _, f := range list {
		out[f.Message] = append(out[f.Message], f)
	}
	return out
}

// AttachFile puts an uploaded file on the message it was sent with, once.
func (s *Store) AttachFile(id int64, session string, message int64) {
	s.db.Exec(`UPDATE files SET session = ?, message = ? WHERE id = ? AND message = 0 AND way != ?`, session, message, id, ToPhone)
}

// AttachSent puts the files Kairo sent during a request on its reply.
func (s *Store) AttachSent(session string, reply int64) {
	s.db.Exec(`UPDATE files SET message = ? WHERE session = ? AND message = 0 AND way = ?`, reply, session, ToPhone)
}

func (s *Store) MarkOpened(id int64) {
	s.db.Exec(`UPDATE files SET opened_at = ? WHERE id = ? AND opened_at = ''`, now(), id)
}

func (s *Store) queryFiles(query string, args ...any) ([]File, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []File
	for rows.Next() {
		var f File
		var at, opened string
		if err := rows.Scan(&f.ID, &at, &f.Session, &f.Message, &f.Way, &f.Name, &f.Path, &f.Kind, &f.Size, &opened, &f.Via); err != nil {
			return nil, err
		}
		f.At, f.OpenedAt = parseTime(at), parseTime(opened)
		list = append(list, f)
	}
	return list, rows.Err()
}

// Command is one command Kairo ran, or was stopped from running.
type Command struct {
	ID      int64
	At      time.Time
	Session string
	Text    string
	Status  string // running, done, failed, denied, blocked or stopped
	EndedAt time.Time
}

func (s *Store) AddCommand(session, text, status string) int64 {
	res, err := s.db.Exec(`INSERT INTO commands (at, session, text, status) VALUES (?, ?, ?, ?)`, now(), session, text, status)
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

func (s *Store) EndCommand(id int64, status string) {
	s.db.Exec(`UPDATE commands SET status = ?, ended_at = ? WHERE id = ?`, status, now(), id)
}

// StopCommands closes what was still running when Kairo last ended.
func (s *Store) StopCommands() {
	s.db.Exec(`UPDATE commands SET status = 'stopped', ended_at = ? WHERE status = 'running'`, now())
}

func (s *Store) Commands(limit int) ([]Command, error) {
	rows, err := s.db.Query(`SELECT id, at, session, text, status, ended_at FROM commands ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Command
	for rows.Next() {
		var c Command
		var at, ended string
		if err := rows.Scan(&c.ID, &at, &c.Session, &c.Text, &c.Status, &ended); err != nil {
			return nil, err
		}
		c.At, c.EndedAt = parseTime(at), parseTime(ended)
		list = append(list, c)
	}
	return list, rows.Err()
}

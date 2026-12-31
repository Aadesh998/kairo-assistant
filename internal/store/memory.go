package store

import "time"

type Memory struct {
	ID   int64
	Kind string
	Text string
}

// Message roles: user, assistant, and step for something Kairo did in between.
type Message struct {
	ID   int64
	Role string
	Text string
	At   time.Time

	Reason string // why Kairo started this request itself
}

func (s *Store) AddMemory(kind, text string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO memories (kind, text, created_at) VALUES (?, ?, ?)`, kind, text, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) Memories(limit int) ([]Memory, error) {
	return s.queryMemories(`SELECT id, kind, text FROM memories ORDER BY id DESC LIMIT ?`, limit)
}

// Rules are the owner's corrections and preferences, newest first.
func (s *Store) Rules(limit int) ([]Memory, error) {
	return s.queryMemories(`SELECT id, kind, text FROM memories WHERE kind = 'rule' ORDER BY id DESC LIMIT ?`, limit)
}

func (s *Store) Facts(limit int) ([]Memory, error) {
	return s.queryMemories(`SELECT id, kind, text FROM memories WHERE kind != 'rule' ORDER BY id DESC LIMIT ?`, limit)
}

func (s *Store) SetMemory(id int64, text string) error {
	_, err := s.db.Exec(`UPDATE memories SET text = ? WHERE id = ?`, text, id)
	return err
}

func (s *Store) SearchMemories(query string) ([]Memory, error) {
	return s.queryMemories(`SELECT id, kind, text FROM memories WHERE text LIKE ? ORDER BY id DESC LIMIT 20`, "%"+query+"%")
}

func (s *Store) DeleteMemory(id int64) error {
	_, err := s.db.Exec(`DELETE FROM memories WHERE id = ?`, id)
	return err
}

func (s *Store) queryMemories(query string, args ...any) ([]Memory, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Memory
	for rows.Next() {
		var m Memory
		if err := rows.Scan(&m.ID, &m.Kind, &m.Text); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, nil
}

func (s *Store) AddMessage(thread, role, text string) int64 {
	res, err := s.db.Exec(`INSERT INTO messages (thread, role, text, at) VALUES (?, ?, ?, ?)`, thread, role, text, now())
	if err != nil {
		return 0
	}
	s.db.Exec(`UPDATE sessions SET updated_at = ? WHERE id = ?`, now(), thread)
	id, _ := res.LastInsertId()
	return id
}

// RecentMessages returns the last user and assistant messages, oldest first.
func (s *Store) RecentMessages(thread string, limit int) ([]Message, error) {
	return s.queryMessages(
		`SELECT id, role, text, at, reason FROM (SELECT * FROM messages WHERE thread = ? AND role != 'step' ORDER BY id DESC LIMIT ?) ORDER BY id`,
		thread, limit)
}

// MessagesAfter returns the last messages newer than id with their steps, oldest first.
func (s *Store) MessagesAfter(thread string, id int64, limit int) ([]Message, error) {
	return s.queryMessages(
		`SELECT id, role, text, at, reason FROM (SELECT * FROM messages WHERE thread = ? AND id > ? ORDER BY id DESC LIMIT ?) ORDER BY id`,
		thread, id, limit)
}

func (s *Store) queryMessages(query string, args ...any) ([]Message, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Message
	for rows.Next() {
		var m Message
		var at string
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &at, &m.Reason); err != nil {
			return nil, err
		}
		m.At = parseTime(at)
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Store) MemoriesByKind(kind string) ([]Memory, error) {
	return s.queryMemories(`SELECT id, kind, text FROM memories WHERE kind = ? ORDER BY id`, kind)
}

func (s *Store) DeleteMemoriesByKind(kind string) error {
	_, err := s.db.Exec(`DELETE FROM memories WHERE kind = ?`, kind)
	return err
}

// LongThreads lists sessions with more than max messages not yet summarized.
func (s *Store) LongThreads(max int) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT m.thread FROM messages m JOIN sessions s ON s.id = m.thread
		 WHERE m.id > s.compacted_id AND m.role != 'step' GROUP BY m.thread HAVING COUNT(*) > ?`, max)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// OldestMessages returns the messages not yet summarized, except the newest keep.
func (s *Store) OldestMessages(thread string, keep int) ([]Message, error) {
	return s.queryMessages(
		`SELECT id, role, text, at, reason FROM messages WHERE thread = ?1 AND role != 'step'
		 AND id > (SELECT compacted_id FROM sessions WHERE id = ?1)
		 AND id NOT IN (SELECT id FROM messages WHERE thread = ?1 AND role != 'step' ORDER BY id DESC LIMIT ?2) ORDER BY id`,
		thread, keep)
}

// MarkCompacted remembers what is summarized; the messages stay as history.
func (s *Store) MarkCompacted(thread string, id int64) error {
	_, err := s.db.Exec(`UPDATE sessions SET compacted_id = ? WHERE id = ?`, id, thread)
	return err
}

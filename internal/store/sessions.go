package store

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Session is one conversation, shown the same on every device. Its id is the
// thread of its messages. The older channel threads (telegram, chat, ...) are
// sessions too.
type Session struct {
	ID        string
	Title     string
	Engine    string // auto, claude or codex
	UpdatedAt time.Time
	Pinned    bool
	Suggested string // what the owner may ask next

	// The engines' own session ids, and the last message each has seen.
	ClaudeID   string
	ClaudeSeen int64
	CodexID    string
	CodexSeen  int64
}

const sessionColumns = `id, title, engine, updated_at, claude_id, claude_seen, codex_id, codex_seen, pinned, suggestion`

func NewSessionID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// OpenSession returns the session, creating it when it does not exist.
func (s *Store) OpenSession(id, title string) (Session, error) {
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO sessions (id, title, updated_at) VALUES (?, ?, ?)`, id, title, now()); err != nil {
		return Session{}, err
	}
	return s.Session(id)
}

func (s *Store) Session(id string) (Session, error) {
	return scanSession(s.db.QueryRow(`SELECT `+sessionColumns+` FROM sessions WHERE id = ?`, id))
}

func (s *Store) Sessions() ([]Session, error) {
	rows, err := s.db.Query(`SELECT ` + sessionColumns + ` FROM sessions ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Session
	for rows.Next() {
		one, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, one)
	}
	return list, rows.Err()
}

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var one Session
	var at, pinned string
	err := row.Scan(&one.ID, &one.Title, &one.Engine, &at, &one.ClaudeID, &one.ClaudeSeen, &one.CodexID, &one.CodexSeen, &pinned, &one.Suggested)
	one.Pinned = pinned != ""
	one.UpdatedAt = parseTime(at)
	return one, err
}

func (s *Store) SetSessionTitle(id, title string) error {
	_, err := s.db.Exec(`UPDATE sessions SET title = ? WHERE id = ?`, title, id)
	return err
}

// Suggest sets the suggested next request, unless the chat went on after the
// message it belongs to. An empty text removes it.
func (s *Store) Suggest(id, text string, after int64) error {
	_, err := s.db.Exec(`UPDATE sessions SET suggestion = ? WHERE id = ? AND ? = (SELECT MAX(id) FROM messages WHERE thread = ?)`, text, id, after, id)
	return err
}

func (s *Store) PinSession(id string, on bool) error {
	pinned := ""
	if on {
		pinned = "1"
	}
	_, err := s.db.Exec(`UPDATE sessions SET pinned = ? WHERE id = ?`, pinned, id)
	return err
}

func (s *Store) SetSessionEngine(id, engine string) error {
	_, err := s.db.Exec(`UPDATE sessions SET engine = ? WHERE id = ?`, engine, id)
	return err
}

func (s *Store) SaveEngineState(one Session) error {
	_, err := s.db.Exec(`UPDATE sessions SET claude_id = ?, claude_seen = ?, codex_id = ?, codex_seen = ? WHERE id = ?`,
		one.ClaudeID, one.ClaudeSeen, one.CodexID, one.CodexSeen, one.ID)
	return err
}

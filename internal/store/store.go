package store

import (
	"database/sql"
	_ "embed"
	"os"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"kairo/internal/config"
)

//go:embed schema.sql
var schema string

const timeFormat = time.RFC3339

type Store struct {
	db *sql.DB
}

func Open() (*Store, error) {
	if err := os.MkdirAll(config.Home(), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + config.Path("kairo.db") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=secure_delete(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	for _, column := range []string{
		"tasks ADD COLUMN source", "tasks ADD COLUMN done_at",
		"sessions ADD COLUMN suggestion", // what the owner may ask next
		"sessions ADD COLUMN pinned",     // 1 when the owner pinned the chat
		"commands ADD COLUMN about",      // what it does, in plain words
		"scheduled ADD COLUMN session",   // the chat it was asked in
		"scheduled ADD COLUMN repeat",    // the pause between two runs, empty for a job that runs once
		"scheduled ADD COLUMN pause",     // the pause after the next run, empty before the first
		"scheduled ADD COLUMN allowed",   // programs the owner said yes to, one per line
		"scheduled ADD COLUMN problem",   // why it failed
		"messages ADD COLUMN reason",     // set when Kairo started the request itself
		"messages ADD COLUMN actions",    // what Kairo did for a reply, as JSON
	} {
		if _, err := db.Exec(`ALTER TABLE ` + column + ` TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, err
		}
	}
	s := &Store{db: db}
	return s, s.hideTokens()
}

var botToken = regexp.MustCompile(`bot\d+:[\w-]+`)

// hideTokens removes Telegram bot tokens that older versions logged.
func (s *Store) hideTokens() error {
	rows, err := s.db.Query(`SELECT id, text FROM activity WHERE text LIKE '%api.telegram.org/bot%:%'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := map[int64]string{}
	for rows.Next() {
		var id int64
		var text string
		if err := rows.Scan(&id, &text); err != nil {
			return err
		}
		found[id] = botToken.ReplaceAllString(text, "bot<hidden>")
	}
	if err := rows.Err(); err != nil || len(found) == 0 {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, text := range found {
		if _, err := tx.Exec(`UPDATE activity SET text = ? WHERE id = ?`, text, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error {
	return s.db.Close()
}

func now() string {
	return time.Now().Format(timeFormat)
}

func parseTime(v string) time.Time {
	t, _ := time.Parse(timeFormat, v)
	return t
}

package store

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

type Device struct {
	ID     int64
	Name   string
	SeenAt time.Time
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Store) AddDevice(name, token string) error {
	_, err := s.db.Exec(`INSERT INTO devices (name, token_hash, seen_at) VALUES (?, ?, ?)`, name, hashToken(token), now())
	return err
}

// DeviceFor reports whether token belongs to a paired device.
func (s *Store) DeviceFor(token string) bool {
	if token == "" {
		return false
	}
	res, err := s.db.Exec(`UPDATE devices SET seen_at = ? WHERE token_hash = ?`, now(), hashToken(token))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

func (s *Store) Devices() ([]Device, error) {
	rows, err := s.db.Query(`SELECT id, name, seen_at FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Device
	for rows.Next() {
		var d Device
		var at string
		if err := rows.Scan(&d.ID, &d.Name, &at); err != nil {
			return nil, err
		}
		d.SeenAt = parseTime(at)
		list = append(list, d)
	}
	return list, rows.Err()
}

func (s *Store) RemoveDevice(id int64) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

package store

import "encoding/json"

// Feedback is the owner's rating of one reply and what it changed, so that
// taking the rating back can undo it.
type Feedback struct {
	Message int64
	Rating  int // 1 or -1
	Reason  string
	Memory  int64  // the preference it added or changed, 0 for none
	Before  string // that preference's old text, empty if it was new
	After   string
	Scores  []Score // the scores before Kairo was told to ask first
}

// Exchange returns a reply, the request before it and what Kairo did for it.
func (s *Store) Exchange(reply int64) (session, request, text string, actions []string, err error) {
	var data string
	err = s.db.QueryRow(`SELECT thread, text, actions FROM messages WHERE id = ? AND role = 'assistant'`, reply).Scan(&session, &text, &data)
	if err != nil {
		return
	}
	json.Unmarshal([]byte(data), &actions)
	s.db.QueryRow(`SELECT text FROM messages WHERE thread = ? AND role = 'user' AND id < ? ORDER BY id DESC LIMIT 1`, session, reply).Scan(&request)
	return
}

func (s *Store) SetMessageActions(id int64, actions []string) {
	data, _ := json.Marshal(actions)
	s.db.Exec(`UPDATE messages SET actions = ? WHERE id = ?`, string(data), id)
}

func (s *Store) SetMessageReason(id int64, reason string) {
	s.db.Exec(`UPDATE messages SET reason = ? WHERE id = ?`, reason, id)
}

func (s *Store) Feedback(message int64) (f Feedback, ok bool) {
	var scores string
	err := s.db.QueryRow(`SELECT message, rating, reason, memory, before, after, scores FROM feedback WHERE message = ?`, message).
		Scan(&f.Message, &f.Rating, &f.Reason, &f.Memory, &f.Before, &f.After, &scores)
	json.Unmarshal([]byte(scores), &f.Scores)
	return f, err == nil
}

func (s *Store) SaveFeedback(f Feedback) error {
	scores, _ := json.Marshal(f.Scores)
	_, err := s.db.Exec(`INSERT OR REPLACE INTO feedback (message, rating, reason, memory, before, after, scores, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		f.Message, f.Rating, f.Reason, f.Memory, f.Before, f.After, string(scores), now())
	return err
}

func (s *Store) DeleteFeedback(message int64) error {
	_, err := s.db.Exec(`DELETE FROM feedback WHERE message = ?`, message)
	return err
}

// Ratings are the rated replies of one session.
func (s *Store) Ratings(session string) map[int64]int {
	out := map[int64]int{}
	rows, err := s.db.Query(`SELECT message, rating FROM feedback WHERE message IN (SELECT id FROM messages WHERE thread = ?)`, session)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var rating int
		if rows.Scan(&id, &rating) == nil {
			out[id] = rating
		}
	}
	return out
}

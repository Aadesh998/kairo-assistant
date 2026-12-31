package learning

import (
	"kairo/internal/config"
	"kairo/internal/store"
)

type Learner struct {
	store *store.Store
	cfg   config.Learning
}

func New(s *store.Store, cfg config.Learning) *Learner {
	return &Learner{store: s, cfg: cfg}
}

// readOnly tools change nothing, so asking before them only gets in the way.
var readOnly = map[string]bool{
	"read_file": true, "list_dir": true, "list_windows": true, "screenshot": true, "browser_read": true, "list_habits": true,
	"list_tasks": true, "recall": true, "recent_activity": true, "recent_mail": true, "calendar_events": true, "list_scheduled": true, "use_skill": true,
}

// AskFirst makes Kairo ask before these actions, even in a chat, until they are
// approved a few times. It returns the scores from before, for Restore.
func (l *Learner) AskFirst(actions []string) []store.Score {
	var before []store.Score
	seen := map[string]bool{}
	for _, action := range actions {
		if readOnly[action] || seen[action] {
			continue
		}
		seen[action] = true
		before = append(before, l.store.GetScore(action))
		l.store.SaveScore(store.Score{Action: action, Score: -1})
	}
	return before
}

// Restore undoes AskFirst where the owner has not answered a question since.
func (l *Learner) Restore(before []store.Score) {
	for _, old := range before {
		if now := l.store.GetScore(old.Action); now.Score == -1 && now.Count == 0 {
			l.store.SaveScore(old)
		}
	}
}

// MustAsk is true after the owner said no to an action, or to asking later.
func (l *Learner) MustAsk(action string) bool {
	return l.store.GetScore(action).Score < 0
}

func (l *Learner) Reward(action string, value float64, note string) {
	l.store.AddReward(action, value, note)
	sc := l.store.GetScore(action)
	sc.Score = sc.Score + l.cfg.Rate*(value-sc.Score)
	sc.Count++
	l.store.SaveScore(sc)
	l.store.Log("learn", formatReward(action, value, sc.Score))
}

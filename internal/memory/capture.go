package memory

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"kairo/internal/config"
	"kairo/internal/learning"
	"kairo/internal/llm"
	"kairo/internal/store"
)

type Manager struct {
	Config  *config.Config
	Store   *store.Store
	LLM     *llm.Client
	Learner *learning.Learner

	rating sync.Mutex
}

var (
	correctionWords = regexp.MustCompile(`(?i)^(no\b|don't|dont|stop doing|wrong|not like that|never do)`)
	factWords       = regexp.MustCompile(`(?i)\b(i am|i'm|my |i prefer|i like|i usually|i always|i never|remember)\b`)
)

func (m *Manager) Capture(ctx context.Context, text string, lastActions []string) {
	if len(strings.Fields(text)) < 2 {
		return
	}
	if correctionWords.MatchString(text) && len(lastActions) > 0 {
		m.Store.AddMemory("rule", "Owner correction: "+text)
	}
	if factWords.MatchString(text) {
		if fact := m.writeFact(ctx, text); fact != "" {
			m.Store.AddMemory("fact", fact)
			m.Store.Log("memory", "learned: "+fact)
		}
	}
}

func (m *Manager) writeFact(ctx context.Context, text string) string {
	fact, err := m.LLM.Ask(ctx,
		"Extract one short lasting fact about the owner from their message. Write it in third person, at most 20 words. Reply with only the fact, or NONE if there is no lasting fact.",
		text)
	fact = strings.TrimSpace(fact)
	if err != nil || fact == "" || strings.EqualFold(fact, "NONE") {
		return ""
	}
	return fact
}

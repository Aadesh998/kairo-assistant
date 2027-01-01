package mail

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"sync"
	"testing"
	"time"

	"kairo/internal/config"
	"kairo/internal/llm"
)

// TestEval rates the made-up mails in testdata/eval.json with the real model:
// KAIRO_EVAL=out.json go test ./internal/mail -run TestEval -v
// It uses the owner's subscription, so it only runs when asked.
func TestEval(t *testing.T) {
	out := os.Getenv("KAIRO_EVAL")
	if out == "" {
		t.Skip("set KAIRO_EVAL to the result file")
	}
	type sample struct {
		ID      int    `json:"id"`
		Level   string `json:"level"`
		Action  bool   `json:"action"`
		DueDays *int   `json:"due_days,omitempty"`
		From    string `json:"from"`
		Subject string `json:"subject"`
		Text    string `json:"text"`
	}
	type row struct {
		sample
		Got     Result  `json:"got"`
		Err     string  `json:"err,omitempty"`
		Seconds float64 `json:"seconds"`
	}
	data, err := os.ReadFile("testdata/eval.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []sample
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	triage := &Triage{LLM: &llm.Client{Model: cfg.Model, Effort: cfg.Effort, CodexModel: cfg.CodexModel}}
	now, day := time.Now(), regexp.MustCompile(`\{d(\d)\}`)
	rows, slots := make([]row, len(samples)), make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, s := range samples {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			s.Text = day.ReplaceAllStringFunc(s.Text, func(m string) string {
				n, _ := strconv.Atoi(m[2:3])
				return now.AddDate(0, 0, n).Format("Monday, 2 January")
			})
			start := time.Now()
			got, err := triage.Decide(t.Context(), Email{From: s.From, Subject: s.Subject, Text: s.Text, Date: now})
			rows[i] = row{sample: s, Got: got, Seconds: time.Since(start).Seconds()}
			if err != nil {
				rows[i].Err = err.Error()
			}
		}()
	}
	wg.Wait()
	level, action, due, dated, failed := 0, 0, 0, 0, 0
	for _, r := range rows {
		if r.Err != "" {
			failed++
		}
		if r.Got.Importance == r.Level {
			level++
		}
		if r.Got.NeedsAction == r.Action {
			action++
		}
		if r.DueDays != nil {
			dated++
			if len(r.Got.Due) == 16 && r.Got.Due[:10] == now.AddDate(0, 0, *r.DueDays).Format("2006-01-02") && r.Got.Due[11:] != "00:00" {
				due++
			} else {
				t.Logf("#%d %q: due %q", r.ID, r.Subject, r.Got.Due)
			}
		}
		if r.Got.Importance != r.Level || r.Got.NeedsAction != r.Action || r.Err != "" {
			t.Logf("#%d %q: want %s/%v, got %s/%v %s", r.ID, r.Subject, r.Level, r.Action, r.Got.Importance, r.Got.NeedsAction, r.Err)
		}
	}
	t.Logf("%s: level %d/%d, action %d/%d, due date %d/%d, not rated %d", cfg.Model, level, len(rows), action, len(rows), due, dated, failed)
	data, _ = json.MarshalIndent(rows, "", " ")
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

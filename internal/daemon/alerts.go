package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"kairo/internal/app"
	"kairo/internal/store"
)

type question struct {
	ID       string `json:"id"`
	Session  string `json:"session"`
	Question string `json:"question"`
}

// alertBeat re-sends the picture, which repairs a missed event and tells both
// ends that the connection still works. Rare, to spare the phone's battery.
const alertBeat = time.Minute

// streamAlerts keeps a phone up to date in the background. Every line is the
// whole picture: new alerts since the last line and the questions still open.
// Without ?after it starts from now.
func streamAlerts(ctx context.Context, a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		events, unsubscribe := a.Events.Subscribe()
		defer unsubscribe()
		last, err := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		if newest := a.Store.LastAlert(); err != nil || last > newest {
			last = newest
		}
		beat := time.NewTicker(alertBeat)
		defer beat.Stop()
		for {
			alerts, err := a.Store.AlertsAfter(last)
			if err != nil {
				a.Store.Log("error", "alerts: "+err.Error())
				alerts = []store.Alert{}
			}
			if len(alerts) > 0 {
				last = alerts[len(alerts)-1].ID
			}
			questions := []question{}
			for _, q := range a.Approvals.Waiting() {
				questions = append(questions, question{q.ID, q.Session, q.Question})
			}
			if json.NewEncoder(w).Encode(map[string]any{"last": last, "alerts": alerts, "approvals": questions}) != nil {
				return
			}
			http.NewResponseController(w).Flush()
			for changed := false; !changed; {
				select {
				case <-beat.C:
					changed = true
				case e := <-events:
					changed = e.Kind == "alert" || e.Kind == "approvals"
				case <-r.Context().Done():
					return
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

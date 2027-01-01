package channels

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network down")
}

func TestErrorsHideTheToken(t *testing.T) {
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = offline{}
	defer func() { http.DefaultClient.Transport = old }()
	file := filepath.Join(t.TempDir(), "a")
	os.WriteFile(file, nil, 0o600)
	tg := NewTelegram("123:SECRET", 7)
	for _, err := range []error{
		tg.Send(context.Background(), Update{Text: "hi"}),
		tg.SendFile(context.Background(), file, "a", ""),
		tg.Start(context.Background(), nil),
	} {
		if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "network down") {
			t.Errorf("error = %v", err)
		}
	}
}

func TestTelegramStaysSilentUntilAllowed(t *testing.T) {
	calls := 0
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = counter{&calls}
	defer func() { http.DefaultClient.Transport = old }()
	app := 0
	n := &Notifier{telegram: NewTelegram("1:x", 7), log: func(string, string) {}, OnSend: func(Update) { app++ }}
	file := filepath.Join(t.TempDir(), "a")
	os.WriteFile(file, []byte("x"), 0o600)
	try := func() {
		n.Send(context.Background(), Update{Text: "hi", Urgent: true})
		n.Send(context.Background(), Update{Text: "May I?", Urgent: true, Asks: true})
		n.TelegramFile(context.Background(), file, "a", "")
	}
	try()
	var allowed atomic.Bool
	n.Allowed = allowed.Load
	try()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	n.Start(ctx, func(Incoming) { t.Error("read a message") })
	<-ctx.Done()
	if calls != 0 || app != 2 {
		t.Errorf("while off: %d calls to Telegram, %d to the app", calls, app)
	}
	allowed.Store(true)
	if try(); calls != 3 {
		t.Errorf("while on: %d calls", calls)
	}
}

type counter struct{ n *int }

func (c counter) RoundTrip(*http.Request) (*http.Response, error) {
	*c.n++
	return nil, errors.New("network down")
}

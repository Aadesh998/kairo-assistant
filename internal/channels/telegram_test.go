package channels

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		tg.SendFile(context.Background(), file, ""),
		tg.Start(context.Background(), nil),
	} {
		if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "network down") {
			t.Errorf("error = %v", err)
		}
	}
}

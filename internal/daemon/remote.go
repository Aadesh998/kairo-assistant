package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"kairo/internal/app"
	"kairo/internal/store"
)

const (
	pairKey      = "pairing"
	pairMinutes  = 5
	pairAttempts = 5
)

type pairing struct {
	Hash  string    `json:"hash"`
	Until time.Time `json:"until"`
	Tries int       `json:"tries"`
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))))
	return hex.EncodeToString(sum[:])
}

// StartPairing returns a code that pairs one device within a few minutes.
func StartPairing(s *store.Store) string {
	code := rand.Text()[:8]
	data, _ := json.Marshal(pairing{Hash: hashCode(code), Until: time.Now().Add(pairMinutes * time.Minute)})
	s.Set(pairKey, string(data))
	return code[:4] + "-" + code[4:]
}

var pairMu sync.Mutex

func finishPairing(s *store.Store, code, name string) (string, bool) {
	pairMu.Lock()
	defer pairMu.Unlock()
	var p pairing
	if json.Unmarshal([]byte(s.Get(pairKey)), &p) != nil || time.Now().After(p.Until) || p.Tries >= pairAttempts {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(hashCode(code)), []byte(p.Hash)) != 1 {
		p.Tries++
		data, _ := json.Marshal(p)
		s.Set(pairKey, string(data))
		return "", false
	}
	s.Set(pairKey, "")
	token := rand.Text() + rand.Text()
	if s.AddDevice(name, token) != nil {
		return "", false
	}
	return token, true
}

// remoteHandler lets only paired devices reach the routes.
func remoteHandler(s *store.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/pair" {
			var in struct {
				Code string `json:"code"`
				Name string `json:"name"`
			}
			if !readJSON(w, r, &in) {
				return
			}
			token, ok := finishPairing(s, in.Code, in.Name)
			if !ok {
				http.Error(w, "wrong or expired code, run kairo pair again", http.StatusForbidden)
				return
			}
			s.Log("remote", "paired "+in.Name)
			writeJSON(w, map[string]string{"token": token})
			return
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !s.DeviceFor(token) {
			http.Error(w, "not paired", http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go endWhenRemoved(ctx, cancel, s, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var removedCheck = 10 * time.Second

// endWhenRemoved cuts open streams of a device that is no longer paired.
func endWhenRemoved(ctx context.Context, cancel context.CancelFunc, s *store.Store, token string) {
	tick := time.NewTicker(removedCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !s.DeviceFor(token) {
				cancel()
				return
			}
		}
	}
}

// TailscaleIP is this computer's address in the owner's Tailscale network.
func TailscaleIP() (string, error) {
	card, err := net.InterfaceByName("tailscale0")
	if err != nil {
		return "", errors.New("Tailscale is not running")
	}
	list, err := card.Addrs()
	if err != nil {
		return "", err
	}
	for _, a := range list {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return n.IP.String(), nil
		}
	}
	return "", errors.New("Tailscale has no address, run: tailscale up")
}

// serveRemote listens on the Tailscale address only, waiting for it to appear.
func serveRemote(ctx context.Context, a *app.App, mux http.Handler) {
	said := ""
	for ctx.Err() == nil {
		ip, err := TailscaleIP()
		if err == nil {
			var ln net.Listener
			if ln, err = net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(a.Config.Remote.Port))); err == nil {
				a.Store.Log("remote", "phone app can connect at "+ln.Addr().String())
				err = serveUntilDone(ctx, ln, remoteHandler(a.Store, mux))
			}
		}
		if ctx.Err() == nil && err.Error() != said {
			said = err.Error()
			a.Store.Log("error", "remote: "+said)
		}
		select {
		case <-ctx.Done():
		case <-time.After(15 * time.Second):
		}
	}
}

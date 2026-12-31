package daemon

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"time"

	"kairo/internal/app"
	"kairo/internal/chat"
)

// serveChat answers the desktop app on ~/.kairo/kairo.sock (owner-only).
func serveChat(ctx context.Context, a *app.App) {
	mux := routes(ctx, a)
	if a.Config.Remote.Enabled {
		go serveRemote(ctx, a, mux)
	}
	path := chat.SocketPath()
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		a.Store.Log("error", "chat socket: "+err.Error())
		return
	}
	os.Chmod(path, 0o600)
	serveUntilDone(ctx, ln, mux)
	os.Remove(path)
}

func serveUntilDone(ctx context.Context, ln net.Listener, h http.Handler) error {
	server := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	stop := context.AfterFunc(ctx, func() { server.Close() })
	defer stop()
	return server.Serve(ln)
}

func routes(ctx context.Context, a *app.App) *http.ServeMux {
	mux := http.NewServeMux()
	addSessionRoutes(ctx, a, mux)
	addTodayRoutes(ctx, a, mux)
	addFileRoutes(ctx, a, mux)
	addLearnedRoutes(ctx, a, mux)
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		events, unsubscribe := a.Events.Subscribe()
		defer unsubscribe()
		flusher, _ := w.(http.Flusher)
		enc := json.NewEncoder(w)
		enc.Encode(chat.Event{Kind: "hello"})
		if flusher != nil {
			flusher.Flush()
		}
		// Also tells a phone that lost its network that the stream is dead.
		beat := time.NewTicker(20 * time.Second)
		defer beat.Stop()
		for {
			select {
			case <-beat.C:
				if enc.Encode(chat.Event{Kind: "beat"}) != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			case e := <-events:
				if enc.Encode(e) != nil {
					return
				}
				if flusher != nil {
					flusher.Flush()
				}
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			}
		}
	})
	return mux
}

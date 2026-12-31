package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"kairo/internal/app"
	"kairo/internal/chat"
	"kairo/internal/config"
	"kairo/internal/policy"
	"kairo/internal/store"
	"kairo/internal/tools"
	"kairo/internal/voice"
)

const maxUpload = 2 << 30

// fromPhone is true for the phone app; the desktop app needs no token.
func fromPhone(r *http.Request) bool { return r.Header.Get("Authorization") != "" }

func fileJSON(f store.File, r *http.Request) map[string]any {
	out := map[string]any{"id": f.ID, "at": f.At, "session": f.Session, "way": f.Way, "name": f.Name, "kind": f.Kind, "size": f.Size}
	if !fromPhone(r) {
		out["path"] = f.Path // the desktop app opens it in place
	}
	if !f.OpenedAt.IsZero() {
		out["opened"] = f.OpenedAt
	}
	return out
}

// save writes an upload into folder under a free name and returns its path.
func save(w http.ResponseWriter, r *http.Request, folder, name string) (path string, size int64, ok bool) {
	f, err := create(folder, name)
	if err == nil {
		size, err = io.Copy(f, http.MaxBytesReader(w, r.Body, maxUpload))
		err = errors.Join(err, f.Close())
	}
	if err == nil && size > 0 {
		return f.Name(), size, true
	}
	if f != nil {
		os.Remove(f.Name())
	}
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		http.Error(w, "This file is too big. The limit is "+strconv.Itoa(maxUpload>>30)+" GB.", http.StatusRequestEntityTooLarge)
	case err == nil:
		http.Error(w, "This file is empty.", http.StatusBadRequest)
	default:
		http.Error(w, "Could not save the file.", http.StatusInternalServerError)
	}
	return "", 0, false
}

// create never replaces a file: a second a.pdf becomes a (1).pdf.
func create(folder, name string) (*os.File, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	ext := filepath.Ext(name)
	for i := 0; ; i++ {
		free := name
		if i > 0 {
			free = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		f, err := os.OpenFile(filepath.Join(folder, free), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
}

// cleanName keeps a readable name that is safe inside a path and a prompt.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._- ()", r) {
			return r
		}
		return '_'
	}, filepath.Base(name))
	name = strings.TrimLeft(name, ". ")
	ext := filepath.Ext(name)
	if len(ext) > 20 {
		ext = ""
	}
	base := []rune(strings.TrimSuffix(name, ext))
	if len(base) == 0 {
		base = []rune("file")
	}
	return string(base[:min(len(base), 60)]) + ext
}

// addFileRoutes moves files between the devices and turns speech into text.
func addFileRoutes(ctx context.Context, a *app.App, mux *http.ServeMux) {
	changed := func() { a.Events.Publish(chat.Event{Kind: "activity"}) }
	mux.HandleFunc("POST /api/files", func(w http.ResponseWriter, r *http.Request) {
		name := cleanName(r.URL.Query().Get("name"))
		kind := tools.FileKind(name)
		way, folder := store.OnLaptop, config.Path("files")
		if fromPhone(r) {
			way, folder = store.FromPhone, config.Expand("~/Downloads/Kairo") // easy to find
		}
		path, size, ok := save(w, r, folder, name)
		if !ok {
			return
		}
		id, err := a.Store.AddFile(store.File{Way: way, Name: name, Path: path, Kind: kind, Size: size})
		if err != nil {
			os.Remove(path)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		f, _ := a.Store.File(id)
		changed()
		writeJSON(w, fileJSON(f, r))
	})
	mux.HandleFunc("GET /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		f, err := a.Store.File(id)
		if err != nil || f.ID == 0 {
			http.Error(w, "no such file", http.StatusNotFound)
			return
		}
		// The file may have been swapped for a protected one since.
		if level, _ := policy.Check("send_file", map[string]any{"path": f.Path}); level == policy.Never {
			http.Error(w, "this file is protected", http.StatusForbidden)
			return
		}
		data, err := os.Open(f.Path)
		if err != nil {
			http.Error(w, "The file is no longer on the laptop.", http.StatusGone)
			return
		}
		defer data.Close()
		if fromPhone(r) && f.Way != store.FromPhone && f.OpenedAt.IsZero() {
			a.Store.MarkOpened(f.ID)
			changed()
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, f.Name, f.At, data)
	})
	mux.HandleFunc("GET /api/activity", func(w http.ResponseWriter, r *http.Request) {
		files, commands := []any{}, []any{}
		list, _ := a.Store.Files(100)
		for _, f := range list {
			files = append(files, fileJSON(f, r))
		}
		ran, _ := a.Store.Commands(200)
		for _, c := range ran {
			out := map[string]any{"at": c.At, "session": c.Session, "text": c.Text, "status": c.Status}
			if !c.EndedAt.IsZero() {
				out["ended"] = c.EndedAt
			}
			commands = append(commands, out)
		}
		writeJSON(w, map[string]any{"files": files, "commands": commands})
	})

	// Only the laptop itself may send its files and use its microphone and speaker.
	local := func(run http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if fromPhone(r) {
				http.Error(w, "only from the laptop", http.StatusForbidden)
				return
			}
			run(w, r)
		}
	}
	mux.HandleFunc("POST /api/send", local(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Path string }
		if !readJSON(w, r, &in) {
			return
		}
		if level, _ := policy.Check("send_file", map[string]any{"path": in.Path}); level == policy.Never || !filepath.IsAbs(in.Path) {
			http.Error(w, "This file is protected.", http.StatusForbidden)
			return
		}
		how, err := a.SendFile(r.Context(), in.Path, "")
		if err != nil {
			http.Error(w, "Could not send it: "+err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]string{"how": how})
	}))
	var mic sync.Mutex
	mux.HandleFunc("POST /api/listen", local(func(w http.ResponseWriter, r *http.Request) {
		if a.Voice != nil && a.Voice.Awake() || !mic.TryLock() {
			http.Error(w, "Kairo is already listening.", http.StatusConflict)
			return
		}
		defer mic.Unlock()
		cfg := a.Config.Voice
		pcm, err := voice.Record(r.Context(), voice.RecordOptions{WaitStart: 10 * time.Second, MaxLength: 2 * time.Minute, Silence: 2 * time.Second, Threshold: cfg.SilenceLevel, Mic: cfg.Mic})
		text := ""
		if err == nil && pcm != nil {
			text, err = voice.Transcribe(r.Context(), cfg, pcm)
		}
		if err != nil {
			a.Store.Log("error", "speech to text: "+err.Error())
			http.Error(w, "Could not understand the recording: "+err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]string{"text": text})
	}))
	var speaking sync.Mutex
	stop := func() {}
	mux.HandleFunc("POST /api/speak", local(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Text string }
		if !readJSON(w, r, &in) {
			return
		}
		talk, cancel := context.WithCancel(ctx)
		speaking.Lock()
		stop() // a new text, or none, ends the old one
		stop = cancel
		speaking.Unlock()
		defer cancel()
		if text := voice.Spoken(in.Text); text != "" {
			if err := voice.Speak(talk, a.Config.Voice, text); err != nil && talk.Err() == nil {
				a.Store.Log("error", "text to speech: "+err.Error())
				http.Error(w, "Could not read it out loud. Is Piper installed?", http.StatusInternalServerError)
			}
		}
	}))
}

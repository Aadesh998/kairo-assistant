package daemon

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"kairo/internal/app"
	"kairo/internal/chat"
	"kairo/internal/policy"
	"kairo/internal/store"
	"kairo/internal/tools"
	"kairo/internal/voice"
)

// forOwner turns a description written for the model into one for the owner.
var forOwner = strings.NewReplacer("the owner says", "you say", "the owner's", "your", "the owner", "you", "The owner gets", "You get")

// Command is one `kairo ...` command, for the list in the apps.
type Command struct {
	Name  string `json:"name"`
	About string `json:"about"`
}

// Terminal is filled by the cmd package, which knows them.
var Terminal = []Command{}

// maxPreview is how much of a text file the apps show.
const maxPreview = 100 << 10

const maxUpload = 2 << 30

// fromPhone is true for the phone app; the desktop app needs no token.
func fromPhone(r *http.Request) bool { return r.Header.Get("Authorization") != "" }

func fileJSON(f store.File, r *http.Request) map[string]any {
	out := map[string]any{"id": f.ID, "at": f.At, "session": f.Session, "way": f.Way, "name": f.Name, "kind": f.Kind, "size": f.Size}
	if !fromPhone(r) {
		out["path"] = f.Path // the desktop app opens it in place
	}
	if _, err := os.Stat(f.Path); err != nil {
		out["gone"] = true
	}
	if !f.OpenedAt.IsZero() {
		out["opened"] = f.OpenedAt
	}
	return out
}

// save keeps an upload and returns its path.
func save(w http.ResponseWriter, r *http.Request, name string) (path string, size int64, ok bool) {
	path, size, err := app.KeepFile(name, http.MaxBytesReader(w, r.Body, maxUpload))
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &big):
		http.Error(w, "This file is too big. The limit is "+strconv.Itoa(maxUpload>>30)+" GB.", http.StatusRequestEntityTooLarge)
	case err != nil:
		http.Error(w, "Could not save the file.", http.StatusInternalServerError)
	case size == 0:
		http.Error(w, "This file is empty.", http.StatusBadRequest)
	default:
		return path, size, true
	}
	return "", 0, false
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
		way := store.OnLaptop
		if fromPhone(r) {
			way = store.FromPhone
		}
		path, size, ok := save(w, r, name)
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
	// open finds a listed file, or answers why it cannot be shown.
	open := func(w http.ResponseWriter, r *http.Request) (f store.File, data *os.File, ok bool) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		f, err := a.Store.File(id)
		if err != nil || f.ID == 0 {
			http.Error(w, "no such file", http.StatusNotFound)
			return f, nil, false
		}
		// The file may have been swapped for a protected one since.
		if level, _ := policy.Check("send_file", map[string]any{"path": f.Path}); level == policy.Never {
			http.Error(w, "this file is protected", http.StatusForbidden)
			return f, nil, false
		}
		data, err = os.Open(f.Path)
		if err != nil {
			http.Error(w, "Kairo no longer has this file. It deletes files after 30 days.", http.StatusGone)
			return f, nil, false
		}
		return f, data, true
	}
	mux.HandleFunc("GET /api/files/{id}/preview", func(w http.ResponseWriter, r *http.Request) {
		f, data, ok := open(w, r)
		if !ok {
			return
		}
		defer data.Close()
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		path := f.Path
		if tools.IsOffice(f.Name) {
			pdf, err := tools.OfficePDF(ctx, path)
			if err != nil {
				a.Store.Log("error", "preview: "+err.Error())
				text := "This file cannot be shown here. It may be locked with a password or damaged."
				if errors.Is(err, exec.ErrNotFound) {
					text = "To show Office files here, install LibreOffice on the laptop."
				}
				http.Error(w, text, http.StatusUnprocessableEntity)
				return
			}
			path = pdf
		}
		if f.Kind == "pdf" || path != f.Path {
			if page, _ := strconv.ParseInt(r.URL.Query().Get("page"), 10, 64); page > 0 {
				image, err := tools.PDFPage(ctx, path, page)
				if err != nil {
					http.Error(w, "This page cannot be shown.", http.StatusUnprocessableEntity)
					return
				}
				w.Header().Set("Content-Type", "image/png")
				w.Write(image)
				return
			}
			pages, err := tools.PDFPages(ctx, path)
			if err != nil {
				http.Error(w, "This PDF cannot be shown here. It may be locked or damaged.", http.StatusUnprocessableEntity)
				return
			}
			writeJSON(w, map[string]any{"pages": pages})
			return
		}
		start, err := io.ReadAll(io.LimitReader(data, maxPreview+1))
		if err != nil {
			http.Error(w, "Could not read the file.", http.StatusInternalServerError)
			return
		}
		cut := len(start) > maxPreview
		if cut {
			start = start[:maxPreview]
			for i := 0; i < utf8.UTFMax && !utf8.Valid(start); i++ { // the cut may split a letter
				start = start[:len(start)-1]
			}
		}
		out := map[string]any{}
		if utf8.Valid(start) && !bytes.ContainsRune(start, 0) {
			out["text"], out["cut"] = string(start), cut
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		f, data, ok := open(w, r)
		if !ok {
			return
		}
		defer data.Close()
		if fromPhone(r) && !r.URL.Query().Has("view") && f.Way != store.FromPhone && f.OpenedAt.IsZero() {
			a.Store.MarkOpened(f.ID)
			changed()
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, f.Name, f.At, data)
	})
	mux.HandleFunc("POST /api/telegram", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if !readJSON(w, r, &in) {
			return
		}
		if in.On && !a.Notifier.HasTelegram() {
			http.Error(w, "Telegram is not set up. Run on the laptop: kairo channels telegram-setup", http.StatusConflict)
			return
		}
		value := "off"
		if in.On {
			value = "on"
		}
		a.Store.Set(app.TelegramKey, value)
		a.Store.Log("telegram", "turned "+value)
	})
	mux.HandleFunc("GET /api/commands", func(w http.ResponseWriter, r *http.Request) {
		can := []any{}
		for _, t := range a.Agent.Tools.Specs() {
			can = append(can, map[string]any{"name": t.Name, "about": forOwner.Replace(strings.TrimSpace(strings.SplitAfter(t.Description, ". ")[0])), "asks": policy.Default(t.Name) != policy.Safe})
		}
		writeJSON(w, map[string]any{"can": can, "terminal": Terminal})
	})
	mux.HandleFunc("GET /api/activity", func(w http.ResponseWriter, r *http.Request) {
		files, commands := []any{}, []any{}
		list, _ := a.Store.Files(100)
		for _, f := range list {
			files = append(files, fileJSON(f, r))
		}
		ran, _ := a.Store.Commands(200)
		for _, c := range ran {
			out := map[string]any{"at": c.At, "session": c.Session, "text": c.Text, "about": c.About, "status": c.Status}
			if !c.EndedAt.IsZero() {
				out["ended"] = c.EndedAt
			}
			commands = append(commands, out)
		}
		jobs := []any{}
		waiting, _ := a.Store.PendingScheduled()
		failed, _ := a.Store.FailedScheduled(time.Now().AddDate(0, 0, -3))
		for _, j := range append(waiting, failed...) {
			title := j.Title
			if j.Kind == "join" {
				title = "Join " + cmp.Or(j.Title, "a meeting")
			}
			jobs = append(jobs, map[string]any{"id": j.ID, "at": j.RunAt, "title": title, "text": j.Payload, "session": j.Session,
				"repeats": j.Every > 0, "status": j.Status, "problem": j.Problem})
		}
		writeJSON(w, map[string]any{"files": files, "commands": commands, "jobs": jobs})
	})
	mux.HandleFunc("DELETE /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err := a.Store.CancelScheduled(id); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		a.Store.Log("schedule", fmt.Sprintf("job #%d cancelled by you", id))
		a.Events.Publish(chat.Event{Kind: "activity"})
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

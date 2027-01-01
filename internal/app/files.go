package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"kairo/internal/chat"
	"kairo/internal/config"
	"kairo/internal/store"
	"kairo/internal/tools"
)

// keepFiles is how long a file stays in ~/.kairo/files.
const keepFiles = 30 * 24 * time.Hour

func filesDir() string { return config.Path("files") }

// KeepFile saves a file that moves between the devices, under a free name.
func KeepFile(name string, from io.Reader) (path string, size int64, err error) {
	if err := os.MkdirAll(filesDir(), 0o700); err != nil {
		return "", 0, err
	}
	f, err := create(name)
	if err != nil {
		return "", 0, err
	}
	size, err = io.Copy(f, from)
	if err = errors.Join(err, f.Close()); err != nil || size == 0 {
		os.Remove(f.Name())
		return "", 0, err
	}
	return f.Name(), size, nil
}

// create never replaces a file: a second a.pdf becomes a (1).pdf.
func create(name string) (*os.File, error) {
	ext := filepath.Ext(name)
	for i := 0; ; i++ {
		free := name
		if i > 0 {
			free = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		f, err := os.OpenFile(filepath.Join(filesDir(), free), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
}

// CleanFiles deletes what has been in ~/.kairo/files for too long.
func (a *App) CleanFiles(now time.Time) {
	list, err := os.ReadDir(filesDir())
	if err != nil {
		return // no file was ever moved
	}
	removed := 0
	for _, e := range list {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < keepFiles {
			continue
		}
		if err := os.Remove(filepath.Join(filesDir(), e.Name())); err != nil {
			a.Store.Log("error", "file clean-up: "+err.Error())
			continue
		}
		removed++
	}
	if removed > 0 {
		a.Store.Log("files", fmt.Sprintf("deleted from ~/.kairo/files, older than 30 days: %d", removed))
		a.Events.Publish(chat.Event{Kind: "activity"})
	}
}

// SendFile puts a copy of a file in the apps. The phone downloads it only when
// the owner taps it, so the copy must outlive the original.
func (a *App) SendFile(ctx context.Context, path, caption string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file", path)
	}
	name, session := filepath.Base(path), tools.SessionOf(ctx)
	kept, size, err := KeepFile(name, f)
	if err != nil {
		return "", err
	}
	if size == 0 {
		return "", fmt.Errorf("%s is empty", path)
	}
	if _, err := a.Store.AddFile(store.File{Session: session, Way: store.ToPhone, Name: name, Path: kept, Kind: tools.FileKind(name), Size: size}); err != nil {
		os.Remove(kept)
		return "", err
	}
	a.Store.Log("notify", "app: file "+path)
	a.Events.Publish(chat.Event{Kind: "activity"})
	page := session
	if page == "" {
		page = "activity"
	}
	text := "New file. Tap to see it."
	if caption != "" {
		text = caption
	}
	a.Alert(page, name, text)
	if size <= 50<<20 { // Telegram's limit for bots
		a.Notifier.TelegramFile(ctx, kept, name, caption)
	}
	return "sent " + name + " to the Kairo app. A tap there downloads it", nil
}

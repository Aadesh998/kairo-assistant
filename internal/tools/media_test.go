package tools

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kairo/internal/config"
)

func TestReadImage(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	photo := filepath.Join(t.TempDir(), "photo.jpg")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:s=4000x3000", "-frames:v", "1", photo).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	res, err := readMedia(context.Background(), config.Voice{}, photo, 0)
	if err != nil || !bytes.HasPrefix(res.Image, []byte("\x89PNG")) || len(res.Image) > 1<<20 {
		t.Errorf("image = %d bytes, %v", len(res.Image), err)
	}
	if _, err := readMedia(context.Background(), config.Voice{}, photo+".pdf", 0); err == nil {
		t.Error("a missing PDF gave no error")
	}
}

func TestReadText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a")
	for text, want := range map[string]string{
		"hello":                    "hello",
		"PK\x03\x04\x00\x00":       "This is a binary file, it has no text to read.",
		strings.Repeat("x", 30000): strings.Repeat("x", 20000) + "\n...(truncated)",
	} {
		os.WriteFile(path, []byte(text), 0o600)
		if res, err := readText(path); err != nil || res.Text != want {
			t.Errorf("read %.20q = %.60q, %v", text, res.Text, err)
		}
	}
}

package tools

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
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

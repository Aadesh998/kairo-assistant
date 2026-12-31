package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"kairo/internal/config"
	"kairo/internal/voice"
)

var kinds = map[string]string{
	".png": "image", ".jpg": "image", ".jpeg": "image", ".webp": "image", ".gif": "image", ".bmp": "image", ".heic": "image",
	".pdf": "pdf",
	".mp3": "audio", ".m4a": "audio", ".wav": "audio", ".ogg": "audio", ".oga": "audio", ".opus": "audio", ".aac": "audio", ".flac": "audio", ".amr": "audio",
}

// FileKind is image, pdf, audio, or file for everything else.
func FileKind(name string) string {
	if kind := kinds[strings.ToLower(filepath.Ext(name))]; kind != "" {
		return kind
	}
	return "file"
}

// readMedia gives the engine a form of the file it understands.
func readMedia(ctx context.Context, cfg config.Voice, path string, page int64) (Result, error) {
	switch FileKind(path) {
	case "audio":
		text, err := voice.TranscribeFile(ctx, cfg, path)
		if text == "" && err == nil {
			text = "(no speech in this recording)"
		}
		return Result{Text: "Transcript:\n" + limit(text)}, err
	case "image":
		// Phone photos are far bigger than an engine accepts.
		image, err := output(ctx, "ffmpeg", "-nostdin", "-v", "error", "-i", "file:"+path, "-frames:v", "1",
			"-vf", "scale='min(1568,iw)':'min(1568,ih)':force_original_aspect_ratio=decrease", "-f", "image2pipe", "-c:v", "png", "-")
		return Result{Text: "the image " + filepath.Base(path), Image: image}, err
	}
	page = max(page, 1)
	text, err := output(ctx, "pdftotext", "-layout", "-f", strconv.FormatInt(page, 10), path, "-")
	if err != nil {
		return Result{}, err
	}
	if len(bytes.TrimSpace(text)) > 0 {
		var b strings.Builder
		for i, part := range strings.Split(strings.TrimSuffix(string(text), "\f"), "\f") {
			fmt.Fprintf(&b, "--- page %d ---\n%s\n", page+int64(i), part)
		}
		return Result{Text: limit(b.String())}, nil
	}
	// A scan has no text, so show the page itself.
	image, err := output(ctx, "pdftoppm", "-png", "-r", "110", "-f", strconv.FormatInt(page, 10), "-l", strconv.FormatInt(page, 10), path)
	if err == nil && len(image) == 0 {
		err = fmt.Errorf("there is no page %d", page)
	}
	return Result{Text: fmt.Sprintf("page %d as a picture: this PDF has no text from here on. Ask for the next page with page.", page), Image: image}, err
}

func limit(text string) string {
	if len(text) > 20000 {
		return strings.ToValidUTF8(text[:20000], "") + "\n...(truncated; for a PDF, read on with page)"
	}
	return text
}

func output(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		return nil, fmt.Errorf("%s: %s", name, bytes.TrimSpace(failed.Stderr))
	}
	return out, err
}

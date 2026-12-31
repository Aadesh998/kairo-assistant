package voice

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"kairo/internal/config"
)

var whisperTags = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)`)

// Transcribe turns speech into text with whisper.cpp, on this computer.
func Transcribe(ctx context.Context, cfg config.Voice, pcm []byte) (string, error) {
	f, err := os.CreateTemp(config.Home(), "speech-*.wav")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	f.Write(WAV(pcm, sampleRate))
	f.Close()
	return whisper(ctx, cfg, f.Name())
}

// TranscribeFile does the same for a recording in any format ffmpeg reads.
func TranscribeFile(ctx context.Context, cfg config.Voice, path string) (string, error) {
	f, err := os.CreateTemp(config.Home(), "speech-*.wav")
	if err != nil {
		return "", err
	}
	f.Close()
	defer os.Remove(f.Name())
	out, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-y", "-i", "file:"+path, "-vn", "-ar", "16000", "-ac", "1", f.Name()).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("cannot read this audio: %w %s", err, bytes.TrimSpace(out))
	}
	return whisper(ctx, cfg, f.Name())
}

func whisper(ctx context.Context, cfg config.Voice, wav string) (string, error) {
	out, err := exec.CommandContext(ctx, cfg.WhisperBin,
		"-m", cfg.WhisperModel, "-f", wav, "-l", cfg.Language, "-nt", "-np").Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w", cfg.WhisperBin, err)
	}
	text := whisperTags.ReplaceAllString(string(out), " ")
	return strings.Join(strings.Fields(text), " "), nil
}

package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"kairo/internal/config"
)

// office maps file types to the LibreOffice program that draws them.
var office = map[string]string{
	".doc": "writer", ".docx": "writer", ".odt": "writer", ".rtf": "writer",
	".xls": "calc", ".xlsx": "calc", ".xlsm": "calc", ".ods": "calc",
	".ppt": "impress", ".pptx": "impress", ".odp": "impress",
}

func IsOffice(path string) bool { return office[strings.ToLower(filepath.Ext(path))] != "" }

const (
	maxSide      = 4000 // points; a longer sheet is split into normal pages
	keepPreviews = 24 * time.Hour
)

var (
	converting sync.Mutex // LibreOffice runs once per profile
	pageSize   = regexp.MustCompile(`(?m)^Page\s+\d+ size:\s+([\d.]+) x ([\d.]+)`)
)

// OfficePDF turns a Word, Excel or PowerPoint file into a PDF with its
// pictures, and returns its path. It is kept for a day.
func OfficePDF(ctx context.Context, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	dir := config.Path("previews")
	key := sha256.Sum256(fmt.Appendf(nil, "%s\n%d\n%d", path, info.Size(), info.ModTime().UnixNano()))
	out := filepath.Join(dir, fmt.Sprintf("%x.pdf", key[:12]))
	converting.Lock()
	defer converting.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err // nobody waits for it any more
	}
	old, _ := filepath.Glob(filepath.Join(dir, "*.pdf"))
	for _, p := range old {
		if i, err := os.Stat(p); err == nil && time.Since(i.ModTime()) > keepPreviews {
			os.Remove(p)
		}
	}
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(dir, "work-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	kind := office[strings.ToLower(filepath.Ext(path))]
	made, err := convert(ctx, path, work, kind, true)
	if err == nil && kind == "calc" && tooLong(ctx, made) {
		made, err = convert(ctx, path, work, kind, false)
	}
	if err != nil {
		return "", err
	}
	return out, os.Rename(made, out)
}

func convert(ctx context.Context, path, work, kind string, wholeSheets bool) (string, error) {
	to := "pdf:" + kind + "_pdf_Export"
	if kind == "calc" && wholeSheets {
		to += `:{"SinglePageSheets":{"type":"boolean","value":"true"}}`
	}
	cmd := exec.CommandContext(ctx, "soffice", "-env:UserInstallation=file://"+config.Path("previews/profile"),
		"--headless", "--norestore", "--convert-to", to, "--outdir", work, path)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // soffice starts a second program
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	text, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("soffice: %w: %s", err, bytes.TrimSpace(text))
	}
	made := filepath.Join(work, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+".pdf")
	if _, err := os.Stat(made); err != nil { // it reports a broken file only in words
		return "", errors.New("soffice could not read it: " + string(bytes.TrimSpace(text)))
	}
	return made, nil
}

func tooLong(ctx context.Context, pdf string) bool {
	info, _ := output(ctx, "pdfinfo", "-f", "1", "-l", "500", pdf)
	for _, m := range pageSize.FindAllSubmatch(info, -1) {
		for _, side := range m[1:] {
			if n, _ := strconv.ParseFloat(string(side), 64); n > maxSide {
				return true
			}
		}
	}
	return false
}

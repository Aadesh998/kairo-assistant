package tools

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"kairo/internal/config"
)

func fileTools(speech config.Voice) []Tool {
	return []Tool{
		{
			Name:        "read_file",
			Description: "Read a file. An image is shown to you, a PDF gives its text (or a picture of the page if it is a scan), audio gives its transcript.",
			Params:      map[string]any{"path": prop("string", "File path, ~ allowed"), "page": prop("integer", "For a PDF: the page to start from, default 1")},
			Required:    []string{"path"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				path := config.Expand(str(in, "path"))
				if FileKind(path) != "file" {
					return readMedia(ctx, speech, path, num(in, "page"))
				}
				return readText(path)
			},
		},
		{
			Name:        "list_dir",
			Description: "List files in a directory.",
			Params:      map[string]any{"path": prop("string", "Directory path, ~ allowed")},
			Required:    []string{"path"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				entries, err := os.ReadDir(config.Expand(str(in, "path")))
				if err != nil {
					return Result{}, err
				}
				var lines []string
				for _, e := range entries {
					name := e.Name()
					if e.IsDir() {
						name += "/"
					}
					lines = append(lines, name)
				}
				return Result{Text: fmt.Sprintf("%d entries\n%s", len(lines), strings.Join(lines, "\n"))}, nil
			},
		},
	}
}

// readText reads the start of a text file, whatever the size of the file.
func readText(path string) (Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 20001))
	if err != nil {
		return Result{}, err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return Result{Text: "This is a binary file, it has no text to read."}, nil
	}
	if len(data) > 20000 {
		return Result{Text: strings.ToValidUTF8(string(data[:20000]), "") + "\n...(truncated)"}, nil
	}
	return Result{Text: string(data)}, nil
}

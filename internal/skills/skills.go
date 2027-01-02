package skills

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"kairo/internal/config"
)

type Skill struct {
	Name        string
	Description string
	Path        string
	Listed      bool // shown in every request, the others only when searched
}

type Library struct {
	list []Skill
}

func Load(cfg config.Skills) *Library {
	lib := &Library{}
	seen := map[string]bool{}
	for _, dir := range cfg.Paths {
		dir = config.Expand(dir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			listed := len(cfg.Allow) == 0 || slices.Contains(cfg.Allow, name)
			if seen[name] || slices.Contains(cfg.Deny, name) || !listed && !cfg.All {
				continue
			}
			path := filepath.Join(dir, name, "SKILL.md")
			description, ok := readDescription(path)
			if !ok {
				continue
			}
			seen[name] = true
			lib.list = append(lib.list, Skill{Name: name, Description: description, Path: path, Listed: listed})
		}
	}
	return lib
}

func (l *Library) Index() string {
	var b strings.Builder
	hidden := 0
	for _, s := range l.list {
		if !s.Listed {
			hidden++
			continue
		}
		b.WriteString(s.line())
	}
	if hidden > 0 {
		fmt.Fprintf(&b, "%d more skills, for example for programming languages, testing, security, databases, networks and design: call use_skill with a few words to search them.\n", hidden)
	}
	return b.String()
}

func (s Skill) line() string {
	description := []rune(s.Description)
	if len(description) > 220 {
		description = append(description[:220], '…')
	}
	return "- " + s.Name + ": " + string(description) + "\n"
}

var word = regexp.MustCompile(`[\pL\d+#]{2,}`)

// Find lists the skills that fit some words, best first.
func (l *Library) Find(text string) string {
	type hit struct {
		skill Skill
		score float64
	}
	lower := make([]string, len(l.list))
	for i, s := range l.list {
		lower[i] = " " + strings.Join(word.FindAllString(strings.ToLower(s.Name+" "+s.Description), -1), " ") + " "
	}
	scores := make([]float64, len(l.list))
	for _, w := range word.FindAllString(strings.ToLower(text), 12) {
		if len(w) > 4 {
			w = strings.TrimSuffix(w, "s")
		}
		var found []int
		for i := range l.list {
			if strings.Contains(lower[i], " "+w+" ") || len(w) > 3 && strings.Contains(lower[i], " "+w) {
				found = append(found, i)
			}
		}
		for _, i := range found { // a rare word says more than a common one
			value := 1 / float64(len(found))
			if strings.Contains(l.list[i].Name, w) {
				value *= 3
			}
			scores[i] += value + .01
		}
	}
	var hits []hit
	for i, s := range l.list {
		if scores[i] > 0 {
			hits = append(hits, hit{s, scores[i]})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	var b strings.Builder
	for _, h := range hits[:min(8, len(hits))] {
		b.WriteString(h.skill.line())
	}
	return b.String()
}

func (l *Library) Body(name string) (string, error) {
	for _, s := range l.list {
		if s.Name == name {
			data, err := os.ReadFile(s.Path)
			return "Files of this skill are in " + filepath.Dir(s.Path) + "\n\n" + string(data), err
		}
	}
	return "", errors.New("no skill named " + name)
}

func readDescription(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	inFront := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "---" {
			if inFront {
				break
			}
			inFront = true
			continue
		}
		if inFront && strings.HasPrefix(line, "description:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "description:"))
			value = strings.Trim(value, `"'`)
			if strings.Trim(value, ">|-") == "" { // the text is on the next, indented lines
				value = ""
				for scanner.Scan() && strings.HasPrefix(scanner.Text(), " ") {
					value = strings.TrimSpace(value + " " + strings.TrimSpace(scanner.Text()))
				}
			}
			return value, true
		}
	}
	return "", false
}

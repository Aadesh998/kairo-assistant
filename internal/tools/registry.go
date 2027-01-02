package tools

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"time"

	"kairo/internal/calendar"
	"kairo/internal/config"
	"kairo/internal/mcp"
	"kairo/internal/policy"
	"kairo/internal/skills"
	"kairo/internal/store"
)

// Why is the extra argument in which Kairo explains an action to the owner.
const Why = "why"

type Result struct {
	Text   string
	Image  []byte // PNG
	Failed bool   // it ran, but did not succeed
}

type Tool struct {
	Name        string
	Description string
	Params      map[string]any
	Required    []string
	Run         func(ctx context.Context, in map[string]any) (Result, error)
}

type Deps struct {
	Config   *config.Config
	Store    *store.Store
	Calendar *calendar.Client
	Notify   func(text string)
	Post     func(session, text string) // puts a finished background job in its chat
	StopJobs func() int
	Skills   *skills.Library
	SendFile func(ctx context.Context, path, caption string) (string, error)
}

type Registry struct {
	tools map[string]Tool
	order []string
}

func New(d Deps) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range shellTools() {
		r.Add(t)
	}
	for _, t := range fileTools(d.Config.Voice) {
		r.Add(t)
	}
	for _, t := range appTools(d.Config.Browser) {
		r.Add(t)
	}
	for _, t := range windowTools() {
		r.Add(t)
	}
	for _, t := range keyboardTools() {
		r.Add(t)
	}
	for _, t := range screenTools() {
		r.Add(t)
	}
	for _, t := range browserTools(d.Config.Browser) {
		r.Add(t)
	}
	for _, t := range taskTools(d.Store) {
		r.Add(t)
	}
	for _, t := range habitTools(d.Store) {
		r.Add(t)
	}
	for _, t := range fileSendTools(d.SendFile) {
		r.Add(t)
	}
	for _, t := range skillTools(d.Skills) {
		r.Add(t)
	}
	for _, t := range scheduleTools(d.Store, d.StopJobs) {
		r.Add(t)
	}
	for _, t := range delegateTools(d.Config, d.Store, d.Skills, d.Notify, d.Post) {
		r.Add(t)
	}
	for _, t := range calendarTools(d.Store, d.Calendar) {
		r.Add(t)
	}
	for _, t := range mailTools(d.Store) {
		r.Add(t)
	}
	for _, t := range memoryTools(d.Store, d.Notify) {
		r.Add(t)
	}
	return r
}

func (r *Registry) Add(t Tool) {
	r.tools[t.Name] = t
	r.order = append(r.order, t.Name)
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

func (r *Registry) Specs() []mcp.Tool {
	var specs []mcp.Tool
	for _, name := range r.order {
		t := r.tools[name]
		params, required := t.Params, t.Required
		if policy.Default(name) != policy.Safe {
			params = maps.Clone(params)
			params[Why] = prop("string", "What this does and why, for the owner, who decides on it and does not read code. One or two short sentences in plain words, no code, paths or technical terms. Say honestly if it changes, sends or deletes something, or that it only looks. Example: 'Check whether your training build has finished. This only reads, it changes nothing.'")
			required = append(slices.Clone(required), Why)
		}
		schema := map[string]any{"type": "object", "properties": params}
		if len(required) > 0 {
			schema["required"] = required
		}
		specs = append(specs, mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	return specs
}

func prop(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func str(in map[string]any, key string) string {
	v, _ := in[key].(string)
	return v
}

func num(in map[string]any, key string) int64 {
	v, _ := in[key].(float64)
	return int64(v)
}

func run(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if len(text) > 8000 {
		text = text[:8000] + "\n...(truncated)"
	}
	if err != nil {
		return text, fmt.Errorf("%v: %s", err, text)
	}
	return text, nil
}

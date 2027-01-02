package tools

import (
	"context"

	"kairo/internal/skills"
)

func skillTools(lib *skills.Library) []Tool {
	return []Tool{
		{
			Name:        "use_skill",
			Description: "Use one of the skills. With its exact name this loads its full instructions: follow them within your guardrails. With a few words instead it searches all skills.",
			Params:      map[string]any{"name": prop("string", "Exact skill name, or a few words to search, for example: go testing")},
			Required:    []string{"name"},
			Run: func(ctx context.Context, in map[string]any) (Result, error) {
				name := str(in, "name")
				body, err := lib.Body(name)
				if err == nil {
					return Result{Text: body}, nil
				}
				if found := lib.Find(name); found != "" {
					return Result{Text: "Load one of these by its exact name, if it fits:\n" + found}, nil
				}
				return Result{}, err
			},
		},
	}
}

package tools

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// How one run of a job ended.
const (
	JobDone      = "done"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
	JobAgain     = "again" // not finished, so it runs again later
)

// Job is one run of a scheduled instruction.
type Job struct {
	ID    int64
	Every time.Duration // zero for a job that runs once

	mu      sync.Mutex
	allowed []string // programs the owner said yes to in this job
	state   string
	problem string
	denied  string
}

func NewJob(id int64, every time.Duration, allowed []string) *Job {
	return &Job{ID: id, Every: every, allowed: allowed}
}

// anyYes marks a job whose owner allowed a command that only reads.
const anyYes = "reading"

// Allow remembers the programs of a command the owner said yes to.
func (j *Job) Allow(programs []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, p := range append([]string{anyYes}, programs...) {
		if !slices.Contains(j.allowed, p) {
			j.allowed = append(j.allowed, p)
		}
	}
}

func (j *Job) Allows(programs []string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.allowed) > 0 && !slices.ContainsFunc(programs, func(p string) bool { return !slices.Contains(j.allowed, p) })
}

func (j *Job) Allowed() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.allowed)
}

// Deny notes a step the owner did not allow.
func (j *Job) Deny(reason string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.denied = reason
}

// End sets the outcome: JobDone, JobFailed or JobCancelled.
func (j *Job) End(state, problem string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state, j.problem = state, problem
}

// Outcome is how the run ended, and what went wrong when it failed.
func (j *Job) Outcome() (state, problem string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	switch {
	case j.state != "":
		return j.state, j.problem
	case j.denied != "":
		return JobFailed, j.denied
	case j.Every > 0:
		return JobAgain, ""
	}
	return JobDone, ""
}

type jobKey struct{}

func WithJob(ctx context.Context, j *Job) context.Context {
	return context.WithValue(ctx, jobKey{}, j)
}

func jobOf(ctx context.Context) *Job {
	j, _ := ctx.Value(jobKey{}).(*Job)
	return j
}

var finishJob = Tool{
	Name:        "finish_job",
	Description: "End the scheduled job you are running now. Use 'done' when what it waits for is complete, 'failed' when it cannot work or what it watches has failed. It then never runs again.",
	Params: map[string]any{
		"result": map[string]any{"type": "string", "enum": []string{JobDone, JobFailed}},
		"reason": prop("string", "For 'failed': what went wrong, in one plain sentence for the owner"),
	},
	Required: []string{"result"},
	Run: func(ctx context.Context, in map[string]any) (Result, error) {
		j, state := jobOf(ctx), str(in, "result")
		switch {
		case j == nil:
			return Result{}, errors.New("no scheduled job is running here")
		case state != JobDone && state != JobFailed:
			return Result{}, errors.New("result must be done or failed")
		}
		j.End(state, cmp.Or(strings.Join(strings.Fields(str(in, "reason")), " "), "Kairo did not say why."))
		return Result{Text: "the job ends after your answer"}, nil
	},
}

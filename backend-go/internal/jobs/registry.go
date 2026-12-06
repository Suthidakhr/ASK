package jobs

import (
	"context"
	"fmt"
)

// Registry maps each job kind to its handler (≈ a Spring Map<String, Handler>
// of beans, filled by hand in main.go). Register everything before any
// Runner starts: Register is not safe for concurrent use with Handle.
type Registry struct{ handlers map[Kind]Handler }

func NewRegistry() *Registry {
	return &Registry{handlers: map[Kind]Handler{}}
}

// Register sets k's handler. An unknown kind, a nil handler or a second
// registration of the same kind is an error.
func (g *Registry) Register(k Kind, h Handler) error {
	if _, ok := LaneOf(k); !ok {
		return fmt.Errorf("jobs: register %q: unknown kind", k)
	}
	if h == nil {
		return fmt.Errorf("jobs: register %s: nil handler", k)
	}
	if _, dup := g.handlers[k]; dup {
		return fmt.Errorf("jobs: register %s: already registered", k)
	}
	g.handlers[k] = h
	return nil
}

// Handle is a Handler (pass the method value reg.Handle to a Runner): it runs
// the job's registered handler. A kind with none is Permanent; Finish logs
// the "job dead" line, so nothing is logged here.
func (g *Registry) Handle(ctx context.Context, job Job) Result {
	h, ok := g.handlers[job.Kind]
	if !ok {
		return Permanent(fmt.Errorf("jobs: no handler registered for kind %q", job.Kind))
	}
	return h(ctx, job)
}

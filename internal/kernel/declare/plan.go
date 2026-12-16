package declare

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pandokos/pandokos/internal/kernel/adminapi"
)

// Call is the call that carries one change out.
type Call func(ctx context.Context, c *adminapi.Client) error

// Planner is what the steps of the sections add the lines of a plan to. A step that needs an ID that an
// earlier step knows (the service accounts a rule names, the models a grant names) finds it by name in Ref.
type Planner struct {
	Target  Target
	Doc     *Document
	now     time.Time
	refs    map[string]map[string]string
	changes []Change
	opts    Options
}

// Now is the instant the plan is made at: a price version that begins before it is not created.
func (p *Planner) Now() time.Time { return p.now }

// Options are the options the plan is made with.
func (p *Planner) Options() Options { return p.opts }

// Ref is the IDs of one kind of resource by name: what exists, and what a create made. The kinds are those
// the sections agree on: tenant, model, serviceAccount, platformIssuer, tokenIssuer, mapping.
func (p *Planner) Ref(kind string) map[string]string {
	m, ok := p.refs[kind]
	if !ok {
		m = map[string]string{}
		p.refs[kind] = m
	}
	return m
}

// Add adds a line: action is create, update, conflict, skipped or not in document; run is the call that
// carries it out, nil for a line that changes nothing.
func (p *Planner) Add(action, resource, detail string, run Call) {
	p.changes = append(p.changes, Change{Action: action, Resource: resource, Detail: detail, run: run})
}

// Create adds the line of a resource the call creates.
func (p *Planner) Create(resource string, run Call) { p.Add("create", resource, "", run) }

// Update adds the line of a resource the call updates; detail names what changes.
func (p *Planner) Update(resource, detail string, run Call) {
	p.Add("update", resource, detail, run)
}

// Conflict adds the line of what the document asks and the API cannot do.
func (p *Planner) Conflict(resource, detail string) { p.Add("conflict", resource, detail, nil) }

// NotInDocument adds the line of what exists and the document leaves out.
func (p *Planner) NotInDocument(resource string) { p.Add("not in document", resource, "", nil) }

// Diff compares doc with the current state of target by natural key and returns the plan: what is
// absent is created, a mutable field that differs is updated, an immutable one is a conflict,
// price versions are only added, and what exists but is not in the document is reported. It makes
// no call that changes anything.
func (d *Declarer) Diff(ctx context.Context, c *adminapi.Client, target Target, doc *Document, opts ...Options) (Plan, error) {
	if err := doc.Validate(target); err != nil {
		return Plan{}, err
	}
	p := &Planner{Target: target, Doc: doc, now: time.Now().UTC(), refs: map[string]map[string]string{}}
	if len(opts) > 0 {
		p.opts = opts[0]
	}
	kind := target.kind()
	st := &State{Doc: doc, target: target.Tenant, org: target.Organization}
	secs := d.of(kind)
	for _, s := range secs {
		if s.Read != nil {
			if err := s.Read(ctx, c, st); err != nil {
				return Plan{}, err
			}
		}
	}
	if target.Platform {
		for _, t := range st.Tenants() {
			p.Ref("tenant")[t.Name] = t.ID
		}
	}
	type run struct {
		order int
		plan  func(*Planner, *State, any) error
		v     any
	}
	var steps []run
	for _, s := range secs {
		for _, step := range s.Steps {
			if step.Plan != nil {
				steps = append(steps, run{step.Order, step.Plan, doc.member(s)})
			}
		}
	}
	slices.SortStableFunc(steps, func(a, b run) int { return a.order - b.order })
	for _, r := range steps {
		if err := r.plan(p, st, r.v); err != nil {
			return Plan{}, err
		}
	}
	return Plan{Target: target, Changes: p.changes, refs: p.refs, opts: p.opts}, nil
}

// Preview is the result of the plan as it stands, with no call made: what a dry run prints.
func (p Plan) Preview() Result {
	var r Result
	for _, ch := range p.Changes {
		r.count(ch, ch.run != nil)
	}
	return r
}

func (r *Result) count(ch Change, done bool) {
	switch {
	case ch.Action == "conflict":
		r.Conflicts++
	case ch.Action == "not in document", ch.alone:
		r.LeftAlone++
	case done:
		r.Changes++
	}
	r.Lines = append(r.Lines, ch.Line())
}

// Apply carries the plan out through the client in its order and stops at the first failed call;
// what was done before it is in the result.
func (p Plan) Apply(ctx context.Context, c *adminapi.Client) (Result, error) {
	var r Result
	for _, ch := range p.Changes {
		if ch.run != nil {
			if err := ch.run(ctx, c); err != nil {
				return r, fmt.Errorf("%s %s: %w", ch.Action, ch.Resource, err)
			}
		}
		r.count(ch, true)
	}
	return r, nil
}

// NewSecrets lists the names under which the plan hands a signing secret to the sink (those of the event
// destinations and of the event webhook it creates), so that the caller can see before any call that the files
// for them are free.
func (p Plan) NewSecrets() []string {
	var out []string
	for _, ch := range p.Changes {
		if ch.Action != "create" || ch.run == nil {
			continue
		}
		switch {
		case strings.HasPrefix(ch.Resource, "event_destination "):
			out = append(out, secretDestination+strings.TrimPrefix(ch.Resource, "event_destination "))
		case ch.Resource == "event_webhook":
			out = append(out, secretWebhook)
		}
	}
	return out
}

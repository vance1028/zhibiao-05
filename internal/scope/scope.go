// Package scope carries the terms a query runs under on the caller's context.
//
// The scope says whose rows a query may read, which span it covers, and whether
// the caller may see raw rows at all. It is put on the context under a key of a
// type declared in this package and nowhere else, and it is read back under that
// same key. That matters twice over: context.Value matches a key by its dynamic
// type as well as its value, so a plain string key and a key of our own type never
// find each other even when the text is identical; and a plain string key is
// something any other package could pick too, which would let one layer read
// another layer's value as if it were its own.
package scope

import (
	"context"
	"time"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/window"
)

// key is the type the scope is filed under on a context.
//
// It is unexported and declared only here, so nothing outside this package can
// name it and no other key can collide with it.
type key struct{}

// Scope is the terms a query runs under.
type Scope struct {
	// TenantID is whose rows the query may read; empty means the query is not
	// scoped to anybody and must be refused.
	TenantID string `json:"tenant_id"`
	// Span is the range of instants the query covers.
	Span window.Span `json:"span"`
	// RawRows reports whether the caller may see raw rows rather than only figures.
	RawRows bool `json:"raw_rows"`
	// Actor is who is asking, for the books.
	Actor string `json:"actor"`
}

// Valid reports whether a scope is fit to run a query under.
func (s Scope) Valid() bool {
	if s.TenantID == "" || s.Actor == "" {
		return false
	}
	return s.Span.To.After(s.Span.From)
}

// Of builds a scope for one tenant over one span.
func Of(tenantID string, span window.Span, actor string, rawRows bool) (Scope, error) {
	if tenantID == "" {
		return Scope{}, errs.New(errs.CodeNoScope, "a scope with no tenant")
	}
	if actor == "" {
		return Scope{}, errs.New(errs.CodeNoScope, "a scope with nobody asking")
	}
	if !span.To.After(span.From) {
		return Scope{}, errs.New(errs.CodeBadRequest,
			"a scope from %s to %s", model.Stamp(span.From), model.Stamp(span.To))
	}
	return Scope{TenantID: tenantID, Span: span, RawRows: rawRows, Actor: actor}, nil
}

// OfDay builds a scope covering one whole day.
func OfDay(tenantID string, day time.Time, actor string, rawRows bool) (Scope, error) {
	return Of(tenantID, window.DaySpan(day), actor, rawRows)
}

// With puts a scope on a context.
//
// The key is the one declared in this package, which is what Read looks under.
func With(ctx context.Context, s Scope) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, key{}, s)
}

// Read takes the scope back off a context.
//
// It looks under the same key With filed it under; anything else on the context,
// however it is named, is not the scope.
func Read(ctx context.Context) (Scope, error) {
	if ctx == nil {
		return Scope{}, errs.New(errs.CodeNoScope, "no context to read a scope from")
	}
	held, ok := ctx.Value(key{}).(Scope)
	if !ok {
		return Scope{}, errs.New(errs.CodeNoScope, "the context carries no scope")
	}
	if !held.Valid() {
		return Scope{}, errs.New(errs.CodeNoScope,
			"the scope on the context names tenant %q and actor %q", held.TenantID, held.Actor)
	}
	return held, nil
}

// Carried reports whether a context carries a scope at all.
func Carried(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(key{}).(Scope)
	return ok
}

// Narrow hands back a scope covering a shorter span inside the one it has.
func (s Scope) Narrow(span window.Span) (Scope, error) {
	if !s.Valid() {
		return Scope{}, errs.New(errs.CodeNoScope, "a scope that is not fit to narrow")
	}
	if span.From.Before(s.Span.From) || span.To.After(s.Span.To) {
		return Scope{}, errs.New(errs.CodeOutOfWindow,
			"a span from %s to %s is outside the scope from %s to %s",
			model.Stamp(span.From), model.Stamp(span.To),
			model.Stamp(s.Span.From), model.Stamp(s.Span.To))
	}
	out := s
	out.Span = span
	return out, nil
}

// Allows reports whether a row belongs to the tenant the scope names.
func (s Scope) Allows(tenantID string) bool {
	return s.TenantID != "" && s.TenantID == tenantID
}

// Keep hands back only the rows the scope allows and that fall in its span.
func (s Scope) Keep(events []model.Event) []model.Event {
	out := make([]model.Event, 0, len(events))
	for _, event := range events {
		if !s.Allows(event.TenantID) {
			continue
		}
		if !s.Span.Holds(event.At) {
			continue
		}
		out = append(out, event)
	}
	return out
}

// Label prints the scope the way the console does.
func (s Scope) Label() string {
	return s.TenantID + " " + model.Stamp(s.Span.From) + "~" + model.Stamp(s.Span.To)
}

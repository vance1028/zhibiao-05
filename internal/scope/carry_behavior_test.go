package scope_test

import (
	"context"
	"testing"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/scope"
	"zhibiao/internal/window"
)

func span() window.Span {
	return window.Span{
		From: model.At(2026, 8, 15, 0, 0),
		To:   model.At(2026, 8, 17, 0, 0),
	}
}

func built(t *testing.T) scope.Scope {
	t.Helper()
	held, err := scope.Of("T-001", span(), "console", true)
	if err != nil {
		t.Fatalf("build a scope: %v", err)
	}
	return held
}

// TestCarryPutsAScopeOnAContextAndTakesItBack is the plain statement of what this
// package promises: what With files, Read finds.
func TestCarryPutsAScopeOnAContextAndTakesItBack(t *testing.T) {
	want := built(t)
	ctx := scope.With(context.Background(), want)

	if !scope.Carried(ctx) {
		t.Error("the context does not carry a scope at all")
	}
	got, err := scope.Read(ctx)
	if err != nil {
		t.Fatalf("read the scope back: %v", err)
	}
	if got.TenantID != want.TenantID {
		t.Errorf("the scope came back for tenant %q, want %q", got.TenantID, want.TenantID)
	}
	if got.Actor != want.Actor {
		t.Errorf("the scope came back for actor %q, want %q", got.Actor, want.Actor)
	}
	if !got.Span.From.Equal(want.Span.From) || !got.Span.To.Equal(want.Span.To) {
		t.Errorf("the scope came back covering %s~%s, want %s~%s",
			model.Stamp(got.Span.From), model.Stamp(got.Span.To),
			model.Stamp(want.Span.From), model.Stamp(want.Span.To))
	}
	if got.RawRows != want.RawRows {
		t.Errorf("the scope came back with raw rows %v, want %v", got.RawRows, want.RawRows)
	}
}

func TestCarryIsNotReachableUnderAPlainName(t *testing.T) {
	// The key the scope is filed under is a type declared in this package, so no
	// plain name reaches it. That is what stops another layer reading this layer's
	// value as if it were its own.
	ctx := scope.With(context.Background(), built(t))
	for _, name := range []string{"scope", "Scope", "tenant", "zhibiao.scope"} {
		if held := ctx.Value(name); held != nil {
			t.Errorf("the scope is reachable under the plain name %q as %v", name, held)
		}
	}
}

func TestCarryIsNotConfusedByAPlainName(t *testing.T) {
	// Another layer files something of its own under a plain name that reads like
	// ours. Reading the scope must not pick that up.
	ctx := context.WithValue(context.Background(), "scope", "someone else's value")
	if scope.Carried(ctx) {
		t.Error("a plain name on the context was taken for a scope")
	}
	if _, err := scope.Read(ctx); err == nil {
		t.Error("a plain name on the context was read as a scope")
	} else if got := errs.CodeOf(err); got != errs.CodeNoScope {
		t.Errorf("reading it gave %q, want %q", got, errs.CodeNoScope)
	}

	// And with the real scope on top, the real one is what comes back.
	ctx = scope.With(ctx, built(t))
	got, err := scope.Read(ctx)
	if err != nil {
		t.Fatalf("read the scope back: %v", err)
	}
	if got.TenantID != "T-001" {
		t.Errorf("the scope came back for tenant %q, want T-001", got.TenantID)
	}
}

func TestCarryThroughLayers(t *testing.T) {
	// A scope survives whatever else the layers above and below put on the context.
	ctx := context.WithValue(context.Background(), "trace", "abc")
	ctx = scope.With(ctx, built(t))
	ctx = context.WithValue(ctx, "shard", "SH-2")
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	got, err := scope.Read(ctx)
	if err != nil {
		t.Fatalf("read the scope back through the layers: %v", err)
	}
	if got.TenantID != "T-001" || got.Actor != "console" {
		t.Errorf("the scope came back as %+v", got)
	}
}

func TestCarryOfTwoScopesInTurn(t *testing.T) {
	first := built(t)
	second, err := scope.Of("T-002", span(), "api", false)
	if err != nil {
		t.Fatalf("build the second scope: %v", err)
	}

	ctx := scope.With(context.Background(), first)
	inner := scope.With(ctx, second)

	got, err := scope.Read(inner)
	if err != nil {
		t.Fatalf("read the inner scope: %v", err)
	}
	if got.TenantID != "T-002" {
		t.Errorf("the inner scope is for %q, want T-002", got.TenantID)
	}

	back, err := scope.Read(ctx)
	if err != nil {
		t.Fatalf("read the outer scope: %v", err)
	}
	if back.TenantID != "T-001" {
		t.Errorf("the outer scope is for %q, want T-001", back.TenantID)
	}
}

func TestCarryOfANarrowedScope(t *testing.T) {
	held := built(t)
	narrow, err := held.Narrow(window.DaySpan(model.At(2026, 8, 16, 14, 0)))
	if err != nil {
		t.Fatalf("narrow the scope: %v", err)
	}

	got, err := scope.Read(scope.With(context.Background(), narrow))
	if err != nil {
		t.Fatalf("read the narrowed scope back: %v", err)
	}
	if stamp := model.Stamp(got.Span.From); stamp != "2026-08-16 00:00" {
		t.Errorf("the narrowed scope opens at %s, want 2026-08-16 00:00", stamp)
	}
	if got.TenantID != "T-001" {
		t.Errorf("narrowing lost the tenant: %q", got.TenantID)
	}
}

func TestCarryOfABareContext(t *testing.T) {
	if scope.Carried(context.Background()) {
		t.Error("a bare context carries a scope")
	}
	if _, err := scope.Read(context.Background()); err == nil {
		t.Error("a bare context was read as a scope")
	} else if got := errs.CodeOf(err); got != errs.CodeNoScope {
		t.Errorf("reading a bare context gave %q, want %q", got, errs.CodeNoScope)
	}
	//lint:ignore SA1012 a nil context is exactly what this checks
	if _, err := scope.Read(nil); err == nil {
		t.Error("no context at all was read as a scope")
	}
}

func TestCarryRefusesAScopeThatIsNotFit(t *testing.T) {
	// A scope that names nobody must not survive a round trip either.
	ctx := scope.With(context.Background(), scope.Scope{})
	if _, err := scope.Read(ctx); err == nil {
		t.Error("a scope naming no tenant was read back as fit to use")
	}
}

func TestScopeIsBuiltCorrectly(t *testing.T) {
	// The control: building, checking and using a scope is a separate matter from
	// carrying it on a context, and it all has to keep working.
	held := built(t)
	if !held.Valid() {
		t.Error("a freshly built scope is not fit to use")
	}
	if !held.Allows("T-001") {
		t.Error("the scope does not allow its own tenant")
	}
	if held.Allows("T-002") {
		t.Error("the scope allows another tenant")
	}
	if got := held.Label(); got != "T-001 2026-08-15 00:00~2026-08-17 00:00" {
		t.Errorf("the scope prints as %q", got)
	}

	events := []model.Event{
		{ID: "E-01", TenantID: "T-001", At: model.At(2026, 8, 16, 9, 0)},
		{ID: "E-02", TenantID: "T-002", At: model.At(2026, 8, 16, 9, 0)},
		{ID: "E-03", TenantID: "T-001", At: model.At(2026, 8, 14, 9, 0)},
		{ID: "E-04", TenantID: "T-001", At: model.At(2026, 8, 16, 3, 0)},
	}
	kept := held.Keep(events)
	if len(kept) != 2 {
		t.Fatalf("the scope kept %d row(s), want 2", len(kept))
	}
	if kept[0].ID != "E-01" || kept[1].ID != "E-04" {
		t.Errorf("the scope kept %s and %s, want E-01 and E-04", kept[0].ID, kept[1].ID)
	}
}

func TestScopeRefusals(t *testing.T) {
	if _, err := scope.Of("", span(), "console", true); err == nil {
		t.Error("a scope with no tenant was accepted")
	}
	if _, err := scope.Of("T-001", span(), "", true); err == nil {
		t.Error("a scope with nobody asking was accepted")
	}
	bad := window.Span{From: model.At(2026, 8, 17, 0, 0), To: model.At(2026, 8, 15, 0, 0)}
	if _, err := scope.Of("T-001", bad, "console", true); err == nil {
		t.Error("a scope whose span closes before it opens was accepted")
	}

	held := built(t)
	wide := window.Span{From: model.At(2026, 8, 1, 0, 0), To: model.At(2026, 8, 20, 0, 0)}
	if _, err := held.Narrow(wide); err == nil {
		t.Error("narrowing to a wider span was accepted")
	} else if got := errs.CodeOf(err); got != errs.CodeOutOfWindow {
		t.Errorf("narrowing too wide gave %q, want %q", got, errs.CodeOutOfWindow)
	}
	if _, err := (scope.Scope{}).Narrow(span()); err == nil {
		t.Error("narrowing a scope that is not fit was accepted")
	}
}

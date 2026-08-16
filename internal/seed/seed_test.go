package seed_test

import (
	"testing"

	"zhibiao/internal/model"
	"zhibiao/internal/seed"
	"zhibiao/internal/store"
)

func loaded(t *testing.T) *store.Store {
	t.Helper()
	st, err := seed.Load()
	if err != nil {
		t.Fatalf("load the demonstration warehouse: %v", err)
	}
	return st
}

func TestLoadPinsTheBooks(t *testing.T) {
	st := loaded(t)
	if got := model.Stamp(st.Now()); got != "2026-08-16 14:00" {
		t.Errorf("the books are kept at %q, want 2026-08-16 14:00", got)
	}
	year, month, day, hour, minute := seed.At()
	if year != 2026 || month != 8 || day != 16 || hour != 14 || minute != 0 {
		t.Errorf("the warehouse says it is at %d-%02d-%02d %02d:%02d", year, month, day, hour, minute)
	}
}

func TestLoadCountsUp(t *testing.T) {
	st := loaded(t)
	if got := len(st.ListSources(store.SourceFilter{})); got != 4 {
		t.Errorf("%d source(s), want 4", got)
	}
	if got := len(st.ListSources(store.SourceFilter{Feeding: true})); got != 3 {
		t.Errorf("%d feeding source(s), want 3", got)
	}
	if got := len(st.ListShards()); got != 4 {
		t.Errorf("%d shard(s), want 4", got)
	}
	if got := len(st.ListDimensions()); got != 3 {
		t.Errorf("%d dimension(s), want 3", got)
	}
	if got := len(st.ListMetrics(store.MetricFilter{})); got != 7 {
		t.Errorf("%d metric(s), want 7", got)
	}
	if got := len(st.ListTenants()); got != 2 {
		t.Errorf("%d tenant(s), want 2", got)
	}
	if got := st.CountEvents(); got != seed.Events {
		t.Errorf("%d row(s), want %d", got, seed.Events)
	}
}

func TestLoadCarriesOnFromTheRowsItHolds(t *testing.T) {
	st := loaded(t)
	if got := st.NextEventID(); got != "E-0045" {
		t.Errorf("the next row identifier is %q, want E-0045", got)
	}
	if _, err := st.Event("E-0045"); err == nil {
		t.Error("E-0045 was already on the books")
	}
}

func TestLoadHasRowsInTheSmallHours(t *testing.T) {
	// Rows dropped between midnight and eight belong to their own day, which is
	// the part of a day a warehouse eight hours ahead has to get right.
	st := loaded(t)
	small := 0
	for _, event := range st.ListEvents(store.EventFilter{}) {
		local := event.At.In(model.Beijing)
		if model.DayLabel(event.At) == "2026-08-16" && local.Hour() < 8 {
			small++
		}
	}
	if small != 9 {
		t.Errorf("%d row(s) fell before eight on the sixteenth, want 9", small)
	}
}

func TestLoadHasAMetricThatCannotBeWorkedOut(t *testing.T) {
	metric, err := loaded(t).Metric("MET-07")
	if err != nil {
		t.Fatalf("read MET-07: %v", err)
	}
	if metric.Aggregatable() {
		t.Error("MET-07 can be worked out; it was written down without a quantile place")
	}
	if metric.Place != 0 {
		t.Errorf("MET-07 asks for the quantile at %d, want 0", metric.Place)
	}
}

func TestLoadHasAQuietSource(t *testing.T) {
	st := loaded(t)
	source, err := st.Source("SRC-03")
	if err != nil {
		t.Fatalf("read SRC-03: %v", err)
	}
	if !source.Stale(st.Now()) {
		t.Error("SRC-03 is not reported as having gone quiet")
	}
	fresh, err := st.Source("SRC-01")
	if err != nil {
		t.Fatalf("read SRC-01: %v", err)
	}
	if fresh.Stale(st.Now()) {
		t.Error("SRC-01 is reported as having gone quiet")
	}
}

func TestLoadHasRowsWithSomethingWrong(t *testing.T) {
	st := loaded(t)
	for _, c := range []struct {
		id   string
		what string
	}{
		{"E-0039", "no actor"},
		{"E-0040", "no dimensions"},
		{"E-0041", "a negative value"},
		{"E-0042", "a repeat"},
	} {
		event, err := st.Event(c.id)
		if err != nil {
			t.Fatalf("read %s: %v", c.id, err)
		}
		switch c.id {
		case "E-0039":
			if event.ActorID != "" {
				t.Errorf("%s names actor %q, want none", c.id, event.ActorID)
			}
		case "E-0040":
			if len(event.Dims) != 0 {
				t.Errorf("%s carries %d dimension(s), want none", c.id, len(event.Dims))
			}
		case "E-0041":
			if event.Value >= 0 {
				t.Errorf("%s carries %d, want a negative value", c.id, event.Value)
			}
		case "E-0042":
			first, err := st.Event("E-0017")
			if err != nil {
				t.Fatalf("read E-0017: %v", err)
			}
			if !event.At.Equal(first.At) || event.ActorID != first.ActorID || event.Name != first.Name {
				t.Errorf("%s does not repeat E-0017", c.id)
			}
		}
	}
}

func TestLoadTenantSplit(t *testing.T) {
	st := loaded(t)
	one := len(st.ListEvents(store.EventFilter{TenantID: "T-001"}))
	two := len(st.ListEvents(store.EventFilter{TenantID: "T-002"}))
	if one != 37 || two != 7 {
		t.Errorf("the tenants hold %d and %d row(s), want 37 and 7", one, two)
	}
	if one+two != seed.Events {
		t.Errorf("the tenants add up to %d, want %d", one+two, seed.Events)
	}

	main, err := st.Tenant("T-001")
	if err != nil {
		t.Fatalf("read T-001: %v", err)
	}
	if !main.RawRows {
		t.Error("T-001 may not see raw rows")
	}
	small, err := st.Tenant("T-002")
	if err != nil {
		t.Fatalf("read T-002: %v", err)
	}
	if small.RawRows {
		t.Error("T-002 may see raw rows")
	}
}

func TestLoadIsFreshEveryTime(t *testing.T) {
	first := loaded(t)
	first.SetNow(model.At(2026, 8, 20, 0, 0))
	second := loaded(t)
	if got := model.Stamp(second.Now()); got != "2026-08-16 14:00" {
		t.Errorf("a freshly loaded warehouse is kept at %q", got)
	}
}

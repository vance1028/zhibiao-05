package store_test

import (
	"testing"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/store"
)

func fresh() *store.Store {
	return store.New(model.At(2026, 8, 16, 14, 0))
}

func TestNowAndSetNow(t *testing.T) {
	st := fresh()
	if got := model.Stamp(st.Now()); got != "2026-08-16 14:00" {
		t.Errorf("the books are kept at %q", got)
	}
	st.SetNow(model.At(2026, 8, 17, 0, 0))
	if got := model.Stamp(st.Now()); got != "2026-08-17 00:00" {
		t.Errorf("after moving, the books are kept at %q", got)
	}
}

func TestNextEventID(t *testing.T) {
	st := fresh()
	if got := st.NextEventID(); got != "E-0001" {
		t.Errorf("the first identifier is %q, want E-0001", got)
	}
	st.SetNextEvent(44)
	if got := st.NextEventID(); got != "E-0045" {
		t.Errorf("after 44 are taken the next is %q, want E-0045", got)
	}
	st.SetNextEvent(3)
	if got := st.NextEventID(); got != "E-0046" {
		t.Errorf("the next is %q, want E-0046", got)
	}
}

func TestSourceFilters(t *testing.T) {
	st := fresh()
	for _, source := range []model.Source{
		{ID: "SRC-01", State: model.SourceLive, ShardID: "SH-1", LastDropAt: model.At(2026, 8, 16, 13, 0)},
		{ID: "SRC-02", State: model.SourcePaused, ShardID: "SH-1", LastDropAt: model.At(2026, 8, 15, 13, 0)},
		{ID: "SRC-03", State: model.SourceLive, ShardID: "SH-2", LastDropAt: model.At(2026, 8, 16, 6, 0)},
	} {
		if err := st.PutSource(source); err != nil {
			t.Fatalf("put %s: %v", source.ID, err)
		}
	}

	if got := len(st.ListSources(store.SourceFilter{})); got != 3 {
		t.Errorf("%d source(s) altogether, want 3", got)
	}
	if got := len(st.ListSources(store.SourceFilter{Feeding: true})); got != 2 {
		t.Errorf("%d source(s) feeding, want 2", got)
	}
	if got := len(st.ListSources(store.SourceFilter{ShardID: "SH-1"})); got != 2 {
		t.Errorf("%d source(s) on SH-1, want 2", got)
	}
	if got := len(st.ListSources(store.SourceFilter{State: model.SourcePaused})); got != 1 {
		t.Errorf("%d paused source(s), want 1", got)
	}
	if _, err := st.Source("SRC-99"); err == nil {
		t.Error("a source that is not on the books was handed over")
	} else if !errs.Missing(err) {
		t.Errorf("reading a missing source gave %v", err)
	}
	if err := st.PutSource(model.Source{}); err == nil {
		t.Error("a source with no identifier was accepted")
	}
}

func TestDimensionValuesAreCopiedBothWays(t *testing.T) {
	st := fresh()
	values := []string{"华东", "华北"}
	if err := st.PutDimension(model.Dimension{ID: "region", Name: "地区", Values: values}); err != nil {
		t.Fatalf("put a dimension: %v", err)
	}

	values[0] = "changed"
	held, err := st.Dimension("region")
	if err != nil {
		t.Fatalf("read the dimension: %v", err)
	}
	if held.Values[0] != "华东" {
		t.Errorf("the dimension on the books changed to %q when the caller's slice did", held.Values[0])
	}

	held.Values[1] = "changed too"
	again, err := st.Dimension("region")
	if err != nil {
		t.Fatalf("read the dimension again: %v", err)
	}
	if again.Values[1] != "华北" {
		t.Errorf("the dimension on the books changed to %q when the copy did", again.Values[1])
	}

	if _, err := st.Dimension("nonsense"); err == nil {
		t.Error("a dimension that is not on the books was handed over")
	}
	if err := st.PutDimension(model.Dimension{}); err == nil {
		t.Error("a dimension with no identifier was accepted")
	}
}

func TestMetricFilters(t *testing.T) {
	st := fresh()
	for _, metric := range []model.Metric{
		{ID: "MET-01", Kind: model.KindCount, SourceID: "SRC-01"},
		{ID: "MET-02", Kind: model.KindSum, SourceID: "SRC-01"},
		{ID: "MET-03", Kind: model.KindCount, SourceID: "SRC-02"},
	} {
		if err := st.PutMetric(metric); err != nil {
			t.Fatalf("put %s: %v", metric.ID, err)
		}
	}

	if got := len(st.ListMetrics(store.MetricFilter{})); got != 3 {
		t.Errorf("%d metric(s) altogether, want 3", got)
	}
	if got := len(st.ListMetrics(store.MetricFilter{Kind: model.KindCount})); got != 2 {
		t.Errorf("%d count metric(s), want 2", got)
	}
	if got := len(st.ListMetrics(store.MetricFilter{SourceID: "SRC-01"})); got != 2 {
		t.Errorf("%d metric(s) on SRC-01, want 2", got)
	}
	if _, err := st.Metric("MET-99"); err == nil {
		t.Error("a metric that is not on the books was handed over")
	}
	if err := st.PutMetric(model.Metric{}); err == nil {
		t.Error("a metric with no identifier was accepted")
	}
}

func TestEventDimsAreCopiedBothWays(t *testing.T) {
	st := fresh()
	dims := map[string]string{"channel": "搜索"}
	if err := st.PutEvent(model.Event{
		ID: "E-0001", SourceID: "SRC-01", TenantID: "T-001",
		At: model.At(2026, 8, 16, 10, 0), Dims: dims,
	}); err != nil {
		t.Fatalf("put an event: %v", err)
	}

	dims["channel"] = "changed"
	held, err := st.Event("E-0001")
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	if held.Dim("channel") != "搜索" {
		t.Errorf("the row on the books changed to %q when the caller's map did", held.Dim("channel"))
	}

	held.Dims["channel"] = "changed too"
	again, err := st.Event("E-0001")
	if err != nil {
		t.Fatalf("read the event again: %v", err)
	}
	if again.Dim("channel") != "搜索" {
		t.Errorf("the row on the books changed to %q when the copy did", again.Dim("channel"))
	}

	if _, err := st.Event("E-9999"); err == nil {
		t.Error("an event that is not on the books was handed over")
	}
	if err := st.PutEvent(model.Event{}); err == nil {
		t.Error("an event with no identifier was accepted")
	}
}

func TestEventFilters(t *testing.T) {
	st := fresh()
	if err := st.PutSource(model.Source{ID: "SRC-01", ShardID: "SH-1", State: model.SourceLive}); err != nil {
		t.Fatalf("put a source: %v", err)
	}
	if err := st.PutSource(model.Source{ID: "SRC-02", ShardID: "SH-2", State: model.SourceLive}); err != nil {
		t.Fatalf("put a source: %v", err)
	}
	for _, event := range []model.Event{
		{ID: "E-0001", SourceID: "SRC-01", TenantID: "T-001", Name: "open", At: model.At(2026, 8, 16, 9, 0)},
		{ID: "E-0002", SourceID: "SRC-01", TenantID: "T-002", Name: "open", At: model.At(2026, 8, 16, 10, 0)},
		{ID: "E-0003", SourceID: "SRC-02", TenantID: "T-001", Name: "pay", At: model.At(2026, 8, 16, 11, 0)},
	} {
		if err := st.PutEvent(event); err != nil {
			t.Fatalf("put %s: %v", event.ID, err)
		}
	}

	if got := len(st.ListEvents(store.EventFilter{})); got != 3 {
		t.Errorf("%d row(s) altogether, want 3", got)
	}
	if got := len(st.ListEvents(store.EventFilter{TenantID: "T-001"})); got != 2 {
		t.Errorf("%d row(s) for T-001, want 2", got)
	}
	if got := len(st.ListEvents(store.EventFilter{SourceID: "SRC-01"})); got != 2 {
		t.Errorf("%d row(s) from SRC-01, want 2", got)
	}
	if got := len(st.ListEvents(store.EventFilter{Name: "open"})); got != 2 {
		t.Errorf("%d open row(s), want 2", got)
	}
	if got := len(st.ListEvents(store.EventFilter{ShardID: "SH-2"})); got != 1 {
		t.Errorf("%d row(s) on SH-2, want 1", got)
	}
	if got := len(st.ListEvents(store.EventFilter{
		From: model.At(2026, 8, 16, 10, 0), To: model.At(2026, 8, 16, 11, 0),
	})); got != 1 {
		t.Errorf("%d row(s) in one hour, want 1", got)
	}
	if got := st.CountEvents(); got != 3 {
		t.Errorf("the books hold %d row(s), want 3", got)
	}
}

func TestEventsComeBackInDropOrder(t *testing.T) {
	// Rows come out ordered by identifier, which is the order they were dropped,
	// and that is the order everything downstream expects.
	st := fresh()
	for _, id := range []string{"E-0003", "E-0001", "E-0002"} {
		if err := st.PutEvent(model.Event{ID: id, At: model.At(2026, 8, 16, 9, 0)}); err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
	}
	got := st.ListEvents(store.EventFilter{})
	for i, want := range []string{"E-0001", "E-0002", "E-0003"} {
		if got[i].ID != want {
			t.Errorf("row %d is %s, want %s", i+1, got[i].ID, want)
		}
	}
}

func TestShardsAreInFanOutOrder(t *testing.T) {
	st := fresh()
	for _, shard := range []model.Shard{
		{ID: "SH-3", Slot: 3}, {ID: "SH-1", Slot: 1}, {ID: "SH-2", Slot: 2},
	} {
		if err := st.PutShard(shard); err != nil {
			t.Fatalf("put %s: %v", shard.ID, err)
		}
	}
	got := st.ListShards()
	for i, want := range []string{"SH-1", "SH-2", "SH-3"} {
		if got[i].ID != want {
			t.Errorf("shard %d is %s, want %s", i+1, got[i].ID, want)
		}
	}
	if err := st.PutShard(model.Shard{}); err == nil {
		t.Error("a shard with no identifier was accepted")
	}
}

func TestTenants(t *testing.T) {
	st := fresh()
	if err := st.PutTenant(model.Tenant{ID: "T-002", Name: "小程序"}); err != nil {
		t.Fatalf("put a tenant: %v", err)
	}
	if err := st.PutTenant(model.Tenant{ID: "T-001", Name: "主站", RawRows: true}); err != nil {
		t.Fatalf("put a tenant: %v", err)
	}
	got := st.ListTenants()
	if len(got) != 2 || got[0].ID != "T-001" {
		t.Errorf("the tenants came out %v", got)
	}
	if _, err := st.Tenant("T-099"); err == nil {
		t.Error("a tenant that is not on the books was handed over")
	}
	if err := st.PutTenant(model.Tenant{}); err == nil {
		t.Error("a tenant with no identifier was accepted")
	}
}

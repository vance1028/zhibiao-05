package shard_test

import (
	"context"
	"fmt"
	"testing"

	"zhibiao/internal/model"
	"zhibiao/internal/scope"
	"zhibiao/internal/seed"
	"zhibiao/internal/shard"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

func loaded(t *testing.T) *store.Store {
	t.Helper()
	st, err := seed.Load()
	if err != nil {
		t.Fatalf("load the demonstration warehouse: %v", err)
	}
	return st
}

func scoped(t *testing.T, st *store.Store, tenantID string) context.Context {
	t.Helper()
	now := st.Now()
	held, err := scope.Of(tenantID, window.Span{
		From: window.StartOfDay(now).AddDate(0, 0, -1),
		To:   window.StartOfDay(now).AddDate(0, 0, 1),
	}, "test", true)
	if err != nil {
		t.Fatalf("build a scope: %v", err)
	}
	return scope.With(context.Background(), held)
}

// TestFanEveryShardReportsBack is the plain statement of what the fan out
// promises: the caller waits until every shard has written its own place, so no
// place is left blank.
func TestFanEveryShardReportsBack(t *testing.T) {
	st := loaded(t)
	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("scan the shards: %v", err)
	}

	if scan.Shards != 4 {
		t.Fatalf("the scan covered %d shard(s), want 4", scan.Shards)
	}
	if len(scan.Slices) != 4 {
		t.Fatalf("the scan holds %d place(s), want 4", len(scan.Slices))
	}
	if !scan.Named() {
		t.Errorf("%d of 4 place(s) were never written: the caller read the result before the shards filled it in",
			scan.Blanks())
	}
	if scan.Blanks() != 0 {
		t.Errorf("the scan holds %d blank place(s), want none", scan.Blanks())
	}
}

func TestFanSlicesAreInFanOutOrder(t *testing.T) {
	st := loaded(t)
	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("scan the shards: %v", err)
	}
	if len(scan.Slices) != 4 {
		t.Fatalf("the scan holds %d place(s), want 4", len(scan.Slices))
	}
	for i, want := range []string{"SH-1", "SH-2", "SH-3", "SH-4"} {
		if scan.Slices[i].ShardID != want {
			t.Errorf("place %d holds %q, want %q", i+1, scan.Slices[i].ShardID, want)
		}
	}
	for i, want := range []string{"一号分片", "二号分片", "三号分片", "四号分片"} {
		if scan.Slices[i].Name != want {
			t.Errorf("place %d is named %q, want %q", i+1, scan.Slices[i].Name, want)
		}
	}
}

func TestFanAddsTheShardsUp(t *testing.T) {
	st := loaded(t)
	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("scan the shards: %v", err)
	}

	want := []struct {
		shardID string
		sources int
		rows    int
		actors  int
		sum     int
		max     int
	}{
		{"SH-1", 1, 22, 10, 50300, 15600},
		{"SH-2", 1, 9, 7, 10790, 3200},
		{"SH-3", 1, 6, 5, 56900, 15600},
		{"SH-4", 1, 0, 0, 0, 0},
	}
	if len(scan.Slices) != len(want) {
		t.Fatalf("the scan holds %d place(s), want %d", len(scan.Slices), len(want))
	}
	for i, w := range want {
		got := scan.Slices[i]
		if got.ShardID != w.shardID || got.Sources != w.sources || got.Rows != w.rows ||
			got.Actors != w.actors || got.Sum != w.sum || got.Max != w.max {
			t.Errorf("place %d came out %+v, want %s with %d source(s) / %d row(s) / %d actor(s) / sum %d / max %d",
				i+1, got, w.shardID, w.sources, w.rows, w.actors, w.sum, w.max)
		}
	}

	if scan.Rows != 37 {
		t.Errorf("the shards hold %d row(s) altogether, want 37", scan.Rows)
	}
	if scan.Sum != 117990 {
		t.Errorf("the shards add up to %d, want 117990", scan.Sum)
	}
	if scan.Loaded != 3 {
		t.Errorf("%d shard(s) came back with rows, want 3", scan.Loaded)
	}
}

func TestFanOverManyRuns(t *testing.T) {
	// The fan out has to come back with the same answer every time, however the
	// goroutines are scheduled.
	st := loaded(t)
	ctx := scoped(t, st, "T-001")
	service := shard.New(st)

	first, err := service.Run(ctx, "MET-02")
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	for i := 0; i < 30; i++ {
		got, err := service.Run(ctx, "MET-02")
		if err != nil {
			t.Fatalf("run %d: %v", i+2, err)
		}
		if !got.Named() {
			t.Fatalf("run %d left %d place(s) blank", i+2, got.Blanks())
		}
		if got.Rows != first.Rows || got.Sum != first.Sum || got.Loaded != first.Loaded {
			t.Errorf("run %d gave rows %d / sum %d / loaded %d, want %d / %d / %d",
				i+2, got.Rows, got.Sum, got.Loaded, first.Rows, first.Sum, first.Loaded)
		}
		for at := range got.Slices {
			if got.Slices[at].ShardID != first.Slices[at].ShardID ||
				got.Slices[at].Rows != first.Slices[at].Rows {
				t.Errorf("run %d place %d came out %s with %d row(s), want %s with %d",
					i+2, at+1,
					got.Slices[at].ShardID, got.Slices[at].Rows,
					first.Slices[at].ShardID, first.Slices[at].Rows)
			}
		}
	}
}

func TestFanOverAWideWarehouse(t *testing.T) {
	// Forty shards, so the fan out starts forty goroutines at once.
	st := store.New(model.At(2026, 8, 16, 14, 0))
	if err := st.PutTenant(model.Tenant{ID: "T-001", Name: "主站", Plan: "旗舰", RawRows: true}); err != nil {
		t.Fatalf("put a tenant: %v", err)
	}
	if err := st.PutMetric(model.Metric{
		ID: "MET-01", Name: "事件数", Kind: model.KindCount, SourceID: "SRC-001", Unit: "次",
	}); err != nil {
		t.Fatalf("put a metric: %v", err)
	}
	for i := 0; i < 40; i++ {
		shardID := fmt.Sprintf("SH-%02d", i+1)
		sourceID := fmt.Sprintf("SRC-%03d", i+1)
		if err := st.PutShard(model.Shard{ID: shardID, Name: shardID, Slot: i + 1}); err != nil {
			t.Fatalf("put %s: %v", shardID, err)
		}
		if err := st.PutSource(model.Source{
			ID: sourceID, Name: sourceID, State: model.SourceLive, ShardID: shardID,
			LastDropAt: model.At(2026, 8, 16, 13, 0),
		}); err != nil {
			t.Fatalf("put %s: %v", sourceID, err)
		}
		if err := st.PutEvent(model.Event{
			ID: fmt.Sprintf("E-%04d", i+1), SourceID: sourceID, TenantID: "T-001",
			Name: "open", ActorID: fmt.Sprintf("a%d", i+1),
			At: model.At(2026, 8, 16, 10, 0), Value: 100,
			Dims: map[string]string{"channel": "搜索"},
		}); err != nil {
			t.Fatalf("put a row on %s: %v", shardID, err)
		}
	}

	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-01")
	if err != nil {
		t.Fatalf("scan a wide warehouse: %v", err)
	}
	if scan.Shards != 40 || len(scan.Slices) != 40 {
		t.Fatalf("the scan covered %d shard(s) in %d place(s), want 40 and 40",
			scan.Shards, len(scan.Slices))
	}
	if !scan.Named() {
		t.Fatalf("%d of 40 place(s) were never written", scan.Blanks())
	}
	if scan.Rows != 40 {
		t.Errorf("the wide warehouse holds %d row(s), want 40", scan.Rows)
	}
	if scan.Sum != 4000 {
		t.Errorf("the wide warehouse adds up to %d, want 4000", scan.Sum)
	}
	if scan.Loaded != 40 {
		t.Errorf("%d shard(s) came back with rows, want 40", scan.Loaded)
	}
	for i := 0; i < 40; i++ {
		want := fmt.Sprintf("SH-%02d", i+1)
		if scan.Slices[i].ShardID != want {
			t.Errorf("place %d holds %q, want %q", i+1, scan.Slices[i].ShardID, want)
		}
		if scan.Slices[i].Rows != 1 {
			t.Errorf("%s holds %d row(s), want 1", want, scan.Slices[i].Rows)
		}
	}
}

func TestFanOverAWideWarehouseManyTimes(t *testing.T) {
	st := store.New(model.At(2026, 8, 16, 14, 0))
	if err := st.PutTenant(model.Tenant{ID: "T-001", Name: "主站", RawRows: true}); err != nil {
		t.Fatalf("put a tenant: %v", err)
	}
	if err := st.PutMetric(model.Metric{
		ID: "MET-01", Kind: model.KindCount, SourceID: "SRC-001", Unit: "次",
	}); err != nil {
		t.Fatalf("put a metric: %v", err)
	}
	for i := 0; i < 32; i++ {
		shardID := fmt.Sprintf("SH-%02d", i+1)
		if err := st.PutShard(model.Shard{ID: shardID, Name: shardID, Slot: i + 1}); err != nil {
			t.Fatalf("put %s: %v", shardID, err)
		}
	}

	ctx := scoped(t, st, "T-001")
	service := shard.New(st)
	for i := 0; i < 20; i++ {
		scan, err := service.Run(ctx, "MET-01")
		if err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
		if len(scan.Slices) != 32 {
			t.Fatalf("run %d holds %d place(s), want 32", i+1, len(scan.Slices))
		}
		if !scan.Named() {
			t.Fatalf("run %d left %d of 32 place(s) blank", i+1, scan.Blanks())
		}
	}
}

func TestFanTotal(t *testing.T) {
	st := loaded(t)
	got, err := shard.New(st).Total(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("add the shards up: %v", err)
	}
	if got != 117990 {
		t.Errorf("the shards add up to %d, want 117990", got)
	}
}

func TestFanBusiestAndBalanced(t *testing.T) {
	st := loaded(t)
	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("scan the shards: %v", err)
	}

	busiest := scan.Busiest()
	if len(busiest) != 3 {
		t.Fatalf("%d shard(s) hold rows, want 3", len(busiest))
	}
	for i, want := range []string{"SH-1", "SH-2", "SH-3"} {
		if busiest[i].ShardID != want {
			t.Errorf("shard %d by rows is %q, want %q", i+1, busiest[i].ShardID, want)
		}
	}
	if scan.Balanced() {
		t.Error("the demonstration warehouse is reported balanced; SH-1 holds well over twice the average")
	}
}

func TestFanOfAnEmptyWarehouse(t *testing.T) {
	st := store.New(model.At(2026, 8, 16, 14, 0))
	if err := st.PutTenant(model.Tenant{ID: "T-001", RawRows: true}); err != nil {
		t.Fatalf("put a tenant: %v", err)
	}
	if err := st.PutMetric(model.Metric{ID: "MET-01", Kind: model.KindCount, Unit: "次"}); err != nil {
		t.Fatalf("put a metric: %v", err)
	}

	scan, err := shard.New(st).Run(scoped(t, st, "T-001"), "MET-01")
	if err != nil {
		t.Fatalf("scan an empty warehouse: %v", err)
	}
	if scan.Shards != 0 || len(scan.Slices) != 0 {
		t.Errorf("an empty warehouse gave %d shard(s) in %d place(s)", scan.Shards, len(scan.Slices))
	}
	if !scan.Named() {
		t.Error("an empty warehouse has blank places")
	}
	if !scan.Balanced() {
		t.Error("an empty warehouse is not balanced")
	}
}

func TestFanOfOneTenantOnly(t *testing.T) {
	st := loaded(t)
	scan, err := shard.New(st).Run(scoped(t, st, "T-002"), "MET-02")
	if err != nil {
		t.Fatalf("scan the shards: %v", err)
	}
	if !scan.Named() {
		t.Fatalf("%d place(s) were never written", scan.Blanks())
	}
	if scan.TenantID != "T-002" {
		t.Errorf("the scan is for %q, want T-002", scan.TenantID)
	}
	if scan.Rows != 7 {
		t.Errorf("T-002 holds %d row(s) across the shards, want 7", scan.Rows)
	}
}

func TestFanRefusals(t *testing.T) {
	st := loaded(t)
	service := shard.New(st)

	if _, err := service.Run(context.Background(), "MET-02"); err == nil {
		t.Error("a scan with no scope on the context was accepted")
	}
	if _, err := service.Run(scoped(t, st, "T-001"), "MET-99"); err == nil {
		t.Error("a scan of a metric that is not on the books was accepted")
	}
}

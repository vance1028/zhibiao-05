package report_test

import (
	"context"
	"strings"
	"testing"

	"zhibiao/internal/quality"
	"zhibiao/internal/query"
	"zhibiao/internal/report"
	"zhibiao/internal/scope"
	"zhibiao/internal/seed"
	"zhibiao/internal/shard"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

func loaded(t *testing.T) (*store.Store, *report.Service) {
	t.Helper()
	st, err := seed.Load()
	if err != nil {
		t.Fatalf("load the demonstration warehouse: %v", err)
	}
	queries := query.New(st)
	shards := shard.New(st)
	checks := quality.New(st)
	return st, report.New(st, queries, shards, checks)
}

func scoped(t *testing.T, st *store.Store, tenantID string) context.Context {
	t.Helper()
	now := st.Now()
	held, err := scope.Of(tenantID, window.Span{
		From: window.StartOfDay(now).AddDate(0, 0, -1),
		To:   window.StartOfDay(now).AddDate(0, 0, 1),
	}, "test", tenantID == "T-001")
	if err != nil {
		t.Fatalf("build a scope: %v", err)
	}
	return scope.With(context.Background(), held)
}

func TestOverviewOfTheDemonstrationWarehouse(t *testing.T) {
	_, service := loaded(t)
	got, err := service.Overview()
	if err != nil {
		t.Fatalf("sum the warehouse up: %v", err)
	}

	for _, c := range []struct {
		name string
		got  int
		want int
	}{
		{"sources", got.Sources, 4},
		{"sources feeding", got.SourcesFeeding, 3},
		{"sources stale", got.SourcesStale, 1},
		{"shards", got.Shards, 4},
		{"dimensions", got.Dimensions, 3},
		{"metrics", got.Metrics, 7},
		{"metrics workable", got.MetricsWorkable, 6},
		{"tenants", got.Tenants, 2},
		{"rows", got.Rows, 44},
		{"days", got.Days, 2},
		{"today rows", got.TodayRows, 36},
		{"faults", got.Faults, 9},
		{"fault kinds", got.FaultKinds, 4},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if got.At != "2026-08-16 14:00" {
		t.Errorf("the warehouse is kept at %q", got.At)
	}
	if got.FirstRowAt != "2026-08-15 10:05" || got.LastRowAt != "2026-08-16 13:55" {
		t.Errorf("the rows run from %q to %q", got.FirstRowAt, got.LastRowAt)
	}
}

func TestSourcesReport(t *testing.T) {
	_, service := loaded(t)
	got := service.Sources()
	if len(got) != 4 {
		t.Fatalf("%d source row(s), want 4", len(got))
	}
	want := map[string]struct {
		rows    int
		metrics int
		stale   bool
	}{
		"SRC-01": {25, 3, false},
		"SRC-02": {11, 3, false},
		"SRC-03": {6, 1, true},
		"SRC-04": {2, 0, false},
	}
	for _, row := range got {
		w := want[row.SourceID]
		if row.Rows != w.rows || row.Metrics != w.metrics || row.Stale != w.stale {
			t.Errorf("%s = %d row(s) / %d metric(s) / stale %v, want %d / %d / %v",
				row.SourceID, row.Rows, row.Metrics, row.Stale, w.rows, w.metrics, w.stale)
		}
	}
}

func TestMetricsAndDimensionsReports(t *testing.T) {
	_, service := loaded(t)

	metrics := service.Metrics()
	if len(metrics) != 7 {
		t.Fatalf("%d metric row(s), want 7", len(metrics))
	}
	workable := 0
	for _, row := range metrics {
		if row.Workable {
			workable++
		}
	}
	if workable != 6 {
		t.Errorf("%d metric(s) can be worked out, want 6", workable)
	}

	dims := service.Dimensions()
	if len(dims) != 3 {
		t.Fatalf("%d dimension row(s), want 3", len(dims))
	}
	for _, row := range dims {
		if row.Rows != 43 || row.Missing != 1 {
			t.Errorf("%s = %d row(s) with a value and %d without, want 43 and 1",
				row.DimID, row.Rows, row.Missing)
		}
	}
}

func TestTenantsReport(t *testing.T) {
	_, service := loaded(t)
	got := service.Tenants()
	if len(got) != 2 {
		t.Fatalf("%d tenant row(s), want 2", len(got))
	}
	if got[0].TenantID != "T-001" || got[0].Rows != 37 || got[0].Actors != 10 {
		t.Errorf("T-001 came out %+v, want 37 rows and 10 actors", got[0])
	}
	if got[1].TenantID != "T-002" || got[1].Rows != 7 || got[1].Actors != 4 {
		t.Errorf("T-002 came out %+v, want 7 rows and 4 actors", got[1])
	}
}

func TestDashboardWorksEveryMetricOut(t *testing.T) {
	st, service := loaded(t)
	got, err := service.Dashboard(scoped(t, st, "T-001"))
	if err != nil {
		t.Fatalf("build the dashboard: %v", err)
	}

	if len(got.Figures) != 6 {
		t.Fatalf("the dashboard worked out %d metric(s), want 6", len(got.Figures))
	}
	want := map[string]int{
		"MET-01": 10, "MET-02": 22, "MET-03": 56900,
		"MET-04": 2941, "MET-05": 3200, "MET-06": 1199,
	}
	for _, figure := range got.Figures {
		if figure.Value != want[figure.MetricID] {
			t.Errorf("%s came out %d, want %d", figure.MetricID, figure.Value, want[figure.MetricID])
		}
	}
	if len(got.Refused) != 1 {
		t.Fatalf("the dashboard refused %d kind(s), want 1: %v", len(got.Refused), got.Refused)
	}
	if got.Refused[0].Code != "NOT_AGGREGATABLE" || got.Refused[0].Rows != 1 {
		t.Errorf("the refusal came out %+v, want one NOT_AGGREGATABLE", got.Refused[0])
	}
	if !strings.Contains(got.Scope, "T-001") {
		t.Errorf("the dashboard's scope reads %q", got.Scope)
	}
}

func TestDailyAndHourly(t *testing.T) {
	st, service := loaded(t)
	ctx := scoped(t, st, "T-001")

	daily, err := service.Daily(ctx, "MET-02")
	if err != nil {
		t.Fatalf("cut MET-02 by day: %v", err)
	}
	if len(daily.Points) != 2 {
		t.Fatalf("a two day scope gave %d day(s), want 2", len(daily.Points))
	}
	if daily.Points[0].Label != "2026-08-15" || daily.Points[0].Value != 5 {
		t.Errorf("the fifteenth came out %+v, want 2026-08-15 with 5", daily.Points[0])
	}
	if daily.Points[1].Label != "2026-08-16" || daily.Points[1].Value != 17 {
		t.Errorf("the sixteenth came out %+v, want 2026-08-16 with 17", daily.Points[1])
	}

	hourly, err := service.Hourly(ctx, "MET-02")
	if err != nil {
		t.Fatalf("cut MET-02 by hour: %v", err)
	}
	if len(hourly.Points) != 48 {
		t.Errorf("a two day scope gave %d hour(s), want 48", len(hourly.Points))
	}
}

func TestCutAndFan(t *testing.T) {
	st, service := loaded(t)
	ctx := scoped(t, st, "T-001")

	cut, err := service.Cut(ctx, "MET-02", "channel")
	if err != nil {
		t.Fatalf("cut MET-02 by channel: %v", err)
	}
	if len(cut.Groups) != 3 {
		t.Errorf("MET-02 by channel gave %d group(s), want 3", len(cut.Groups))
	}

	fan, err := service.Fan(ctx, "MET-02")
	if err != nil {
		t.Fatalf("fan MET-02 out: %v", err)
	}
	if !fan.Named() {
		t.Errorf("%d of %d shard place(s) were never written", fan.Blanks(), fan.Shards)
	}
	if fan.Rows != 37 || fan.Sum != 117990 {
		t.Errorf("the fan out came out %d row(s) / sum %d, want 37 / 117990", fan.Rows, fan.Sum)
	}
}

func TestHealthAndQuiet(t *testing.T) {
	st, service := loaded(t)

	health, err := service.Health(st.Now())
	if err != nil {
		t.Fatalf("check the day: %v", err)
	}
	if health.Kinds != 4 || health.Faults != 9 || health.Clean != 27 {
		t.Errorf("the day came out %d kind(s) / %d faulty / %d clean, want 4 / 9 / 27",
			health.Kinds, health.Faults, health.Clean)
	}
	if len(health.Findings) == 0 || health.Findings[0].Code != "SOURCE_STALE" {
		t.Errorf("the worst finding is %v, want SOURCE_STALE", health.Findings)
	}

	quiet := service.Quiet()
	if len(quiet) != 1 || quiet[0].Code != "SOURCE_STALE" {
		t.Errorf("the quiet sources came out %v, want one SOURCE_STALE", quiet)
	}
}

func TestGrainsAndCodes(t *testing.T) {
	grains := report.Grains()
	if len(grains) != 2 {
		t.Errorf("the warehouse cuts by %d grain(s), want 2", len(grains))
	}
	if len(report.Codes()) != 13 {
		t.Errorf("the warehouse knows %d code(s), want 13", len(report.Codes()))
	}
}

func TestDashboardRefusesWithoutAScope(t *testing.T) {
	_, service := loaded(t)
	if _, err := service.Dashboard(context.Background()); err == nil {
		t.Error("a dashboard with no scope on the context was built")
	}
}

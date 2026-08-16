package query_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/query"
	"zhibiao/internal/scope"
	"zhibiao/internal/seed"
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

// scoped builds the two day scope the console uses.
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

func TestWorkEveryMetric(t *testing.T) {
	st := loaded(t)
	service := query.New(st)
	ctx := scoped(t, st, "T-001")

	for _, c := range []struct {
		metricID string
		value    int
		rows     int
	}{
		{"MET-01", 10, 17},
		{"MET-02", 22, 22},
		{"MET-03", 56900, 6},
		{"MET-04", 2941, 5},
		{"MET-05", 3200, 9},
		{"MET-06", 1199, 9},
	} {
		got, err := service.Work(ctx, c.metricID)
		if err != nil {
			t.Fatalf("work %s out: %v", c.metricID, err)
		}
		if got.Value != c.value || got.Rows != c.rows {
			t.Errorf("%s came out %d over %d row(s), want %d over %d",
				c.metricID, got.Value, got.Rows, c.value, c.rows)
		}
		if got.TenantID != "T-001" {
			t.Errorf("%s came out for tenant %q, want T-001", c.metricID, got.TenantID)
		}
	}
}

func TestWorkRefusals(t *testing.T) {
	st := loaded(t)
	service := query.New(st)
	ctx := scoped(t, st, "T-001")

	if _, err := service.Work(context.Background(), "MET-02"); err == nil {
		t.Error("a query with no scope on the context was accepted")
	} else if got := errs.CodeOf(err); got != errs.CodeNoScope {
		t.Errorf("no scope gave %q, want %q", got, errs.CodeNoScope)
	}
	if _, err := service.Work(ctx, "MET-99"); err == nil {
		t.Error("a metric that is not on the books was accepted")
	}
	if _, err := service.Work(ctx, "MET-07"); err == nil {
		t.Error("a metric the warehouse cannot work out was accepted")
	} else if got := errs.CodeOf(err); got != errs.CodeNotAggregatable {
		t.Errorf("an unworkable metric gave %q, want %q", got, errs.CodeNotAggregatable)
	}
}

func TestSeriesByDay(t *testing.T) {
	st := loaded(t)
	got, err := query.New(st).OverTime(scoped(t, st, "T-001"), "MET-02", window.GrainDay)
	if err != nil {
		t.Fatalf("cut MET-02 by day: %v", err)
	}

	if len(got.Points) != 2 {
		t.Fatalf("a two day scope gave %d point(s): %v", len(got.Points), labels(got))
	}
	want := []struct {
		label string
		rows  int
		value int
	}{
		{"2026-08-15", 5, 5},
		{"2026-08-16", 17, 17},
	}
	for i, w := range want {
		if got.Points[i].Label != w.label || got.Points[i].Rows != w.rows || got.Points[i].Value != w.value {
			t.Errorf("point %d came out %+v, want %s with %d row(s) and %d",
				i+1, got.Points[i], w.label, w.rows, w.value)
		}
	}
	if got.Rows != 22 {
		t.Errorf("the query read %d row(s), want 22", got.Rows)
	}
	if len(got.Outside) != 0 {
		t.Errorf("%d row(s) fell outside every day: %s", len(got.Outside), strings.Join(got.Outside, ","))
	}
}

func labels(out query.SeriesOut) []string {
	names := make([]string, 0, len(out.Points))
	for _, point := range out.Points {
		names = append(names, point.Label)
	}
	return names
}

func TestSeriesByDayOfAUniqueMetric(t *testing.T) {
	st := loaded(t)
	got, err := query.New(st).OverTime(scoped(t, st, "T-001"), "MET-01", window.GrainDay)
	if err != nil {
		t.Fatalf("cut MET-01 by day: %v", err)
	}
	if len(got.Points) != 2 {
		t.Fatalf("a two day scope gave %d point(s): %v", len(got.Points), labels(got))
	}
	if got.Points[0].Rows != 4 || got.Points[0].Value != 3 {
		t.Errorf("the fifteenth came out %d row(s) / %d actor(s), want 4 / 3",
			got.Points[0].Rows, got.Points[0].Value)
	}
	if got.Points[1].Rows != 13 || got.Points[1].Value != 10 {
		t.Errorf("the sixteenth came out %d row(s) / %d actor(s), want 13 / 10",
			got.Points[1].Rows, got.Points[1].Value)
	}
}

func TestSeriesByHour(t *testing.T) {
	st := loaded(t)
	held, err := scope.Of("T-001", window.DaySpan(st.Now()), "test", true)
	if err != nil {
		t.Fatalf("build a scope: %v", err)
	}
	got, err := query.New(st).OverTime(scope.With(context.Background(), held), "MET-02", window.GrainHour)
	if err != nil {
		t.Fatalf("cut MET-02 by hour: %v", err)
	}
	if len(got.Points) != 24 {
		t.Fatalf("one day by hour gave %d point(s), want 24", len(got.Points))
	}
	if got.Rows != 17 {
		t.Errorf("the query read %d row(s), want 17", got.Rows)
	}
	byLabel := map[string]int{}
	for _, point := range got.Points {
		byLabel[point.Label] = point.Rows
	}
	for label, want := range map[string]int{
		"2026-08-16 00": 0, "2026-08-16 01": 1, "2026-08-16 03": 1,
		"2026-08-16 07": 1, "2026-08-16 09": 3, "2026-08-16 13": 2,
	} {
		if got := byLabel[label]; got != want {
			t.Errorf("hour %s holds %d row(s), want %d", label, got, want)
		}
	}
}

func TestByDimension(t *testing.T) {
	st := loaded(t)
	service := query.New(st)
	ctx := scoped(t, st, "T-001")

	got, err := service.ByDimension(ctx, "MET-02", "channel")
	if err != nil {
		t.Fatalf("cut MET-02 by channel: %v", err)
	}
	if len(got.Groups) != 3 {
		t.Fatalf("MET-02 by channel gave %d group(s), want 3", len(got.Groups))
	}
	want := []struct {
		key   string
		rows  int
		value int
	}{
		{"应用商店", 9, 9},
		{"搜索", 7, 7},
		{"社交", 5, 5},
	}
	for i, w := range want {
		if got.Groups[i].Key != w.key || got.Groups[i].Rows != w.rows || got.Groups[i].Value != w.value {
			t.Errorf("group %d came out %+v, want %s with %d / %d", i+1, got.Groups[i], w.key, w.rows, w.value)
		}
	}
	if got.Missing != 1 {
		t.Errorf("%d row(s) carry no channel, want 1", got.Missing)
	}

	sums, err := service.ByDimension(ctx, "MET-03", "region")
	if err != nil {
		t.Fatalf("cut MET-03 by region: %v", err)
	}
	if len(sums.Groups) != 4 {
		t.Fatalf("MET-03 by region gave %d group(s), want 4", len(sums.Groups))
	}
	for i, w := range []struct {
		key   string
		value int
	}{{"华东", 28400}, {"华北", 16500}, {"华南", 4300}, {"西部", 7700}} {
		if sums.Groups[i].Key != w.key || sums.Groups[i].Value != w.value {
			t.Errorf("group %d came out %+v, want %s with %d", i+1, sums.Groups[i], w.key, w.value)
		}
	}

	if _, err := service.ByDimension(ctx, "MET-02", "nonsense"); err == nil {
		t.Error("a dimension that is not on the books was accepted")
	}
}

func TestDescribeCarriesTheTailInDropOrder(t *testing.T) {
	st := loaded(t)
	got, err := query.New(st).Describe(scoped(t, st, "T-001"), "MET-05")
	if err != nil {
		t.Fatalf("describe MET-05: %v", err)
	}

	if got.Count != 9 || got.Sum != 10790 || got.Min != -120 || got.Max != 3200 {
		t.Errorf("the summary came out %+v", got.Summary)
	}
	if got.Mean != 1199 || got.Median != 890 || got.P95 != 3200 || got.Spread != 3320 {
		t.Errorf("the summary came out %+v", got.Summary)
	}

	wantTail := []int{3200, 690, 1120, 890, -120}
	if len(got.Tail) != len(wantTail) {
		t.Fatalf("the tail holds %d value(s), want %d", len(got.Tail), len(wantTail))
	}
	for i, want := range wantTail {
		if got.Tail[i] != want {
			t.Errorf("tail value %d is %d, want %d: the tail is the last few values as they were dropped",
				i+1, got.Tail[i], want)
		}
	}
	wantRows := []string{"E-0027", "E-0029", "E-0033", "E-0038", "E-0041"}
	if strings.Join(got.TailRows, ",") != strings.Join(wantRows, ",") {
		t.Errorf("the tail rows are %s, want %s",
			strings.Join(got.TailRows, ","), strings.Join(wantRows, ","))
	}

	// The two lists have to line up: value i came off row i.
	for i := range got.Tail {
		row, err := st.Event(got.TailRows[i])
		if err != nil {
			t.Fatalf("read %s: %v", got.TailRows[i], err)
		}
		if row.Value != got.Tail[i] {
			t.Errorf("the tail says %s carries %d, but the row carries %d",
				got.TailRows[i], got.Tail[i], row.Value)
		}
	}
}

func TestRowsNeedPermission(t *testing.T) {
	st := loaded(t)
	service := query.New(st)

	got, err := service.Rows(scoped(t, st, "T-001"))
	if err != nil {
		t.Fatalf("read the raw rows: %v", err)
	}
	if len(got) != 37 {
		t.Errorf("T-001 has %d row(s) in the scope, want 37", len(got))
	}
	for _, event := range got {
		if event.TenantID != "T-001" {
			t.Errorf("row %s belongs to %s, not to the tenant the scope names",
				event.ID, event.TenantID)
		}
	}

	if _, err := service.Rows(scoped(t, st, "T-002")); err == nil {
		t.Error("a tenant that may not see raw rows was given them")
	} else if got := errs.CodeOf(err); got != errs.CodeNoScope {
		t.Errorf("refusing raw rows gave %q, want %q", got, errs.CodeNoScope)
	}
}

func TestWorkIsScopedToOneTenant(t *testing.T) {
	st := loaded(t)
	service := query.New(st)

	one, err := service.Work(scoped(t, st, "T-001"), "MET-02")
	if err != nil {
		t.Fatalf("work MET-02 out for T-001: %v", err)
	}
	two, err := service.Work(scoped(t, st, "T-002"), "MET-02")
	if err != nil {
		t.Fatalf("work MET-02 out for T-002: %v", err)
	}
	if one.Value == two.Value {
		t.Errorf("both tenants came out at %d; the scope is not narrowing anything", one.Value)
	}
	if one.Value != 22 || two.Value != 3 {
		t.Errorf("the tenants came out %d and %d, want 22 and 3", one.Value, two.Value)
	}

	all := len(st.ListEvents(store.EventFilter{SourceID: "SRC-01"}))
	if one.Value+two.Value != all {
		t.Errorf("the tenants add up to %d but SRC-01 dropped %d row(s)", one.Value+two.Value, all)
	}
}

func TestTenantsOfABatch(t *testing.T) {
	events := []model.Event{
		{ID: "E-01", TenantID: "T-002"},
		{ID: "E-02", TenantID: "T-001"},
		{ID: "E-03", TenantID: "T-002"},
	}
	got := query.Tenants(events)
	if fmt.Sprint(got) != "[T-001 T-002]" {
		t.Errorf("the batch covers %v, want [T-001 T-002]", got)
	}
	if got := query.Tenants(nil); len(got) != 0 {
		t.Errorf("an empty batch covers %v", got)
	}
}

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"zhibiao/internal/api"
	"zhibiao/internal/quality"
	"zhibiao/internal/query"
	"zhibiao/internal/report"
	"zhibiao/internal/seed"
	"zhibiao/internal/shard"
)

func server(t *testing.T) *api.Server {
	t.Helper()
	st, err := seed.Load()
	if err != nil {
		t.Fatalf("load the demonstration warehouse: %v", err)
	}
	queries := query.New(st)
	shards := shard.New(st)
	checks := quality.New(st)
	return api.New(api.Deps{
		Store:   st,
		Query:   queries,
		Shard:   shards,
		Quality: checks,
		Report:  report.New(st, queries, shards, checks),
	})
}

func get(t *testing.T, s *api.Server, path string, into any) int {
	t.Helper()
	return scopedGet(t, s, path, "", "", into)
}

func scopedGet(t *testing.T, s *api.Server, path, actor, tenant string, into any) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if actor != "" {
		req.Header.Set("X-Actor", actor)
	}
	if tenant != "" {
		req.Header.Set("X-Tenant", tenant)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if into != nil && rec.Code < 400 {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("read %s as JSON: %v (%s)", path, err, rec.Body.String())
		}
	}
	return rec.Code
}

func TestHealthz(t *testing.T) {
	var body map[string]string
	if code := get(t, server(t), "/healthz", &body); code != http.StatusOK {
		t.Fatalf("GET /healthz answered %d", code)
	}
	if body["status"] != "ok" {
		t.Errorf("GET /healthz said %q", body["status"])
	}
}

func TestCatalogueRoutes(t *testing.T) {
	s := server(t)
	for _, c := range []struct {
		path string
		want int
	}{
		{"/api/sources", 4},
		{"/api/sources?feeding=1", 3},
		{"/api/metrics", 7},
		{"/api/metrics?kind=count", 1},
		{"/api/dims", 3},
		{"/api/tenants", 2},
		{"/api/shards", 4},
	} {
		var rows []map[string]any
		if code := get(t, s, c.path, &rows); code != http.StatusOK {
			t.Fatalf("GET %s answered %d", c.path, code)
		}
		if len(rows) != c.want {
			t.Errorf("GET %s gave %d row(s), want %d", c.path, len(rows), c.want)
		}
	}

	var source map[string]any
	if code := get(t, s, "/api/sources/SRC-03", &source); code != http.StatusOK {
		t.Fatalf("GET /api/sources/SRC-03 answered %d", code)
	}
	if source["stale"] != true {
		t.Errorf("SRC-03 stale = %v, want true", source["stale"])
	}
	if code := get(t, s, "/api/sources/SRC-99", nil); code != http.StatusNotFound {
		t.Errorf("GET /api/sources/SRC-99 answered %d, want 404", code)
	}
	if code := get(t, s, "/api/metrics/MET-99", nil); code != http.StatusNotFound {
		t.Errorf("GET /api/metrics/MET-99 answered %d, want 404", code)
	}
	if code := get(t, s, "/api/dims/nonsense", nil); code != http.StatusNotFound {
		t.Errorf("GET /api/dims/nonsense answered %d, want 404", code)
	}
}

func TestBucketsRoute(t *testing.T) {
	s := server(t)

	var body struct {
		Grain  string   `json:"grain"`
		From   string   `json:"from"`
		To     string   `json:"to"`
		Days   int      `json:"days"`
		Count  int      `json:"count"`
		Labels []string `json:"labels"`
	}
	if code := get(t, s, "/api/buckets?grain=day&days=2", &body); code != http.StatusOK {
		t.Fatalf("GET /api/buckets answered %d", code)
	}
	if body.Count != 2 {
		t.Fatalf("a two day span gave %d bucket(s), want 2: %v", body.Count, body.Labels)
	}
	if want := "2026-08-15,2026-08-16"; strings.Join(body.Labels, ",") != want {
		t.Errorf("the buckets came out %s, want %s", strings.Join(body.Labels, ","), want)
	}
	if body.From != "2026-08-15 00:00" || body.To != "2026-08-17 00:00" {
		t.Errorf("the span runs %s ~ %s, want 2026-08-15 00:00 ~ 2026-08-17 00:00", body.From, body.To)
	}

	var hourly struct {
		Count  int      `json:"count"`
		Labels []string `json:"labels"`
	}
	if code := get(t, s, "/api/buckets?grain=hour&days=1", &hourly); code != http.StatusOK {
		t.Fatalf("GET /api/buckets by hour answered %d", code)
	}
	if hourly.Count != 24 {
		t.Errorf("one day by hour gave %d bucket(s), want 24", hourly.Count)
	}
	if code := get(t, s, "/api/buckets?grain=fortnight", nil); code != http.StatusBadRequest {
		t.Errorf("a grain the warehouse does not cut by answered %d, want 400", code)
	}
}

func TestOverviewRoute(t *testing.T) {
	var body struct {
		Sources    int `json:"sources"`
		Rows       int `json:"rows"`
		Days       int `json:"days"`
		TodayRows  int `json:"today_rows"`
		Faults     int `json:"faults"`
		FaultKinds int `json:"fault_kinds"`
	}
	if code := get(t, server(t), "/api/report/overview", &body); code != http.StatusOK {
		t.Fatalf("GET /api/report/overview answered %d", code)
	}
	if body.Sources != 4 || body.Rows != 44 || body.Days != 2 ||
		body.TodayRows != 36 || body.Faults != 9 || body.FaultKinds != 4 {
		t.Errorf("the overview came out %+v", body)
	}
}

func TestHealthRoute(t *testing.T) {
	var body struct {
		Rows     int `json:"rows"`
		Clean    int `json:"clean"`
		Faults   int `json:"faults"`
		Kinds    int `json:"kinds"`
		Findings []struct {
			Code string `json:"code"`
			Rows int    `json:"rows"`
		} `json:"findings"`
	}
	if code := get(t, server(t), "/api/report/health", &body); code != http.StatusOK {
		t.Fatalf("GET /api/report/health answered %d", code)
	}
	if body.Rows != 36 || body.Clean != 27 || body.Faults != 9 || body.Kinds != 4 {
		t.Errorf("the day came out %+v", body)
	}
	if len(body.Findings) != 4 {
		t.Fatalf("the day holds %d finding(s), want 4", len(body.Findings))
	}
	if body.Findings[0].Code != "SOURCE_STALE" || body.Findings[0].Rows != 5 {
		t.Errorf("the worst finding is %s over %d row(s), want SOURCE_STALE over 5",
			body.Findings[0].Code, body.Findings[0].Rows)
	}
}

func TestQuietRoute(t *testing.T) {
	var body struct {
		Findings []map[string]any `json:"findings"`
		Kinds    int              `json:"kinds"`
	}
	if code := get(t, server(t), "/api/report/quiet", &body); code != http.StatusOK {
		t.Fatalf("GET /api/report/quiet answered %d", code)
	}
	if body.Kinds != 1 || len(body.Findings) != 1 {
		t.Errorf("the quiet sources came out %d kind(s) in %d line(s), want 1 and 1",
			body.Kinds, len(body.Findings))
	}
}

func TestScopedRoutesNeedHeaders(t *testing.T) {
	s := server(t)
	for _, path := range []string{
		"/api/query/rows", "/api/query/metrics/MET-02", "/api/query/board",
		"/api/query/metrics/MET-02/series", "/api/query/metrics/MET-02/fan",
	} {
		if code := get(t, s, path, nil); code != http.StatusForbidden {
			t.Errorf("GET %s with no headers answered %d, want 403", path, code)
		}
		if code := scopedGet(t, s, path, "tester", "", nil); code != http.StatusForbidden {
			t.Errorf("GET %s with no tenant answered %d, want 403", path, code)
		}
		if code := scopedGet(t, s, path, "tester", "T-099", nil); code != http.StatusNotFound {
			t.Errorf("GET %s for a tenant that is not on the books answered %d, want 404", path, code)
		}
	}
}

func TestWorkOverHTTP(t *testing.T) {
	s := server(t)
	var figure struct {
		MetricID string `json:"metric_id"`
		Value    int    `json:"value"`
		Rows     int    `json:"rows"`
		TenantID string `json:"tenant_id"`
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-02", "tester", "T-001", &figure); code != http.StatusOK {
		t.Fatalf("GET a metric answered %d", code)
	}
	if figure.Value != 22 || figure.Rows != 22 || figure.TenantID != "T-001" {
		t.Errorf("MET-02 came out %+v, want 22 over 22 rows for T-001", figure)
	}

	if code := scopedGet(t, s, "/api/query/metrics/MET-07", "tester", "T-001", nil); code != http.StatusConflict {
		t.Errorf("a metric that cannot be worked out answered %d, want 409", code)
	}
}

func TestSeriesOverHTTP(t *testing.T) {
	s := server(t)
	var body struct {
		Grain  string `json:"grain"`
		Rows   int    `json:"rows"`
		Points []struct {
			Label string `json:"label"`
			Rows  int    `json:"rows"`
			Value int    `json:"value"`
		} `json:"points"`
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-02/series?grain=day", "tester", "T-001", &body); code != http.StatusOK {
		t.Fatalf("GET a day series answered %d", code)
	}
	if len(body.Points) != 2 {
		t.Fatalf("a two day scope gave %d point(s), want 2", len(body.Points))
	}
	if body.Points[0].Label != "2026-08-15" || body.Points[0].Value != 5 {
		t.Errorf("the first day came out %+v, want 2026-08-15 with 5", body.Points[0])
	}
	if body.Points[1].Label != "2026-08-16" || body.Points[1].Value != 17 {
		t.Errorf("the second day came out %+v, want 2026-08-16 with 17", body.Points[1])
	}
	if body.Rows != 22 {
		t.Errorf("the series read %d row(s), want 22", body.Rows)
	}
}

func TestDescribeOverHTTP(t *testing.T) {
	s := server(t)
	var body struct {
		Count    int      `json:"count"`
		Median   int      `json:"median"`
		P95      int      `json:"p95"`
		Tail     []int    `json:"tail"`
		TailRows []string `json:"tail_rows"`
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-05/describe", "tester", "T-001", &body); code != http.StatusOK {
		t.Fatalf("GET a description answered %d", code)
	}
	if body.Count != 9 || body.Median != 890 || body.P95 != 3200 {
		t.Errorf("the description came out %+v", body)
	}
	wantTail := []int{3200, 690, 1120, 890, -120}
	if len(body.Tail) != len(wantTail) {
		t.Fatalf("the tail holds %d value(s), want %d", len(body.Tail), len(wantTail))
	}
	for i, want := range wantTail {
		if body.Tail[i] != want {
			t.Errorf("tail value %d is %d, want %d", i+1, body.Tail[i], want)
		}
	}
	if want := "E-0027,E-0029,E-0033,E-0038,E-0041"; strings.Join(body.TailRows, ",") != want {
		t.Errorf("the tail rows are %s, want %s", strings.Join(body.TailRows, ","), want)
	}
}

func TestCutOverHTTP(t *testing.T) {
	s := server(t)
	var body struct {
		DimID  string `json:"dim_id"`
		Rows   int    `json:"rows"`
		Groups []struct {
			Key   string `json:"key"`
			Value int    `json:"value"`
		} `json:"groups"`
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-02/cut?dim_id=channel", "tester", "T-001", &body); code != http.StatusOK {
		t.Fatalf("GET a cut answered %d", code)
	}
	if len(body.Groups) != 3 {
		t.Fatalf("the cut gave %d group(s), want 3", len(body.Groups))
	}
	if body.Groups[0].Key != "应用商店" || body.Groups[0].Value != 9 {
		t.Errorf("the first group came out %+v, want 应用商店 with 9", body.Groups[0])
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-02/cut", "tester", "T-001", nil); code != http.StatusBadRequest {
		t.Errorf("a cut with no dimension answered %d, want 400", code)
	}
}

func TestFanOverHTTP(t *testing.T) {
	s := server(t)
	var body struct {
		Scan struct {
			Shards int `json:"shards"`
			Rows   int `json:"rows"`
			Sum    int `json:"sum"`
			Loaded int `json:"loaded"`
			Slices []struct {
				ShardID string `json:"shard_id"`
				Rows    int    `json:"rows"`
			} `json:"slices"`
		} `json:"scan"`
		Named  bool `json:"named"`
		Blanks int  `json:"blanks"`
	}
	if code := scopedGet(t, s, "/api/query/metrics/MET-02/fan", "tester", "T-001", &body); code != http.StatusOK {
		t.Fatalf("GET a fan out answered %d", code)
	}
	if !body.Named {
		t.Errorf("%d of %d shard place(s) were never written", body.Blanks, body.Scan.Shards)
	}
	if body.Scan.Shards != 4 || len(body.Scan.Slices) != 4 {
		t.Fatalf("the fan out covered %d shard(s) in %d place(s), want 4 and 4",
			body.Scan.Shards, len(body.Scan.Slices))
	}
	for i, want := range []string{"SH-1", "SH-2", "SH-3", "SH-4"} {
		if body.Scan.Slices[i].ShardID != want {
			t.Errorf("place %d holds %q, want %q", i+1, body.Scan.Slices[i].ShardID, want)
		}
	}
	if body.Scan.Rows != 37 || body.Scan.Sum != 117990 || body.Scan.Loaded != 3 {
		t.Errorf("the fan out came out %d row(s) / sum %d / %d loaded, want 37 / 117990 / 3",
			body.Scan.Rows, body.Scan.Sum, body.Scan.Loaded)
	}
}

func TestBoardOverHTTP(t *testing.T) {
	s := server(t)
	var body struct {
		Scope   string `json:"scope"`
		Figures []struct {
			MetricID string `json:"metric_id"`
			Value    int    `json:"value"`
		} `json:"figures"`
		Refused []struct {
			Code string `json:"code"`
			Rows int    `json:"rows"`
		} `json:"refused"`
	}
	if code := scopedGet(t, s, "/api/query/board", "tester", "T-001", &body); code != http.StatusOK {
		t.Fatalf("GET the board answered %d", code)
	}
	if len(body.Figures) != 6 {
		t.Fatalf("the board worked out %d metric(s), want 6", len(body.Figures))
	}
	if len(body.Refused) != 1 || body.Refused[0].Code != "NOT_AGGREGATABLE" {
		t.Errorf("the board refused %v, want one NOT_AGGREGATABLE", body.Refused)
	}
	if !strings.Contains(body.Scope, "T-001") {
		t.Errorf("the board's scope reads %q", body.Scope)
	}
}

func TestRowsOverHTTP(t *testing.T) {
	s := server(t)
	var rows []map[string]any
	if code := scopedGet(t, s, "/api/query/rows", "tester", "T-001", &rows); code != http.StatusOK {
		t.Fatalf("GET the raw rows answered %d", code)
	}
	if len(rows) != 37 {
		t.Errorf("T-001 has %d row(s) in the scope, want 37", len(rows))
	}
	for _, row := range rows {
		if row["tenant_id"] != "T-001" {
			t.Errorf("row %v belongs to %v, not to the tenant the scope names", row["id"], row["tenant_id"])
		}
	}
	if code := scopedGet(t, s, "/api/query/rows", "tester", "T-002", nil); code != http.StatusForbidden {
		t.Errorf("a tenant that may not see raw rows answered %d, want 403", code)
	}
}

func TestRowsCarryTheirOwnDay(t *testing.T) {
	s := server(t)
	var rows []struct {
		ID  string `json:"id"`
		At  string `json:"at"`
		Day string `json:"day"`
	}
	if code := scopedGet(t, s, "/api/query/rows", "tester", "T-001", &rows); code != http.StatusOK {
		t.Fatalf("GET the raw rows answered %d", code)
	}
	want := map[string]string{
		"E-0009": "2026-08-16", "E-0011": "2026-08-16", "E-0013": "2026-08-16",
		"E-0016": "2026-08-16", "E-0043": "2026-08-16", "E-0007": "2026-08-15",
	}
	for _, row := range rows {
		if day, ok := want[row.ID]; ok && row.Day != day {
			t.Errorf("%s dropped at %s is filed under %q, want %q", row.ID, row.At, row.Day, day)
		}
	}
}

func TestListShapesAreAlwaysArrays(t *testing.T) {
	s := server(t)
	for _, path := range []string{
		"/api/sources?state=nonsense", "/api/metrics?kind=nonsense", "/api/dims",
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s answered %d", path, rec.Code)
		}
		if body := strings.TrimSpace(rec.Body.String()); !strings.HasPrefix(body, "[") {
			t.Errorf("GET %s rendered as %s, want an array", path, body)
		}
	}
}

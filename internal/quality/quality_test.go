package quality_test

import (
	"strings"
	"testing"

	"zhibiao/internal/errs"
	"zhibiao/internal/quality"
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

func show(findings []quality.Finding) string {
	parts := make([]string, 0, len(findings))
	for _, finding := range findings {
		parts = append(parts, finding.Code+"="+itoa(finding.Rows))
	}
	return strings.Join(parts, ",")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestCheckFoldsFindingsByKind(t *testing.T) {
	st := loaded(t)
	got, err := quality.New(st).Check(window.DaySpan(st.Now()))
	if err != nil {
		t.Fatalf("check the day: %v", err)
	}

	if got.Rows != 36 {
		t.Errorf("the day holds %d row(s), want 36", got.Rows)
	}
	if got.Clean != 27 {
		t.Errorf("%d row(s) are clean, want 27", got.Clean)
	}
	if got.Faults != 9 {
		t.Errorf("%d row(s) have something wrong with them, want 9", got.Faults)
	}
	if got.Kinds != 4 {
		t.Errorf("the day holds %d kind(s) of problem, want 4", got.Kinds)
	}

	want := "SOURCE_STALE=5,VALUE_MISSING=2,DUPLICATE_ROW=1,VALUE_OUT_OF_RANGE=1"
	if show(got.Findings) != want {
		t.Errorf("the findings came out\n  %s\nwant\n  %s\nfindings of the same kind belong on one line",
			show(got.Findings), want)
	}
}

func TestCheckNamesTheFirstRowOfEachKind(t *testing.T) {
	st := loaded(t)
	got, err := quality.New(st).Check(window.DaySpan(st.Now()))
	if err != nil {
		t.Fatalf("check the day: %v", err)
	}

	want := map[string]string{
		"SOURCE_STALE":       "E-0013",
		"VALUE_MISSING":      "E-0039",
		"VALUE_OUT_OF_RANGE": "E-0041",
		"DUPLICATE_ROW":      "E-0042",
	}
	for _, finding := range got.Findings {
		if finding.FirstRow != want[finding.Code] {
			t.Errorf("%s was first found on %q, want %q",
				finding.Code, finding.FirstRow, want[finding.Code])
		}
		if !finding.AboutTheData {
			t.Errorf("%s is not reported as being about the data", finding.Code)
		}
	}
}

func TestCheckOfTheWholeWarehouse(t *testing.T) {
	st := loaded(t)
	span := window.Span{
		From: window.StartOfDay(st.Now()).AddDate(0, 0, -1),
		To:   window.StartOfDay(st.Now()).AddDate(0, 0, 1),
	}
	got, err := quality.New(st).Check(span)
	if err != nil {
		t.Fatalf("check two days: %v", err)
	}
	if got.Rows != 44 {
		t.Errorf("two days hold %d row(s), want 44", got.Rows)
	}
	if got.Kinds != 4 {
		t.Errorf("two days hold %d kind(s) of problem, want 4", got.Kinds)
	}
	if got.Faults+got.Clean != got.Rows {
		t.Errorf("%d clean plus %d faulty is not %d rows", got.Clean, got.Faults, got.Rows)
	}
}

func TestFoldOfManyFailuresOfFewKinds(t *testing.T) {
	faults := make([]error, 0, 30)
	for i := 0; i < 10; i++ {
		faults = append(faults, errs.New(errs.CodeValueMissing, "row %d names no actor", i))
	}
	for i := 0; i < 7; i++ {
		faults = append(faults, errs.New(errs.CodeDuplicateRow, "row %d repeats itself", i))
	}
	for i := 0; i < 3; i++ {
		faults = append(faults, errs.New(errs.CodeSourceStale, "source %d has gone quiet", i))
	}

	got := quality.Fold(faults)
	if want := "VALUE_MISSING=10,DUPLICATE_ROW=7,SOURCE_STALE=3"; show(got) != want {
		t.Errorf("the fold came out\n  %s\nwant\n  %s", show(got), want)
	}
	if quality.Kinds(got) != 3 {
		t.Errorf("the fold holds %d kind(s), want 3", quality.Kinds(got))
	}
	total := 0
	for _, finding := range got {
		total += finding.Rows
	}
	if total != len(faults) {
		t.Errorf("the fold counts %d failure(s), want %d", total, len(faults))
	}
}

func TestFoldOfOneFailure(t *testing.T) {
	got := quality.Fold([]error{errs.New(errs.CodeNotAggregatable, "metric MET-07 cannot be worked out")})
	if len(got) != 1 || got[0].Rows != 1 {
		t.Fatalf("one failure folded into %v", got)
	}
	if got[0].Code != "NOT_AGGREGATABLE" {
		t.Errorf("the line is named %q, want NOT_AGGREGATABLE", got[0].Code)
	}
	if got[0].AboutTheData {
		t.Error("an unworkable metric is reported as being about the data")
	}
}

func TestFoldSkipsNothings(t *testing.T) {
	got := quality.Fold([]error{nil, errs.New(errs.CodeNoRows, "nothing"), nil})
	if want := "NO_ROWS=1"; show(got) != want {
		t.Errorf("the fold came out %s, want %s", show(got), want)
	}
	if len(quality.Fold(nil)) != 0 {
		t.Error("an empty batch folded into something")
	}
	if quality.Kinds(nil) != 0 {
		t.Error("an empty batch holds kinds")
	}
}

func TestFoldRowNamesAreCodes(t *testing.T) {
	got := quality.Fold([]error{
		errs.New(errs.CodeValueMissing, "row E-0039 names no actor"),
		errs.New(errs.CodeValueMissing, "row E-0040 carries no dimension at all"),
	})
	if len(got) != 1 {
		t.Fatalf("two failures of one kind folded into %d line(s)", len(got))
	}
	if got[0].Code != "VALUE_MISSING" {
		t.Errorf("the line is named %q, want VALUE_MISSING", got[0].Code)
	}
	if !strings.Contains(got[0].Detail, "E-0039") {
		t.Errorf("the line's sentence is %q, want the first row it was found on", got[0].Detail)
	}
}

func TestSourcesThatHaveGoneQuiet(t *testing.T) {
	st := loaded(t)
	got := quality.New(st).Sources()
	if len(got) != 1 {
		t.Fatalf("%d kind(s) of quiet source, want 1: %s", len(got), show(got))
	}
	if got[0].Code != "SOURCE_STALE" || got[0].Rows != 1 {
		t.Errorf("the quiet sources came out %+v, want one SOURCE_STALE", got[0])
	}
	if !strings.Contains(got[0].Detail, "SRC-03") {
		t.Errorf("the quiet source is %q, want SRC-03 named", got[0].Detail)
	}
}

func TestCheckRefusals(t *testing.T) {
	st := loaded(t)
	service := quality.New(st)
	bad := window.Span{From: st.Now(), To: st.Now()}
	if _, err := service.Check(bad); err == nil {
		t.Error("a span that closes when it opens was accepted")
	}
}

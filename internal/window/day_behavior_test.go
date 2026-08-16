package window_test

import (
	"strings"
	"testing"
	"time"

	"zhibiao/internal/model"
	"zhibiao/internal/window"
)

func at(day, hour, minute int) time.Time {
	return model.At(2026, 8, day, hour, minute)
}

// TestDayBucketsRunFromMidnight is the plain statement of what a day is: the
// bucket an instant falls in opens at midnight of that instant's own calendar day,
// read in the warehouse's zone.
func TestDayBucketsRunFromMidnight(t *testing.T) {
	for _, c := range []struct {
		hour, minute int
		want         string
		start        string
	}{
		{0, 0, "2026-08-16", "2026-08-16 00:00"},
		{0, 1, "2026-08-16", "2026-08-16 00:00"},
		{1, 15, "2026-08-16", "2026-08-16 00:00"},
		{5, 30, "2026-08-16", "2026-08-16 00:00"},
		{7, 55, "2026-08-16", "2026-08-16 00:00"},
		{7, 59, "2026-08-16", "2026-08-16 00:00"},
		{8, 0, "2026-08-16", "2026-08-16 00:00"},
		{8, 10, "2026-08-16", "2026-08-16 00:00"},
		{13, 55, "2026-08-16", "2026-08-16 00:00"},
		{23, 59, "2026-08-16", "2026-08-16 00:00"},
	} {
		got, err := window.Of(at(16, c.hour, c.minute), window.GrainDay)
		if err != nil {
			t.Fatalf("bucket %02d:%02d: %v", c.hour, c.minute, err)
		}
		if got.Label != c.want {
			t.Errorf("%02d:%02d falls in day %q, want %q: a day runs from midnight in the warehouse's zone",
				c.hour, c.minute, got.Label, c.want)
		}
		if stamp := model.Stamp(got.Start); stamp != c.start {
			t.Errorf("%02d:%02d falls in a day opening at %s, want %s", c.hour, c.minute, stamp, c.start)
		}
	}
}

func TestDayBucketsOfTheSmallHours(t *testing.T) {
	// Anything before eight in the morning is the part a warehouse eight hours
	// ahead of UTC has to be careful with.
	for hour := 0; hour < 8; hour++ {
		got, err := window.Of(at(16, hour, 30), window.GrainDay)
		if err != nil {
			t.Fatalf("bucket %02d:30: %v", hour, err)
		}
		if got.Label != "2026-08-16" {
			t.Errorf("%02d:30 on the sixteenth was filed under %q, want 2026-08-16",
				hour, got.Label)
		}
	}
}

func TestDayBucketOpensAndCloses(t *testing.T) {
	got, err := window.Of(at(16, 3, 5), window.GrainDay)
	if err != nil {
		t.Fatalf("bucket: %v", err)
	}
	if stamp := model.Stamp(got.Start); stamp != "2026-08-16 00:00" {
		t.Errorf("the day opens at %s, want 2026-08-16 00:00", stamp)
	}
	if stamp := model.Stamp(got.End()); stamp != "2026-08-17 00:00" {
		t.Errorf("the day closes at %s, want 2026-08-17 00:00", stamp)
	}
	if !got.Holds(at(16, 0, 0)) {
		t.Error("the day does not hold midnight, the instant it opens on")
	}
	if !got.Holds(at(16, 23, 59)) {
		t.Error("the day does not hold 23:59")
	}
	if got.Holds(at(17, 0, 0)) {
		t.Error("the day holds the next midnight, the instant it closes on")
	}
	if got.Holds(at(15, 23, 59)) {
		t.Error("the day holds the minute before it opens")
	}
}

func TestDayBucketsAgreeWithStartOfDay(t *testing.T) {
	// The bucket a day query lands in and the instant a day span opens have to be
	// the same instant, or a report and its own span disagree.
	for hour := 0; hour < 24; hour++ {
		instant := at(16, hour, 20)
		bucket, err := window.Of(instant, window.GrainDay)
		if err != nil {
			t.Fatalf("bucket %02d:20: %v", hour, err)
		}
		if !bucket.Start.Equal(window.StartOfDay(instant)) {
			t.Errorf("at %02d:20 the day bucket opens at %s but the day opens at %s",
				hour, model.Stamp(bucket.Start), model.Stamp(window.StartOfDay(instant)))
		}
	}
}

func TestHourBucketsAreUntouched(t *testing.T) {
	// Hours are the control: they line up with a whole number of hours from UTC,
	// so they come out right whichever way they are worked out.
	for _, c := range []struct {
		hour, minute int
		want         string
	}{
		{0, 5, "2026-08-16 00"},
		{3, 5, "2026-08-16 03"},
		{7, 55, "2026-08-16 07"},
		{8, 10, "2026-08-16 08"},
		{13, 52, "2026-08-16 13"},
		{23, 59, "2026-08-16 23"},
	} {
		got, err := window.Of(at(16, c.hour, c.minute), window.GrainHour)
		if err != nil {
			t.Fatalf("bucket %02d:%02d: %v", c.hour, c.minute, err)
		}
		if got.Label != c.want {
			t.Errorf("%02d:%02d falls in hour %q, want %q", c.hour, c.minute, got.Label, c.want)
		}
	}
}

func TestDaySeriesOverTwoDays(t *testing.T) {
	span := window.Span{From: at(15, 0, 0), To: at(17, 0, 0)}
	got, err := window.Series(span, window.GrainDay)
	if err != nil {
		t.Fatalf("build the series: %v", err)
	}

	want := []string{"2026-08-15", "2026-08-16"}
	if labels := window.Labels(got); strings.Join(labels, ",") != strings.Join(want, ",") {
		t.Errorf("the series came out %s, want %s: a two day span holds exactly two days",
			strings.Join(labels, ","), strings.Join(want, ","))
	}
	if len(got) != 2 {
		t.Fatalf("the series holds %d bucket(s), want 2", len(got))
	}
	if stamp := model.Stamp(got[0].Start); stamp != "2026-08-15 00:00" {
		t.Errorf("the first day opens at %s, want 2026-08-15 00:00", stamp)
	}
	if stamp := model.Stamp(got[1].Start); stamp != "2026-08-16 00:00" {
		t.Errorf("the second day opens at %s, want 2026-08-16 00:00", stamp)
	}
}

func TestDaySeriesOfOneDay(t *testing.T) {
	got, err := window.Series(window.DaySpan(at(16, 14, 0)), window.GrainDay)
	if err != nil {
		t.Fatalf("build the series: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("one day gave %d bucket(s): %s", len(got), strings.Join(window.Labels(got), ","))
	}
	if got[0].Label != "2026-08-16" {
		t.Errorf("the one day is %q, want 2026-08-16", got[0].Label)
	}
}

func TestDaySeriesNeverReachesBackADay(t *testing.T) {
	// Every bucket of a series has to lie inside the span it was cut from.
	span := window.Span{From: at(15, 0, 0), To: at(17, 0, 0)}
	got, err := window.Series(span, window.GrainDay)
	if err != nil {
		t.Fatalf("build the series: %v", err)
	}
	for _, bucket := range got {
		if bucket.Start.Before(span.From) {
			t.Errorf("bucket %q opens at %s, before the span opens at %s",
				bucket.Label, model.Stamp(bucket.Start), model.Stamp(span.From))
		}
		if !bucket.Start.Before(span.To) {
			t.Errorf("bucket %q opens at %s, after the span closes at %s",
				bucket.Label, model.Stamp(bucket.Start), model.Stamp(span.To))
		}
	}
}

func TestDayBucketiseFilesTheSmallHoursUnderTheirOwnDay(t *testing.T) {
	events := []model.Event{
		{ID: "E-01", At: at(15, 19, 40)},
		{ID: "E-02", At: at(15, 20, 2)},
		{ID: "E-03", At: at(16, 1, 15)},
		{ID: "E-04", At: at(16, 3, 5)},
		{ID: "E-05", At: at(16, 5, 30)},
		{ID: "E-06", At: at(16, 7, 55)},
		{ID: "E-07", At: at(16, 8, 10)},
		{ID: "E-08", At: at(16, 13, 55)},
	}
	span := window.Span{From: at(15, 0, 0), To: at(17, 0, 0)}

	filed, outside, err := window.Bucketise(events, span, window.GrainDay)
	if err != nil {
		t.Fatalf("file the rows: %v", err)
	}
	if len(outside) != 0 {
		t.Errorf("%d row(s) fell outside every day: %s", len(outside), strings.Join(outside, ","))
	}
	if len(filed) != 2 {
		t.Fatalf("the rows were filed under %d day(s), want 2", len(filed))
	}
	if got := len(filed["2026-08-15"]); got != 2 {
		t.Errorf("the fifteenth holds %d row(s), want 2", got)
	}
	if got := len(filed["2026-08-16"]); got != 6 {
		t.Errorf("the sixteenth holds %d row(s), want 6: four of them are before eight in the morning",
			got)
	}

	for _, id := range []string{"E-03", "E-04", "E-05", "E-06"} {
		found := false
		for _, event := range filed["2026-08-16"] {
			if event.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("%s was dropped on the sixteenth but is not filed under it", id)
		}
	}
}

func TestDayBucketiseCoversEveryRow(t *testing.T) {
	events := make([]model.Event, 0, 24)
	for hour := 0; hour < 24; hour++ {
		events = append(events, model.Event{ID: "E-" + string(rune('a'+hour)), At: at(16, hour, 10)})
	}
	span := window.DaySpan(at(16, 14, 0))

	buckets, err := window.Series(span, window.GrainDay)
	if err != nil {
		t.Fatalf("build the series: %v", err)
	}
	if !window.Covers(buckets, events) {
		t.Error("a whole day's rows are not all covered by that day's bucket")
	}

	filed, outside, err := window.Bucketise(events, span, window.GrainDay)
	if err != nil {
		t.Fatalf("file the rows: %v", err)
	}
	if len(outside) != 0 {
		t.Errorf("%d of a day's own rows fell outside it: %s", len(outside), strings.Join(outside, ","))
	}
	if got := len(filed["2026-08-16"]); got != 24 {
		t.Errorf("the day holds %d of its 24 rows", got)
	}
}

func TestDayFindByOpeningInstant(t *testing.T) {
	span := window.Span{From: at(15, 0, 0), To: at(17, 0, 0)}
	buckets, err := window.Series(span, window.GrainDay)
	if err != nil {
		t.Fatalf("build the series: %v", err)
	}
	if got := window.Find(buckets, at(15, 0, 0)); got != 0 {
		t.Errorf("the day opening at 2026-08-15 00:00 is at index %d, want 0", got)
	}
	if got := window.Find(buckets, at(16, 0, 0)); got != 1 {
		t.Errorf("the day opening at 2026-08-16 00:00 is at index %d, want 1", got)
	}
	if got := window.Find(buckets, at(16, 8, 0)); got != -1 {
		t.Errorf("a day opening at 08:00 was found at index %d, want none", got)
	}
}

func TestDaySpanAndDays(t *testing.T) {
	span := window.DaySpan(at(16, 14, 0))
	if stamp := model.Stamp(span.From); stamp != "2026-08-16 00:00" {
		t.Errorf("the day span opens at %s, want 2026-08-16 00:00", stamp)
	}
	if stamp := model.Stamp(span.To); stamp != "2026-08-17 00:00" {
		t.Errorf("the day span closes at %s, want 2026-08-17 00:00", stamp)
	}
	if got := span.Days(); got != 1 {
		t.Errorf("one day span covers %d day(s), want 1", got)
	}
	if got := (window.Span{From: at(15, 0, 0), To: at(17, 0, 0)}).Days(); got != 2 {
		t.Errorf("a two day span covers %d day(s), want 2", got)
	}
	if got := (window.Span{From: at(16, 5, 0), To: at(16, 6, 0)}).Days(); got != 1 {
		t.Errorf("an hour inside one day covers %d day(s), want 1", got)
	}
}

func TestDayBucketRefusals(t *testing.T) {
	if _, err := window.Of(at(16, 0, 0), window.Grain("fortnight")); err == nil {
		t.Error("a grain the warehouse does not cut by was accepted")
	}
	if _, err := window.Series(window.Span{From: at(16, 0, 0), To: at(16, 0, 0)}, window.GrainDay); err == nil {
		t.Error("a span that closes when it opens was accepted")
	}
	if _, err := window.Series(window.Span{From: at(17, 0, 0), To: at(16, 0, 0)}, window.GrainDay); err == nil {
		t.Error("a span that closes before it opens was accepted")
	}
	if !window.KnownGrain(window.GrainDay) || !window.KnownGrain(window.GrainHour) {
		t.Error("the warehouse does not know its own grains")
	}
	if window.KnownGrain(window.Grain("week")) {
		t.Error("the warehouse claims to cut by weeks")
	}
	if got := window.GrainLabel(window.GrainDay); got != "天" {
		t.Errorf("the day grain prints as %q", got)
	}
}

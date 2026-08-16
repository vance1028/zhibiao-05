package model_test

import (
	"testing"
	"time"

	"zhibiao/internal/model"
)

func TestStampsAndLabels(t *testing.T) {
	at := model.At(2026, 8, 16, 3, 5)
	if got := model.Stamp(at); got != "2026-08-16 03:05" {
		t.Errorf("the instant prints as %q", got)
	}
	if got := model.DayLabel(at); got != "2026-08-16" {
		t.Errorf("the day prints as %q, want 2026-08-16: the small hours belong to their own day", got)
	}
	if got := model.HourLabel(at); got != "2026-08-16 03" {
		t.Errorf("the hour prints as %q", got)
	}
}

func TestParseStamp(t *testing.T) {
	got, err := model.ParseStamp("2026-08-16T03:05:00+08:00")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !got.Equal(model.At(2026, 8, 16, 3, 5)) {
		t.Errorf("%s does not stand for the same instant as the built one", got.Format(time.RFC3339))
	}
	if got := model.DayLabel(got); got != "2026-08-16" {
		t.Errorf("the parsed instant falls on %q, want 2026-08-16", got)
	}
	for _, text := range []string{"", "nonsense", "2026-08-16 03:05", "2026-13-40T00:00:00Z"} {
		if _, err := model.ParseStamp(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}

func TestSourceFeedingAndStale(t *testing.T) {
	now := model.At(2026, 8, 16, 14, 0)
	for _, c := range []struct {
		state   model.SourceState
		lastAt  time.Time
		feeding bool
		stale   bool
	}{
		{model.SourceLive, model.At(2026, 8, 16, 13, 52), true, false},
		{model.SourceLive, model.At(2026, 8, 16, 6, 10), true, true},
		{model.SourceLive, model.At(2026, 8, 16, 8, 0), true, false},
		{model.SourcePaused, model.At(2026, 8, 15, 18, 0), false, false},
		{model.SourceOff, model.At(2026, 8, 10, 0, 0), false, false},
	} {
		source := model.Source{State: c.state, LastDropAt: c.lastAt}
		if got := source.Feeding(); got != c.feeding {
			t.Errorf("a %s source feeding = %v, want %v", c.state, got, c.feeding)
		}
		if got := source.Stale(now); got != c.stale {
			t.Errorf("a %s source last dropping at %s stale = %v, want %v",
				c.state, model.Stamp(c.lastAt), got, c.stale)
		}
	}
	if got := model.SourceStateLabel(model.SourcePaused); got != "已暂停" {
		t.Errorf("a paused source prints as %q", got)
	}
	if got := model.SourceStateLabel(model.SourceState("nonsense")); got != "未知" {
		t.Errorf("an unknown source state prints as %q", got)
	}
}

func TestDimensionAllows(t *testing.T) {
	dim := model.Dimension{ID: "region", Values: []string{"华东", "华北"}}
	if !dim.Allows("华东") {
		t.Error("the dimension does not take a value it lists")
	}
	if dim.Allows("南极") {
		t.Error("the dimension takes a value it does not list")
	}
	if dim.Allows("") {
		t.Error("the dimension takes an empty value")
	}
}

func TestMetricAggregatable(t *testing.T) {
	for _, c := range []struct {
		metric model.Metric
		want   bool
	}{
		{model.Metric{Kind: model.KindCount}, true},
		{model.Metric{Kind: model.KindUnique}, true},
		{model.Metric{Kind: model.KindSum}, true},
		{model.Metric{Kind: model.KindMean}, true},
		{model.Metric{Kind: model.KindQuantile, Place: 9500}, true},
		{model.Metric{Kind: model.KindQuantile}, false},
		{model.Metric{Kind: model.KindQuantile, Place: 10000}, false},
		{model.Metric{Kind: model.KindRatio, OverEvent: "open"}, true},
		{model.Metric{Kind: model.KindRatio}, false},
		{model.Metric{Kind: model.Kind("median")}, false},
	} {
		if got := c.metric.Aggregatable(); got != c.want {
			t.Errorf("a %s metric with place %d over %q aggregatable = %v, want %v",
				c.metric.Kind, c.metric.Place, c.metric.OverEvent, got, c.want)
		}
	}
	if got := model.KindLabel(model.KindQuantile); got != "分位数" {
		t.Errorf("a quantile prints as %q", got)
	}
	if got := model.KindLabel(model.Kind("nonsense")); got != "未知" {
		t.Errorf("an unknown kind prints as %q", got)
	}
	if model.KnownKind(model.Kind("median")) {
		t.Error("the warehouse claims to know a median kind")
	}
}

func TestEventDims(t *testing.T) {
	event := model.Event{Dims: map[string]string{"channel": "搜索", "region": "华北"}}
	if got := event.Dim("channel"); got != "搜索" {
		t.Errorf("the channel reads %q", got)
	}
	if got := event.Dim("device"); got != "" {
		t.Errorf("a dimension the row does not carry reads %q", got)
	}
	if got := event.DimKeys(); len(got) != 2 || got[0] != "channel" || got[1] != "region" {
		t.Errorf("the row carries %v, want [channel region]", got)
	}

	bare := model.Event{}
	if got := bare.Dim("channel"); got != "" {
		t.Errorf("a row with no dimensions reads %q", got)
	}
	if got := bare.DimKeys(); len(got) != 0 {
		t.Errorf("a row with no dimensions carries %v", got)
	}
}

func TestWholeAndPercent(t *testing.T) {
	for value, want := range map[int]string{
		0: "0.00", 5: "0.05", 100: "1.00", 12800: "128.00", -120: "-1.20",
	} {
		if got := model.Whole(value); got != want {
			t.Errorf("%d prints as %q, want %q", value, got, want)
		}
	}
	for hundredths, want := range map[int]string{
		0: "0.00%", 2941: "29.41%", 10000: "100.00%",
	} {
		if got := model.Percent(hundredths); got != want {
			t.Errorf("%d prints as %q, want %q", hundredths, got, want)
		}
	}
}

func TestZoneIsEightHoursAhead(t *testing.T) {
	// The whole warehouse hangs off this: a day here is not a day in UTC.
	at := model.At(2026, 8, 16, 3, 0)
	if got := at.UTC().Format("2006-01-02 15:04"); got != "2026-08-15 19:00" {
		t.Errorf("2026-08-16 03:00 here is %q in UTC, want 2026-08-15 19:00", got)
	}
	_, offset := at.Zone()
	if offset != 8*60*60 {
		t.Errorf("the warehouse's zone is %d seconds from UTC, want %d", offset, 8*60*60)
	}
}

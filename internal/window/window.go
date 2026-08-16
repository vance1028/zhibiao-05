// Package window puts instants into the buckets a report is cut into.
//
// A "day" means a day in the warehouse's own zone, so the bucket an instant falls
// in has to be worked out from that instant's calendar date and time of day.
// time.Time.Truncate is no help here: it rounds down towards the zero time, which
// is midnight UTC, so truncating to 24 hours lands on a UTC midnight and a zone
// eight hours ahead sees that as 08:00. Everything dropped between midnight and
// 08:00 would then be filed under the day before. Building the bucket with
// time.Date in the warehouse's zone is what keeps a day a day.
package window

import (
	"sort"
	"time"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
)

// Grain is how coarse a bucket is.
type Grain string

// The grains a report can be cut into.
const (
	GrainHour Grain = "hour"
	GrainDay  Grain = "day"
)

// GrainLabel prints a grain.
func GrainLabel(g Grain) string {
	switch g {
	case GrainHour:
		return "小时"
	case GrainDay:
		return "天"
	default:
		return "未知"
	}
}

// KnownGrain reports whether a grain is one the warehouse cuts by.
func KnownGrain(g Grain) bool {
	return g == GrainHour || g == GrainDay
}

// Bucket is one span a report is cut into.
type Bucket struct {
	// Grain is how coarse the bucket is.
	Grain Grain `json:"grain"`
	// Start is the instant the bucket opens, in the warehouse's zone.
	Start time.Time `json:"start"`
	// Label is how the bucket is printed.
	Label string `json:"label"`
}

// End is the instant the bucket closes; the bucket is half open.
func (b Bucket) End() time.Time {
	switch b.Grain {
	case GrainHour:
		return b.Start.Add(time.Hour)
	case GrainDay:
		return b.Start.AddDate(0, 0, 1)
	default:
		return b.Start
	}
}

// Holds reports whether an instant falls in the bucket.
func (b Bucket) Holds(t time.Time) bool {
	if t.Before(b.Start) {
		return false
	}
	return t.Before(b.End())
}

// Of works out which bucket an instant falls in.
//
// The bucket is built from the instant's own calendar date and time of day, read
// in the warehouse's zone, so a day runs from midnight to midnight there.
func Of(t time.Time, grain Grain) (Bucket, error) {
	if !KnownGrain(grain) {
		return Bucket{}, errs.New(errs.CodeBadRequest, "%q is not a grain the warehouse cuts by", grain)
	}
	local := t.In(model.Beijing)
	switch grain {
	case GrainHour:
		start := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, model.Beijing)
		return Bucket{Grain: grain, Start: start, Label: model.HourLabel(start)}, nil
	default:
		start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, model.Beijing)
		return Bucket{Grain: grain, Start: start, Label: model.DayLabel(start)}, nil
	}
}

// StartOfDay is the instant a day opens in the warehouse's zone.
func StartOfDay(t time.Time) time.Time {
	local := t.In(model.Beijing)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, model.Beijing)
}

// StartOfHour is the instant an hour opens in the warehouse's zone.
func StartOfHour(t time.Time) time.Time {
	local := t.In(model.Beijing)
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, model.Beijing)
}

// Span is a half open range of instants a query covers.
type Span struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Holds reports whether an instant falls in the span.
func (s Span) Holds(t time.Time) bool {
	if t.Before(s.From) {
		return false
	}
	return t.Before(s.To)
}

// Days is how many whole days the span covers.
func (s Span) Days() int {
	if !s.To.After(s.From) {
		return 0
	}
	from := StartOfDay(s.From)
	to := StartOfDay(s.To.Add(-time.Nanosecond))
	return int(to.Sub(from)/(24*time.Hour)) + 1
}

// DaySpan is the span covering one whole day.
func DaySpan(t time.Time) Span {
	start := StartOfDay(t)
	return Span{From: start, To: start.AddDate(0, 0, 1)}
}

// Series builds every bucket of a grain that a span covers, in order.
func Series(span Span, grain Grain) ([]Bucket, error) {
	if !KnownGrain(grain) {
		return nil, errs.New(errs.CodeBadRequest, "%q is not a grain the warehouse cuts by", grain)
	}
	if !span.To.After(span.From) {
		return nil, errs.New(errs.CodeBadRequest,
			"a span from %s to %s", model.Stamp(span.From), model.Stamp(span.To))
	}

	first, err := Of(span.From, grain)
	if err != nil {
		return nil, err
	}
	out := make([]Bucket, 0, 32)
	for at := first; at.Start.Before(span.To); {
		out = append(out, at)
		next, err := Of(at.End(), grain)
		if err != nil {
			return nil, err
		}
		at = next
	}
	return out, nil
}

// Bucketise sorts rows into the buckets of a span.
//
// Rows outside the span are left out and reported separately, so a caller can
// tell "nothing happened then" from "the span was wrong".
func Bucketise(events []model.Event, span Span, grain Grain) (map[string][]model.Event, []string, error) {
	buckets, err := Series(span, grain)
	if err != nil {
		return nil, nil, err
	}

	out := make(map[string][]model.Event, len(buckets))
	for _, bucket := range buckets {
		out[bucket.Label] = nil
	}

	outside := make([]string, 0)
	for _, event := range events {
		if !span.Holds(event.At) {
			outside = append(outside, event.ID)
			continue
		}
		bucket, err := Of(event.At, grain)
		if err != nil {
			return nil, nil, err
		}
		out[bucket.Label] = append(out[bucket.Label], event)
	}
	sort.Slice(outside, func(i, j int) bool { return outside[i] < outside[j] })
	return out, outside, nil
}

// Labels hands back the labels of a series of buckets.
func Labels(buckets []Bucket) []string {
	out := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, bucket.Label)
	}
	return out
}

// Find looks a bucket up by the instant it opens.
func Find(buckets []Bucket, start time.Time) int {
	for i, bucket := range buckets {
		if bucket.Start.Equal(start) {
			return i
		}
	}
	return -1
}

// Covers reports whether every row of a batch falls in one of the buckets.
func Covers(buckets []Bucket, events []model.Event) bool {
	for _, event := range events {
		found := false
		for _, bucket := range buckets {
			if bucket.Holds(event.At) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

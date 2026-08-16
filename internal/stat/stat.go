// Package stat works figures out of a batch of values.
//
// A quantile needs the values in order, but the batch it is handed belongs to the
// caller: it is the rows as they were read, and the caller goes on using them in
// that order for everything else a report needs. Sorting it where it lies would
// quietly rearrange the caller's rows, so the values are copied first and the copy
// is what gets sorted. Everything here leaves what it was given exactly as it
// found it.
package stat

import (
	"sort"

	"zhibiao/internal/errs"
)

// Count is how many values there are.
func Count(values []int) int {
	return len(values)
}

// Sum adds the values up.
func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

// Min is the smallest value.
func Min(values []int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to take the smallest of")
	}
	out := values[0]
	for _, v := range values[1:] {
		if v < out {
			out = v
		}
	}
	return out, nil
}

// Max is the largest value.
func Max(values []int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to take the largest of")
	}
	out := values[0]
	for _, v := range values[1:] {
		if v > out {
			out = v
		}
	}
	return out, nil
}

// Mean is the average value, rounded to the nearest whole step.
func Mean(values []int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to average")
	}
	total := Sum(values)
	n := len(values)
	if total >= 0 {
		return (total + n/2) / n, nil
	}
	return -((-total + n/2) / n), nil
}

// sorted hands back a sorted copy of the values.
//
// The copy is the whole point: the batch handed in belongs to the caller and has
// to come back in the order it went in.
func sorted(values []int) []int {
	out := make([]int, len(values))
	copy(out, values)
	sort.Ints(out)
	return out
}

// Quantile is the value at a place in the sorted values.
//
// The place is in hundredths of a percent, so 9500 is the 95th percentile. The
// value handed back is one of the values, picked by nearest rank: the smallest
// value whose rank covers the place.
func Quantile(values []int, place int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to take a quantile of")
	}
	if place <= 0 || place >= 10000 {
		return 0, errs.New(errs.CodeBadRequest, "a quantile at %d hundredths of a percent", place)
	}

	ranked := sorted(values)
	// Nearest rank: ceil(place/10000 * n), counted from one.
	rank := (place*len(ranked) + 9999) / 10000
	if rank < 1 {
		rank = 1
	}
	if rank > len(ranked) {
		rank = len(ranked)
	}
	return ranked[rank-1], nil
}

// Median is the middle value; with an even count it is the average of the two in
// the middle.
func Median(values []int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to take the middle of")
	}
	ranked := sorted(values)
	n := len(ranked)
	if n%2 == 1 {
		return ranked[n/2], nil
	}
	return Mean([]int{ranked[n/2-1], ranked[n/2]})
}

// Spread is the largest value less the smallest.
func Spread(values []int) (int, error) {
	if len(values) == 0 {
		return 0, errs.New(errs.CodeNoRows, "no values to spread")
	}
	ranked := sorted(values)
	return ranked[len(ranked)-1] - ranked[0], nil
}

// Bar is one bar of a histogram.
type Bar struct {
	// From is the smallest value the bar holds.
	From int `json:"from"`
	// To is the first value the bar does not hold.
	To int `json:"to"`
	// Count is how many values fall in it.
	Count int `json:"count"`
}

// Histogram cuts the values into a number of equal bars.
func Histogram(values []int, bars int) ([]Bar, error) {
	if len(values) == 0 {
		return nil, errs.New(errs.CodeNoRows, "no values to draw")
	}
	if bars <= 0 || bars > 100 {
		return nil, errs.New(errs.CodeBadRequest, "a histogram of %d bar(s)", bars)
	}

	ranked := sorted(values)
	low, high := ranked[0], ranked[len(ranked)-1]
	if low == high {
		return []Bar{{From: low, To: low + 1, Count: len(ranked)}}, nil
	}

	step := (high - low + bars - 1) / bars
	if step < 1 {
		step = 1
	}
	out := make([]Bar, 0, bars)
	for i := 0; i < bars; i++ {
		out = append(out, Bar{From: low + i*step, To: low + (i+1)*step})
	}
	for _, v := range ranked {
		at := (v - low) / step
		if at >= len(out) {
			at = len(out) - 1
		}
		out[at].Count++
	}
	return out, nil
}

// Unique counts the distinct strings in a batch.
func Unique(keys []string) int {
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		seen[key] = true
	}
	return len(seen)
}

// Ratio is one count over another, in hundredths of a percent.
func Ratio(top, bottom int) (int, error) {
	if bottom == 0 {
		return 0, errs.New(errs.CodeNoRows, "a ratio over nothing")
	}
	return top * 10000 / bottom, nil
}

// Sorted reports whether a batch of values is in order.
func Sorted(values []int) bool {
	for i := 1; i < len(values); i++ {
		if values[i] < values[i-1] {
			return false
		}
	}
	return true
}

// Same reports whether two batches of values hold the same numbers in the same
// order.
func Same(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Summary is every figure the warehouse can take off one batch of values.
type Summary struct {
	Count  int `json:"count"`
	Sum    int `json:"sum"`
	Min    int `json:"min"`
	Max    int `json:"max"`
	Mean   int `json:"mean"`
	Median int `json:"median"`
	P95    int `json:"p95"`
	Spread int `json:"spread"`
}

// Describe works every figure out of one batch of values.
func Describe(values []int) (Summary, error) {
	if len(values) == 0 {
		return Summary{}, errs.New(errs.CodeNoRows, "no values to describe")
	}
	out := Summary{Count: len(values), Sum: Sum(values)}
	var err error
	if out.Min, err = Min(values); err != nil {
		return Summary{}, err
	}
	if out.Max, err = Max(values); err != nil {
		return Summary{}, err
	}
	if out.Mean, err = Mean(values); err != nil {
		return Summary{}, err
	}
	if out.Median, err = Median(values); err != nil {
		return Summary{}, err
	}
	if out.P95, err = Quantile(values, 9500); err != nil {
		return Summary{}, err
	}
	if out.Spread, err = Spread(values); err != nil {
		return Summary{}, err
	}
	return out, nil
}

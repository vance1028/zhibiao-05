package stat_test

import (
	"fmt"
	"strings"
	"testing"

	"zhibiao/internal/stat"
)

// dropped is a batch of values in the order the rows were dropped: not sorted, and
// the caller goes on using it in this order.
func dropped() []int {
	return []int{820, 1450, 760, 1980, 3200, 690, 1120, 890, -120}
}

func show(values []int) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, fmt.Sprint(v))
	}
	return strings.Join(parts, ",")
}

// TestOrderQuantileLeavesTheBatchAlone is the plain statement of what these helpers
// promise: whatever they work out, the batch they were handed comes back in the
// order it went in.
func TestOrderQuantileLeavesTheBatchAlone(t *testing.T) {
	values := dropped()
	before := show(values)

	got, err := stat.Quantile(values, 9500)
	if err != nil {
		t.Fatalf("take the 95th percentile: %v", err)
	}
	if got != 3200 {
		t.Errorf("the 95th percentile is %d, want 3200", got)
	}
	if after := show(values); after != before {
		t.Errorf("the batch came back as\n  %s\nwant\n  %s\na quantile has to sort a copy, not the caller's rows",
			after, before)
	}
}

func TestOrderEveryHelperLeavesTheBatchAlone(t *testing.T) {
	for _, c := range []struct {
		name string
		call func([]int) error
	}{
		{"Quantile", func(v []int) error { _, err := stat.Quantile(v, 5000); return err }},
		{"Median", func(v []int) error { _, err := stat.Median(v); return err }},
		{"Spread", func(v []int) error { _, err := stat.Spread(v); return err }},
		{"Histogram", func(v []int) error { _, err := stat.Histogram(v, 4); return err }},
		{"Describe", func(v []int) error { _, err := stat.Describe(v); return err }},
		{"Min", func(v []int) error { _, err := stat.Min(v); return err }},
		{"Max", func(v []int) error { _, err := stat.Max(v); return err }},
		{"Mean", func(v []int) error { _, err := stat.Mean(v); return err }},
		{"Sum", func(v []int) error { stat.Sum(v); return nil }},
		{"Count", func(v []int) error { stat.Count(v); return nil }},
	} {
		values := dropped()
		before := show(values)
		if err := c.call(values); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if after := show(values); after != before {
			t.Errorf("%s left the batch as\n  %s\nwant\n  %s", c.name, after, before)
		}
	}
}

func TestOrderDescribeIsRightAndLeavesTheBatchAlone(t *testing.T) {
	values := dropped()
	before := show(values)

	got, err := stat.Describe(values)
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	for _, c := range []struct {
		name string
		got  int
		want int
	}{
		{"count", got.Count, 9},
		{"sum", got.Sum, 10790},
		{"min", got.Min, -120},
		{"max", got.Max, 3200},
		{"mean", got.Mean, 1199},
		{"median", got.Median, 890},
		{"p95", got.P95, 3200},
		{"spread", got.Spread, 3320},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
	if after := show(values); after != before {
		t.Errorf("describing the batch left it as\n  %s\nwant\n  %s", after, before)
	}
}

func TestOrderTheTailStaysTheTail(t *testing.T) {
	// This is what a sparkline reads: the last few values as they were dropped. It
	// only lines up with the rows they came from while the batch is still in that
	// order.
	values := dropped()
	if _, err := stat.Quantile(values, 9500); err != nil {
		t.Fatalf("take a quantile: %v", err)
	}
	if _, err := stat.Median(values); err != nil {
		t.Fatalf("take the middle: %v", err)
	}

	tail := values[len(values)-5:]
	if got, want := show(tail), "3200,690,1120,890,-120"; got != want {
		t.Errorf("the last five values are\n  %s\nwant\n  %s", got, want)
	}
	if values[0] != 820 {
		t.Errorf("the first value is %d, want 820", values[0])
	}
	if values[len(values)-1] != -120 {
		t.Errorf("the last value is %d, want -120", values[len(values)-1])
	}
}

func TestOrderCallingTwiceGivesTheSameAnswer(t *testing.T) {
	// A helper that rearranges what it was handed answers differently the second
	// time round, because the second call sees a different batch.
	values := dropped()
	first, err := stat.Quantile(values, 5000)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	for i := 0; i < 5; i++ {
		again, err := stat.Quantile(values, 5000)
		if err != nil {
			t.Fatalf("call %d: %v", i+2, err)
		}
		if again != first {
			t.Errorf("call %d gave %d, want %d", i+2, again, first)
		}
	}
	if got := show(values); got != show(dropped()) {
		t.Errorf("after six calls the batch is\n  %s\nwant\n  %s", got, show(dropped()))
	}
}

func TestOrderIsNotAlreadySorted(t *testing.T) {
	// The whole point only bites when the batch was not in order to begin with.
	if stat.Sorted(dropped()) {
		t.Fatal("the batch these tests use is already sorted, so they prove nothing")
	}
	if !stat.Same(dropped(), dropped()) {
		t.Fatal("two fresh batches are not the same batch")
	}
}

func TestOrderQuantileAtEveryPlace(t *testing.T) {
	// Nearest rank over nine values: -120, 690, 760, 820, 890, 1120, 1450, 1980, 3200.
	for _, c := range []struct {
		place int
		want  int
	}{
		{1, -120},
		{1000, -120},
		{1200, 690},
		{2500, 760},
		{3400, 820},
		{5000, 890},
		{5600, 1120},
		{7800, 1980},
		{8900, 3200},
		{9500, 3200},
		{9999, 3200},
	} {
		values := dropped()
		got, err := stat.Quantile(values, c.place)
		if err != nil {
			t.Fatalf("quantile at %d: %v", c.place, err)
		}
		if got != c.want {
			t.Errorf("the quantile at %d is %d, want %d", c.place, got, c.want)
		}
		if show(values) != show(dropped()) {
			t.Errorf("the quantile at %d rearranged the batch", c.place)
		}
	}
}

func TestOrderMedianOfAnEvenBatch(t *testing.T) {
	values := []int{40, 10, 30, 20}
	got, err := stat.Median(values)
	if err != nil {
		t.Fatalf("median: %v", err)
	}
	if got != 25 {
		t.Errorf("the middle of 10,20,30,40 is %d, want 25", got)
	}
	if show(values) != "40,10,30,20" {
		t.Errorf("the batch came back as %s, want 40,10,30,20", show(values))
	}
}

func TestOrderHistogramLeavesTheBatchAlone(t *testing.T) {
	values := dropped()
	bars, err := stat.Histogram(values, 4)
	if err != nil {
		t.Fatalf("histogram: %v", err)
	}
	total := 0
	for _, bar := range bars {
		total += bar.Count
	}
	if total != len(values) {
		t.Errorf("the histogram holds %d of %d value(s)", total, len(values))
	}
	if show(values) != show(dropped()) {
		t.Errorf("the histogram rearranged the batch: %s", show(values))
	}
}

func TestOrderOfALongBatch(t *testing.T) {
	// A hundred values in a shape no sort would leave alone.
	values := make([]int, 0, 100)
	for i := 0; i < 100; i++ {
		values = append(values, (i*37)%100)
	}
	before := show(values)

	if _, err := stat.Describe(values); err != nil {
		t.Fatalf("describe: %v", err)
	}
	if _, err := stat.Histogram(values, 10); err != nil {
		t.Fatalf("histogram: %v", err)
	}
	if _, err := stat.Quantile(values, 9900); err != nil {
		t.Fatalf("quantile: %v", err)
	}
	if after := show(values); after != before {
		t.Errorf("a batch of 100 came back rearranged")
	}
}

func TestOrderRatioAndUnique(t *testing.T) {
	if got, err := stat.Ratio(5, 17); err != nil {
		t.Fatalf("ratio: %v", err)
	} else if got != 2941 {
		t.Errorf("5 over 17 is %d hundredths of a percent, want 2941", got)
	}
	if _, err := stat.Ratio(5, 0); err == nil {
		t.Error("a ratio over nothing was accepted")
	}
	if got := stat.Unique([]string{"a1", "a2", "a1", "a3", "a2"}); got != 3 {
		t.Errorf("five names with three distinct came out as %d", got)
	}
	if got := stat.Unique(nil); got != 0 {
		t.Errorf("no names came out as %d", got)
	}
}

func TestOrderRefusals(t *testing.T) {
	for _, c := range []struct {
		name string
		call func() error
	}{
		{"Min of nothing", func() error { _, err := stat.Min(nil); return err }},
		{"Max of nothing", func() error { _, err := stat.Max(nil); return err }},
		{"Mean of nothing", func() error { _, err := stat.Mean(nil); return err }},
		{"Median of nothing", func() error { _, err := stat.Median(nil); return err }},
		{"Spread of nothing", func() error { _, err := stat.Spread(nil); return err }},
		{"Describe of nothing", func() error { _, err := stat.Describe(nil); return err }},
		{"Quantile of nothing", func() error { _, err := stat.Quantile(nil, 5000); return err }},
		{"Quantile at 0", func() error { _, err := stat.Quantile(dropped(), 0); return err }},
		{"Quantile at 10000", func() error { _, err := stat.Quantile(dropped(), 10000); return err }},
		{"Histogram of nothing", func() error { _, err := stat.Histogram(nil, 4); return err }},
		{"Histogram of 0 bars", func() error { _, err := stat.Histogram(dropped(), 0); return err }},
	} {
		if err := c.call(); err == nil {
			t.Errorf("%s was accepted", c.name)
		}
	}
}

// Package model holds the things an analytics warehouse keeps track of.
//
// Sources drop raw events; each event carries a tenant, a few dimension values
// and a number. Metrics say how those numbers turn into one figure. The books are
// kept in the warehouse's own zone, and a "day" means a day in that zone.
package model

import (
	"fmt"
	"sort"
	"time"
)

// Beijing is the zone the warehouse's books are kept in.
var Beijing = time.FixedZone("CST", 8*60*60)

// At builds an instant in the warehouse's zone.
func At(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, Beijing)
}

// Stamp renders an instant the way the books print it.
func Stamp(t time.Time) string {
	return t.In(Beijing).Format("2006-01-02 15:04")
}

// DayLabel renders just the calendar day, in the warehouse's zone.
func DayLabel(t time.Time) string {
	return t.In(Beijing).Format("2006-01-02")
}

// HourLabel renders the day and the hour.
func HourLabel(t time.Time) string {
	return t.In(Beijing).Format("2006-01-02 15")
}

// ParseStamp reads an instant out of text.
func ParseStamp(text string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse %q: %w", text, err)
	}
	return t, nil
}

// Warehouse wide limits.
const (
	// MaxRows is the most rows one query will read.
	MaxRows = 100000
	// MaxGroups is the most groups one grouped query will hand back.
	MaxGroups = 500
	// StaleHours is how old a source's last drop may be before it counts as stale.
	StaleHours = 6
	// Scale is how many units of the smallest step make one whole unit; money and
	// durations are both kept as whole numbers of the smallest step.
	Scale = 100
)

// SourceState is whether a source is dropping events.
type SourceState string

// The source states.
const (
	SourceLive   SourceState = "live"
	SourcePaused SourceState = "paused"
	SourceOff    SourceState = "off"
)

// SourceStateLabel prints a source state.
func SourceStateLabel(s SourceState) string {
	switch s {
	case SourceLive:
		return "接入中"
	case SourcePaused:
		return "已暂停"
	case SourceOff:
		return "已下线"
	default:
		return "未知"
	}
}

// Source is one place events come from.
type Source struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	State SourceState `json:"state"`
	// ShardID is which shard the source's rows are aggregated on.
	ShardID string `json:"shard_id"`
	// LastDropAt is when the source last dropped anything.
	LastDropAt time.Time `json:"last_drop_at"`
	// Rows is how many rows it has dropped altogether.
	Rows int `json:"rows"`
}

// Feeding reports whether the source is still dropping events.
func (s Source) Feeding() bool {
	return s.State == SourceLive
}

// Stale reports whether the source's last drop is too old by the given instant.
func (s Source) Stale(now time.Time) bool {
	if !s.Feeding() {
		return false
	}
	return now.Sub(s.LastDropAt) > StaleHours*time.Hour
}

// Dimension is one way of cutting the numbers up.
type Dimension struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Values is every value the dimension is allowed to take, in order.
	Values []string `json:"values"`
}

// Allows reports whether a value is one the dimension takes.
func (d Dimension) Allows(value string) bool {
	for _, held := range d.Values {
		if held == value {
			return true
		}
	}
	return false
}

// Kind is how a metric turns numbers into one figure.
type Kind string

// The metric kinds.
const (
	// KindCount counts the rows.
	KindCount Kind = "count"
	// KindUnique counts the distinct actors.
	KindUnique Kind = "unique"
	// KindSum adds the values up.
	KindSum Kind = "sum"
	// KindMean is the average value.
	KindMean Kind = "mean"
	// KindQuantile is a value at a place in the sorted values.
	KindQuantile Kind = "quantile"
	// KindRatio is one count over another.
	KindRatio Kind = "ratio"
)

// KindLabel prints a metric kind.
func KindLabel(k Kind) string {
	switch k {
	case KindCount:
		return "计数"
	case KindUnique:
		return "去重计数"
	case KindSum:
		return "求和"
	case KindMean:
		return "均值"
	case KindQuantile:
		return "分位数"
	case KindRatio:
		return "比率"
	default:
		return "未知"
	}
}

// KnownKind reports whether a kind is one the warehouse computes.
func KnownKind(k Kind) bool {
	switch k {
	case KindCount, KindUnique, KindSum, KindMean, KindQuantile, KindRatio:
		return true
	default:
		return false
	}
}

// Metric is one figure the warehouse knows how to work out.
type Metric struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// SourceID is which source's rows it reads.
	SourceID string `json:"source_id"`
	// Unit is what the figure is measured in.
	Unit string `json:"unit"`
	// Place is which place in the sorted values a quantile metric wants, in
	// hundredths: 9500 means the 95th percentile.
	Place int `json:"place,omitempty"`
	// OverEvent is which event name a ratio metric divides by.
	OverEvent string `json:"over_event,omitempty"`
	// Event is which event name the metric counts, empty for all of them.
	Event string `json:"event,omitempty"`
}

// Aggregatable reports whether the metric can be worked out at all.
func (m Metric) Aggregatable() bool {
	if !KnownKind(m.Kind) {
		return false
	}
	if m.Kind == KindQuantile && (m.Place <= 0 || m.Place >= 10000) {
		return false
	}
	if m.Kind == KindRatio && m.OverEvent == "" {
		return false
	}
	return true
}

// Event is one raw row a source dropped.
type Event struct {
	ID       string `json:"id"`
	SourceID string `json:"source_id"`
	TenantID string `json:"tenant_id"`
	// Name is what happened.
	Name string `json:"name"`
	// ActorID is who it happened to; the same actor may appear many times.
	ActorID string `json:"actor_id"`
	// At is when it happened.
	At time.Time `json:"at"`
	// Value is the number the row carries, in the smallest step.
	Value int `json:"value"`
	// Dims is the dimension values the row carries.
	Dims map[string]string `json:"dims"`
}

// Dim reads one dimension value off the row.
func (e Event) Dim(id string) string {
	if e.Dims == nil {
		return ""
	}
	return e.Dims[id]
}

// DimKeys hands back the dimensions the row carries, in order.
func (e Event) DimKeys() []string {
	out := make([]string, 0, len(e.Dims))
	for id := range e.Dims {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Whole renders a value in the smallest step as a whole unit with two places.
func Whole(value int) string {
	sign := ""
	if value < 0 {
		sign = "-"
		value = -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/Scale, value%Scale)
}

// Percent renders hundredths as a percentage.
func Percent(hundredths int) string {
	return fmt.Sprintf("%d.%02d%%", hundredths/100, hundredths%100)
}

// Tenant is one customer of the warehouse.
type Tenant struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Plan is what they pay for.
	Plan string `json:"plan"`
	// RawRows reports whether they may see raw rows rather than only figures.
	RawRows bool `json:"raw_rows"`
}

// Shard is one slice of the warehouse the rows are aggregated on.
type Shard struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Slot is the shard's place in the fan out order.
	Slot int `json:"slot"`
}

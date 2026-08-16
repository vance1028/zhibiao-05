// Package query works metrics out of the rows a scope allows.
package query

import (
	"context"
	"sort"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/scope"
	"zhibiao/internal/stat"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

// Service answers the queries.
type Service struct {
	store *store.Store
}

// New builds a query service.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// Ask is what a caller wants worked out.
type Ask struct {
	MetricID string       `json:"metric_id"`
	Grain    window.Grain `json:"grain,omitempty"`
	// DimID is the dimension a grouped query cuts by, empty for no grouping.
	DimID string `json:"dim_id,omitempty"`
}

// Figure is one worked out metric.
type Figure struct {
	MetricID string `json:"metric_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	// Rows is how many rows went into it.
	Rows int `json:"rows"`
	// Value is the figure itself, in the metric's own unit.
	Value int `json:"value"`
	// Unit is what the figure is measured in.
	Unit string `json:"unit"`
	// TenantID is whose rows it covers.
	TenantID string `json:"tenant_id"`
}

// rows reads the rows a scope allows for a metric.
func (s *Service) rows(held scope.Scope, metric model.Metric) []model.Event {
	all := s.store.ListEvents(store.EventFilter{
		SourceID: metric.SourceID,
		TenantID: held.TenantID,
		From:     held.Span.From,
		To:       held.Span.To,
	})
	if metric.Event == "" {
		return all
	}
	out := make([]model.Event, 0, len(all))
	for _, event := range all {
		if event.Name == metric.Event {
			out = append(out, event)
		}
	}
	return out
}

// values reads the numbers off a batch of rows, in the order the rows came.
func values(events []model.Event) []int {
	out := make([]int, 0, len(events))
	for _, event := range events {
		out = append(out, event.Value)
	}
	return out
}

// actors reads the actors off a batch of rows.
func actors(events []model.Event) []string {
	out := make([]string, 0, len(events))
	for _, event := range events {
		out = append(out, event.ActorID)
	}
	return out
}

// Work works one metric out over everything the scope allows.
func (s *Service) Work(ctx context.Context, metricID string) (Figure, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return Figure{}, err
	}
	metric, err := s.store.Metric(metricID)
	if err != nil {
		return Figure{}, err
	}
	if !metric.Aggregatable() {
		return Figure{}, errs.New(errs.CodeNotAggregatable,
			"metric %s is a %s the warehouse cannot work out", metric.ID, metric.Kind)
	}
	if _, err := s.store.Tenant(held.TenantID); err != nil {
		return Figure{}, err
	}

	events := s.rows(held, metric)
	out := Figure{
		MetricID: metric.ID,
		Name:     metric.Name,
		Kind:     string(metric.Kind),
		Rows:     len(events),
		Unit:     metric.Unit,
		TenantID: held.TenantID,
	}
	value, err := s.figure(held, metric, events)
	if err != nil {
		return Figure{}, err
	}
	out.Value = value
	return out, nil
}

// figure turns a batch of rows into the one number a metric asks for.
func (s *Service) figure(held scope.Scope, metric model.Metric, events []model.Event) (int, error) {
	switch metric.Kind {
	case model.KindCount:
		return len(events), nil
	case model.KindUnique:
		return stat.Unique(actors(events)), nil
	case model.KindSum:
		return stat.Sum(values(events)), nil
	case model.KindMean:
		if len(events) == 0 {
			return 0, errs.New(errs.CodeNoRows, "metric %s has no rows to average", metric.ID)
		}
		return stat.Mean(values(events))
	case model.KindQuantile:
		if len(events) == 0 {
			return 0, errs.New(errs.CodeNoRows, "metric %s has no rows to take a quantile of", metric.ID)
		}
		return stat.Quantile(values(events), metric.Place)
	case model.KindRatio:
		bottom := s.store.ListEvents(store.EventFilter{
			SourceID: metric.SourceID,
			TenantID: held.TenantID,
			Name:     metric.OverEvent,
			From:     held.Span.From,
			To:       held.Span.To,
		})
		if len(bottom) == 0 {
			return 0, errs.New(errs.CodeNoRows,
				"metric %s divides by %s, and there are none", metric.ID, metric.OverEvent)
		}
		return stat.Ratio(len(events), len(bottom))
	default:
		return 0, errs.New(errs.CodeNotAggregatable, "%q is not a kind the warehouse works out", metric.Kind)
	}
}

// Group is one group of a grouped query.
type Group struct {
	// Key is the dimension value the group covers.
	Key string `json:"key"`
	// Rows is how many rows fell in it.
	Rows int `json:"rows"`
	// Value is the metric worked out over those rows.
	Value int `json:"value"`
}

// Grouped is a grouped query's answer.
type Grouped struct {
	MetricID string  `json:"metric_id"`
	DimID    string  `json:"dim_id"`
	Groups   []Group `json:"groups"`
	// Rows is how many rows the whole query read.
	Rows int `json:"rows"`
	// Missing is how many rows carried no value for the dimension.
	Missing int `json:"missing"`
}

// ByDimension works a metric out for each value of a dimension.
func (s *Service) ByDimension(ctx context.Context, metricID, dimID string) (Grouped, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return Grouped{}, err
	}
	metric, err := s.store.Metric(metricID)
	if err != nil {
		return Grouped{}, err
	}
	if !metric.Aggregatable() {
		return Grouped{}, errs.New(errs.CodeNotAggregatable,
			"metric %s is a %s the warehouse cannot work out", metric.ID, metric.Kind)
	}
	dim, err := s.store.Dimension(dimID)
	if err != nil {
		return Grouped{}, err
	}

	events := s.rows(held, metric)
	out := Grouped{MetricID: metric.ID, DimID: dim.ID, Rows: len(events)}

	byKey := map[string][]model.Event{}
	for _, event := range events {
		value := event.Dim(dim.ID)
		if value == "" || !dim.Allows(value) {
			out.Missing++
			continue
		}
		byKey[value] = append(byKey[value], event)
	}
	if len(byKey) > model.MaxGroups {
		return Grouped{}, errs.New(errs.CodeBadRequest,
			"a grouped query of %d group(s)", len(byKey))
	}

	for _, value := range dim.Values {
		batch, ok := byKey[value]
		if !ok {
			continue
		}
		figure, err := s.figure(held, metric, batch)
		if err != nil {
			return Grouped{}, err
		}
		out.Groups = append(out.Groups, Group{Key: value, Rows: len(batch), Value: figure})
	}
	return out, nil
}

// Point is one bucket of a series.
type Point struct {
	Label string `json:"label"`
	Rows  int    `json:"rows"`
	Value int    `json:"value"`
}

// Series is a metric worked out bucket by bucket.
type SeriesOut struct {
	MetricID string  `json:"metric_id"`
	Grain    string  `json:"grain"`
	Points   []Point `json:"points"`
	// Rows is how many rows the whole query read.
	Rows int `json:"rows"`
	// Outside is the rows that fell outside every bucket.
	Outside []string `json:"outside"`
}

// OverTime works a metric out bucket by bucket over the scope's span.
func (s *Service) OverTime(ctx context.Context, metricID string, grain window.Grain) (SeriesOut, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return SeriesOut{}, err
	}
	metric, err := s.store.Metric(metricID)
	if err != nil {
		return SeriesOut{}, err
	}
	if !metric.Aggregatable() {
		return SeriesOut{}, errs.New(errs.CodeNotAggregatable,
			"metric %s is a %s the warehouse cannot work out", metric.ID, metric.Kind)
	}

	events := s.rows(held, metric)
	buckets, err := window.Series(held.Span, grain)
	if err != nil {
		return SeriesOut{}, err
	}
	filed, outside, err := window.Bucketise(events, held.Span, grain)
	if err != nil {
		return SeriesOut{}, err
	}

	out := SeriesOut{
		MetricID: metric.ID,
		Grain:    string(grain),
		Rows:     len(events),
		Outside:  outside,
	}
	for _, bucket := range buckets {
		batch := filed[bucket.Label]
		point := Point{Label: bucket.Label, Rows: len(batch)}
		if len(batch) > 0 {
			figure, err := s.figure(held, metric, batch)
			if err != nil {
				return SeriesOut{}, err
			}
			point.Value = figure
		}
		out.Points = append(out.Points, point)
	}
	return out, nil
}

// Rows hands back the raw rows a scope allows, but only when it may see them.
func (s *Service) Rows(ctx context.Context) ([]model.Event, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return nil, err
	}
	if !held.RawRows {
		return nil, errs.New(errs.CodeNoScope,
			"the scope for %s may not see raw rows", held.TenantID)
	}
	out := s.store.ListEvents(store.EventFilter{
		TenantID: held.TenantID,
		From:     held.Span.From,
		To:       held.Span.To,
	})
	if len(out) > model.MaxRows {
		return nil, errs.New(errs.CodeBadRequest, "a query of %d row(s)", len(out))
	}
	return out, nil
}

// TailSize is how many of the latest values a description carries for a sparkline.
const TailSize = 5

// Described is one metric's figures together with the tail of its values.
type Described struct {
	stat.Summary
	// Tail is the last few values in the order the rows were dropped.
	Tail []int `json:"tail"`
	// TailRows is the rows those values came from, in the same order, so a reader
	// can line the two up.
	TailRows []string `json:"tail_rows"`
}

// Describe works every figure out of one metric's values, and carries the tail of
// those values in the order the rows were dropped.
func (s *Service) Describe(ctx context.Context, metricID string) (Described, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return Described{}, err
	}
	metric, err := s.store.Metric(metricID)
	if err != nil {
		return Described{}, err
	}
	events := s.rows(held, metric)
	if len(events) == 0 {
		return Described{}, errs.New(errs.CodeNoRows, "metric %s has no rows to describe", metric.ID)
	}

	// The rows come in the order they were dropped, and so do their values.
	batch := values(events)
	summary, err := stat.Describe(batch)
	if err != nil {
		return Described{}, err
	}

	out := Described{Summary: summary}
	at := len(batch) - TailSize
	if at < 0 {
		at = 0
	}
	out.Tail = append(out.Tail, batch[at:]...)
	for _, event := range events[at:] {
		out.TailRows = append(out.TailRows, event.ID)
	}
	return out, nil
}

// Tenants hands back the tenants a batch of rows covers, in order.
func Tenants(events []model.Event) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, event := range events {
		if seen[event.TenantID] {
			continue
		}
		seen[event.TenantID] = true
		out = append(out, event.TenantID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Package report sums the warehouse up.
package report

import (
	"context"
	"sort"
	"time"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/quality"
	"zhibiao/internal/query"
	"zhibiao/internal/scope"
	"zhibiao/internal/shard"
	"zhibiao/internal/stat"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

// Service builds the reports.
type Service struct {
	store   *store.Store
	query   *query.Service
	shard   *shard.Service
	quality *quality.Service
}

// New builds a report service.
func New(st *store.Store, queries *query.Service, shards *shard.Service, checks *quality.Service) *Service {
	return &Service{store: st, query: queries, shard: shards, quality: checks}
}

// Overview is one screenful of the whole warehouse.
type Overview struct {
	At string `json:"at"`
	// Sources is how many sources are on the books.
	Sources int `json:"sources"`
	// SourcesFeeding is how many of them are still dropping events.
	SourcesFeeding int `json:"sources_feeding"`
	// SourcesStale is how many of the feeding ones have gone quiet.
	SourcesStale int `json:"sources_stale"`
	// Shards is how many shards the rows are aggregated on.
	Shards int `json:"shards"`
	// Dimensions is how many ways the numbers can be cut.
	Dimensions int `json:"dimensions"`
	// Metrics is how many figures the warehouse knows how to work out.
	Metrics int `json:"metrics"`
	// MetricsWorkable is how many of them it can actually work out.
	MetricsWorkable int `json:"metrics_workable"`
	// Tenants is how many customers there are.
	Tenants int `json:"tenants"`
	// Rows is how many raw rows are on the books.
	Rows int `json:"rows"`
	// FirstRowAt is when the earliest row was dropped.
	FirstRowAt string `json:"first_row_at"`
	// LastRowAt is when the latest row was dropped.
	LastRowAt string `json:"last_row_at"`
	// Days is how many calendar days the rows cover.
	Days int `json:"days"`
	// TodayRows is how many rows fell on the day the books are kept at.
	TodayRows int `json:"today_rows"`
	// Faults is how many of today's rows have something wrong with them.
	Faults int `json:"faults"`
	// FaultKinds is how many distinct kinds of problem today's rows carry.
	FaultKinds int `json:"fault_kinds"`
}

// Overview sums the warehouse up.
func (s *Service) Overview() (Overview, error) {
	now := s.store.Now()
	out := Overview{At: model.Stamp(now)}

	for _, source := range s.store.ListSources(store.SourceFilter{}) {
		out.Sources++
		if source.Feeding() {
			out.SourcesFeeding++
		}
		if source.Stale(now) {
			out.SourcesStale++
		}
	}
	out.Shards = len(s.store.ListShards())
	out.Dimensions = len(s.store.ListDimensions())
	for _, metric := range s.store.ListMetrics(store.MetricFilter{}) {
		out.Metrics++
		if metric.Aggregatable() {
			out.MetricsWorkable++
		}
	}
	out.Tenants = len(s.store.ListTenants())

	events := s.store.ListEvents(store.EventFilter{})
	out.Rows = len(events)
	if len(events) > 0 {
		first, last := events[0].At, events[0].At
		for _, event := range events {
			if event.At.Before(first) {
				first = event.At
			}
			if event.At.After(last) {
				last = event.At
			}
		}
		out.FirstRowAt = model.Stamp(first)
		out.LastRowAt = model.Stamp(last)
		out.Days = window.Span{From: first, To: last.Add(time.Nanosecond)}.Days()
	}

	today := window.DaySpan(now)
	for _, event := range events {
		if today.Holds(event.At) {
			out.TodayRows++
		}
	}
	checked, err := s.quality.Check(today)
	if err != nil {
		return Overview{}, err
	}
	out.Faults = checked.Faults
	out.FaultKinds = checked.Kinds
	return out, nil
}

// SourceRow is one source's line in a report.
type SourceRow struct {
	SourceID   string `json:"source_id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	StateLabel string `json:"state_label"`
	ShardID    string `json:"shard_id"`
	LastDropAt string `json:"last_drop_at"`
	QuietHours int    `json:"quiet_hours"`
	Stale      bool   `json:"stale"`
	Rows       int    `json:"rows"`
	Metrics    int    `json:"metrics"`
}

// Sources lines the sources up.
func (s *Service) Sources() []SourceRow {
	now := s.store.Now()
	out := make([]SourceRow, 0)
	for _, source := range s.store.ListSources(store.SourceFilter{}) {
		quiet := int(now.Sub(source.LastDropAt) / time.Hour)
		if quiet < 0 {
			quiet = 0
		}
		out = append(out, SourceRow{
			SourceID:   source.ID,
			Name:       source.Name,
			State:      string(source.State),
			StateLabel: model.SourceStateLabel(source.State),
			ShardID:    source.ShardID,
			LastDropAt: model.Stamp(source.LastDropAt),
			QuietHours: quiet,
			Stale:      source.Stale(now),
			Rows:       len(s.store.ListEvents(store.EventFilter{SourceID: source.ID})),
			Metrics:    len(s.store.ListMetrics(store.MetricFilter{SourceID: source.ID})),
		})
	}
	return out
}

// MetricRow is one metric's line in a report.
type MetricRow struct {
	MetricID  string `json:"metric_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kind_label"`
	SourceID  string `json:"source_id"`
	Unit      string `json:"unit"`
	Event     string `json:"event,omitempty"`
	Place     int    `json:"place,omitempty"`
	OverEvent string `json:"over_event,omitempty"`
	Workable  bool   `json:"workable"`
}

// Metrics lines the metrics up.
func (s *Service) Metrics() []MetricRow {
	out := make([]MetricRow, 0)
	for _, metric := range s.store.ListMetrics(store.MetricFilter{}) {
		out = append(out, MetricRow{
			MetricID:  metric.ID,
			Name:      metric.Name,
			Kind:      string(metric.Kind),
			KindLabel: model.KindLabel(metric.Kind),
			SourceID:  metric.SourceID,
			Unit:      metric.Unit,
			Event:     metric.Event,
			Place:     metric.Place,
			OverEvent: metric.OverEvent,
			Workable:  metric.Aggregatable(),
		})
	}
	return out
}

// DimensionRow is one dimension's line in a report.
type DimensionRow struct {
	DimID  string   `json:"dim_id"`
	Name   string   `json:"name"`
	Values []string `json:"values"`
	// Rows is how many rows carry a value for it.
	Rows int `json:"rows"`
	// Missing is how many rows carry none.
	Missing int `json:"missing"`
}

// Dimensions lines the dimensions up.
func (s *Service) Dimensions() []DimensionRow {
	events := s.store.ListEvents(store.EventFilter{})
	out := make([]DimensionRow, 0)
	for _, dim := range s.store.ListDimensions() {
		row := DimensionRow{DimID: dim.ID, Name: dim.Name, Values: dim.Values}
		for _, event := range events {
			if value := event.Dim(dim.ID); value != "" && dim.Allows(value) {
				row.Rows++
			} else {
				row.Missing++
			}
		}
		out = append(out, row)
	}
	return out
}

// TenantRow is one tenant's line in a report.
type TenantRow struct {
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
	Plan     string `json:"plan"`
	RawRows  bool   `json:"raw_rows"`
	Rows     int    `json:"rows"`
	Actors   int    `json:"actors"`
}

// Tenants lines the tenants up.
func (s *Service) Tenants() []TenantRow {
	out := make([]TenantRow, 0)
	for _, tenant := range s.store.ListTenants() {
		events := s.store.ListEvents(store.EventFilter{TenantID: tenant.ID})
		names := make([]string, 0, len(events))
		for _, event := range events {
			names = append(names, event.ActorID)
		}
		out = append(out, TenantRow{
			TenantID: tenant.ID,
			Name:     tenant.Name,
			Plan:     tenant.Plan,
			RawRows:  tenant.RawRows,
			Rows:     len(events),
			Actors:   stat.Unique(names),
		})
	}
	return out
}

// Board is every workable metric worked out over one scope.
type Board struct {
	Scope   string         `json:"scope"`
	Figures []query.Figure `json:"figures"`
	// Refused is the metrics that could not be worked out, by code.
	Refused []quality.Finding `json:"refused,omitempty"`
}

// Dashboard works every workable metric out over the scope on the context.
func (s *Service) Dashboard(ctx context.Context) (Board, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return Board{}, err
	}
	out := Board{Scope: held.Label()}

	faults := make([]error, 0)
	for _, metric := range s.store.ListMetrics(store.MetricFilter{}) {
		figure, err := s.query.Work(ctx, metric.ID)
		if err != nil {
			faults = append(faults, err)
			continue
		}
		out.Figures = append(out.Figures, figure)
	}
	out.Refused = quality.Fold(faults)
	return out, nil
}

// Daily is one metric's day by day series over the scope.
func (s *Service) Daily(ctx context.Context, metricID string) (query.SeriesOut, error) {
	return s.query.OverTime(ctx, metricID, window.GrainDay)
}

// Hourly is one metric's hour by hour series over the scope.
func (s *Service) Hourly(ctx context.Context, metricID string) (query.SeriesOut, error) {
	return s.query.OverTime(ctx, metricID, window.GrainHour)
}

// Cut is one metric grouped by one dimension.
func (s *Service) Cut(ctx context.Context, metricID, dimID string) (query.Grouped, error) {
	return s.query.ByDimension(ctx, metricID, dimID)
}

// Fan is one metric worked out shard by shard.
func (s *Service) Fan(ctx context.Context, metricID string) (shard.Scan, error) {
	return s.shard.Run(ctx, metricID)
}

// Health is what the quality board found over one day.
func (s *Service) Health(day time.Time) (quality.Report, error) {
	return s.quality.Check(window.DaySpan(day))
}

// Quiet is the sources that have gone quiet.
func (s *Service) Quiet() []quality.Finding {
	return s.quality.Sources()
}

// Grains hands back the grains a report can be cut into, in order.
func Grains() []window.Grain {
	out := []window.Grain{window.GrainHour, window.GrainDay}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Codes hands back every code the warehouse knows.
func Codes() []errs.Code {
	return errs.Codes()
}

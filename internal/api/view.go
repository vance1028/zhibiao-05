package api

import (
	"time"

	"zhibiao/internal/model"
	"zhibiao/internal/window"
)

// sourceOut is how a source is rendered.
type sourceOut struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	StateLabel string `json:"state_label"`
	ShardID    string `json:"shard_id"`
	LastDropAt string `json:"last_drop_at"`
	Rows       int    `json:"rows"`
	Feeding    bool   `json:"feeding"`
	Stale      bool   `json:"stale"`
}

func sourceView(source model.Source, now time.Time) sourceOut {
	return sourceOut{
		ID:         source.ID,
		Name:       source.Name,
		State:      string(source.State),
		StateLabel: model.SourceStateLabel(source.State),
		ShardID:    source.ShardID,
		LastDropAt: model.Stamp(source.LastDropAt),
		Rows:       source.Rows,
		Feeding:    source.Feeding(),
		Stale:      source.Stale(now),
	}
}

func sourceViews(sources []model.Source, now time.Time) []sourceOut {
	out := make([]sourceOut, 0, len(sources))
	for _, source := range sources {
		out = append(out, sourceView(source, now))
	}
	return out
}

// metricOut is how a metric is rendered.
type metricOut struct {
	ID        string `json:"id"`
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

func metricView(metric model.Metric) metricOut {
	return metricOut{
		ID:        metric.ID,
		Name:      metric.Name,
		Kind:      string(metric.Kind),
		KindLabel: model.KindLabel(metric.Kind),
		SourceID:  metric.SourceID,
		Unit:      metric.Unit,
		Event:     metric.Event,
		Place:     metric.Place,
		OverEvent: metric.OverEvent,
		Workable:  metric.Aggregatable(),
	}
}

func metricViews(metrics []model.Metric) []metricOut {
	out := make([]metricOut, 0, len(metrics))
	for _, metric := range metrics {
		out = append(out, metricView(metric))
	}
	return out
}

// dimOut is how a dimension is rendered.
type dimOut struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

func dimView(dim model.Dimension) dimOut {
	values := make([]string, len(dim.Values))
	copy(values, dim.Values)
	return dimOut{ID: dim.ID, Name: dim.Name, Values: values}
}

func dimViews(dims []model.Dimension) []dimOut {
	out := make([]dimOut, 0, len(dims))
	for _, dim := range dims {
		out = append(out, dimView(dim))
	}
	return out
}

// eventOut is how a raw row is rendered.
type eventOut struct {
	ID       string            `json:"id"`
	SourceID string            `json:"source_id"`
	TenantID string            `json:"tenant_id"`
	Name     string            `json:"name"`
	ActorID  string            `json:"actor_id"`
	At       string            `json:"at"`
	Day      string            `json:"day"`
	Hour     string            `json:"hour"`
	Value    int               `json:"value"`
	Dims     map[string]string `json:"dims"`
}

func eventView(event model.Event) eventOut {
	dims := make(map[string]string, len(event.Dims))
	for id, value := range event.Dims {
		dims[id] = value
	}
	return eventOut{
		ID:       event.ID,
		SourceID: event.SourceID,
		TenantID: event.TenantID,
		Name:     event.Name,
		ActorID:  event.ActorID,
		At:       model.Stamp(event.At),
		Day:      model.DayLabel(event.At),
		Hour:     model.HourLabel(event.At),
		Value:    event.Value,
		Dims:     dims,
	}
}

func eventViews(events []model.Event) []eventOut {
	out := make([]eventOut, 0, len(events))
	for _, event := range events {
		out = append(out, eventView(event))
	}
	return out
}

// bucketOut is how a bucket is rendered.
type bucketOut struct {
	Grain string `json:"grain"`
	Label string `json:"label"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func bucketViews(buckets []window.Bucket) []bucketOut {
	out := make([]bucketOut, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, bucketOut{
			Grain: string(bucket.Grain),
			Label: bucket.Label,
			Start: model.Stamp(bucket.Start),
			End:   model.Stamp(bucket.End()),
		})
	}
	return out
}

// Package store keeps the warehouse's books in memory.
//
// Everything is handed out by value and ordered by identifier, and every slice or
// map that crosses the boundary is copied, so a caller can never reach in and
// change what is on the books by accident.
package store

import (
	"sort"
	"sync"
	"time"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
)

// Store holds the books.
type Store struct {
	mu      sync.RWMutex
	now     time.Time
	sources map[string]model.Source
	dims    map[string]model.Dimension
	metrics map[string]model.Metric
	tenants map[string]model.Tenant
	shards  map[string]model.Shard
	events  map[string]model.Event
	nextID  int
}

// New builds an empty store pinned to an instant.
func New(now time.Time) *Store {
	return &Store{
		now:     now,
		sources: map[string]model.Source{},
		dims:    map[string]model.Dimension{},
		metrics: map[string]model.Metric{},
		tenants: map[string]model.Tenant{},
		shards:  map[string]model.Shard{},
		events:  map[string]model.Event{},
	}
}

// Now is the instant the books are kept at.
func (s *Store) Now() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now
}

// SetNow moves the books to another instant.
func (s *Store) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// NextEventID hands out the next event identifier.
func (s *Store) NextEventID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return "E-" + pad(s.nextID)
}

// SetNextEvent tells the store how many identifiers are already taken.
func (s *Store) SetNextEvent(taken int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if taken > s.nextID {
		s.nextID = taken
	}
}

func pad(n int) string {
	digits := []byte("0000")
	for i := len(digits) - 1; i >= 0 && n > 0; i-- {
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits)
}

// PutSource writes a source.
func (s *Store) PutSource(source model.Source) error {
	if source.ID == "" {
		return errs.New(errs.CodeBadRequest, "put a source with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources[source.ID] = source
	return nil
}

// Source reads one source.
func (s *Store) Source(id string) (model.Source, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	source, ok := s.sources[id]
	if !ok {
		return model.Source{}, errs.New(errs.CodeSourceNotFound, "no source %s on the books", id)
	}
	return source, nil
}

// SourceFilter narrows a source listing.
type SourceFilter struct {
	State   model.SourceState
	ShardID string
	Feeding bool
}

// ListSources hands back the sources that match, ordered by identifier.
func (s *Store) ListSources(filter SourceFilter) []model.Source {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Source, 0, len(s.sources))
	for _, source := range s.sources {
		if filter.State != "" && source.State != filter.State {
			continue
		}
		if filter.ShardID != "" && source.ShardID != filter.ShardID {
			continue
		}
		if filter.Feeding && !source.Feeding() {
			continue
		}
		out = append(out, source)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutDimension writes a dimension.
func (s *Store) PutDimension(dim model.Dimension) error {
	if dim.ID == "" {
		return errs.New(errs.CodeBadRequest, "put a dimension with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := dim
	kept.Values = make([]string, len(dim.Values))
	copy(kept.Values, dim.Values)
	s.dims[dim.ID] = kept
	return nil
}

// Dimension reads one dimension.
func (s *Store) Dimension(id string) (model.Dimension, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	dim, ok := s.dims[id]
	if !ok {
		return model.Dimension{}, errs.New(errs.CodeDimNotFound, "no dimension %s on the books", id)
	}
	out := dim
	out.Values = make([]string, len(dim.Values))
	copy(out.Values, dim.Values)
	return out, nil
}

// ListDimensions hands back every dimension, ordered by identifier.
func (s *Store) ListDimensions() []model.Dimension {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Dimension, 0, len(s.dims))
	for _, dim := range s.dims {
		kept := dim
		kept.Values = make([]string, len(dim.Values))
		copy(kept.Values, dim.Values)
		out = append(out, kept)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutMetric writes a metric.
func (s *Store) PutMetric(metric model.Metric) error {
	if metric.ID == "" {
		return errs.New(errs.CodeBadRequest, "put a metric with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.metrics[metric.ID] = metric
	return nil
}

// Metric reads one metric.
func (s *Store) Metric(id string) (model.Metric, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	metric, ok := s.metrics[id]
	if !ok {
		return model.Metric{}, errs.New(errs.CodeMetricNotFound, "no metric %s on the books", id)
	}
	return metric, nil
}

// MetricFilter narrows a metric listing.
type MetricFilter struct {
	Kind     model.Kind
	SourceID string
}

// ListMetrics hands back the metrics that match, ordered by identifier.
func (s *Store) ListMetrics(filter MetricFilter) []model.Metric {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Metric, 0, len(s.metrics))
	for _, metric := range s.metrics {
		if filter.Kind != "" && metric.Kind != filter.Kind {
			continue
		}
		if filter.SourceID != "" && metric.SourceID != filter.SourceID {
			continue
		}
		out = append(out, metric)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutTenant writes a tenant.
func (s *Store) PutTenant(tenant model.Tenant) error {
	if tenant.ID == "" {
		return errs.New(errs.CodeBadRequest, "put a tenant with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tenants[tenant.ID] = tenant
	return nil
}

// Tenant reads one tenant.
func (s *Store) Tenant(id string) (model.Tenant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tenant, ok := s.tenants[id]
	if !ok {
		return model.Tenant{}, errs.New(errs.CodeTenantNotFound, "no tenant %s on the books", id)
	}
	return tenant, nil
}

// ListTenants hands back every tenant, ordered by identifier.
func (s *Store) ListTenants() []model.Tenant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Tenant, 0, len(s.tenants))
	for _, tenant := range s.tenants {
		out = append(out, tenant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PutShard writes a shard.
func (s *Store) PutShard(shard model.Shard) error {
	if shard.ID == "" {
		return errs.New(errs.CodeBadRequest, "put a shard with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shards[shard.ID] = shard
	return nil
}

// ListShards hands back every shard, ordered by its place in the fan out.
func (s *Store) ListShards() []model.Shard {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.Shard, 0, len(s.shards))
	for _, shard := range s.shards {
		out = append(out, shard)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slot != out[j].Slot {
			return out[i].Slot < out[j].Slot
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// PutEvent writes one raw row.
//
// The dimension values are copied on the way in, so the caller's map and the one
// on the books never share.
func (s *Store) PutEvent(event model.Event) error {
	if event.ID == "" {
		return errs.New(errs.CodeBadRequest, "put an event with no identifier")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := event
	kept.Dims = make(map[string]string, len(event.Dims))
	for id, value := range event.Dims {
		kept.Dims[id] = value
	}
	s.events[event.ID] = kept
	return nil
}

// Event reads one raw row.
func (s *Store) Event(id string) (model.Event, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	event, ok := s.events[id]
	if !ok {
		return model.Event{}, errs.New(errs.CodeBadRequest, "no event %s on the books", id)
	}
	return copyEvent(event), nil
}

func copyEvent(event model.Event) model.Event {
	out := event
	out.Dims = make(map[string]string, len(event.Dims))
	for id, value := range event.Dims {
		out.Dims[id] = value
	}
	return out
}

// EventFilter narrows an event listing.
type EventFilter struct {
	SourceID string
	TenantID string
	Name     string
	ShardID  string
	From     time.Time
	To       time.Time
}

// ListEvents hands back the rows that match, ordered by identifier.
//
// Ordering by identifier is what makes every report reproducible: the rows come
// out in the order they were dropped, and that is the order the rest of the
// warehouse expects to keep seeing them in.
func (s *Store) ListEvents(filter EventFilter) []model.Event {
	s.mu.RLock()
	shardOf := map[string]string{}
	for id, source := range s.sources {
		shardOf[id] = source.ShardID
	}
	out := make([]model.Event, 0, len(s.events))
	for _, event := range s.events {
		if filter.SourceID != "" && event.SourceID != filter.SourceID {
			continue
		}
		if filter.TenantID != "" && event.TenantID != filter.TenantID {
			continue
		}
		if filter.Name != "" && event.Name != filter.Name {
			continue
		}
		if filter.ShardID != "" && shardOf[event.SourceID] != filter.ShardID {
			continue
		}
		if !filter.From.IsZero() && event.At.Before(filter.From) {
			continue
		}
		if !filter.To.IsZero() && !event.At.Before(filter.To) {
			continue
		}
		out = append(out, copyEvent(event))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// CountEvents is how many rows are on the books.
func (s *Store) CountEvents() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.events)
}

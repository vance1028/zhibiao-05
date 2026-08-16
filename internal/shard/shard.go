// Package shard works one metric out on every shard at once and adds the shards up.
//
// One goroutine per shard keeps a wide scan quick. The counter the goroutines are
// counted on has to be waited on before the result is read: each goroutine fills in
// only its own place and nothing else holds the caller up, so a pass that reaches
// the result without waiting reads places no shard has written yet. Raising the
// counter before each goroutine is started and waiting the counter out once the
// loop has finished is what makes the result whole.
package shard

import (
	"context"
	"sort"
	"sync"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/scope"
	"zhibiao/internal/stat"
	"zhibiao/internal/store"
)

// Service scans the shards.
type Service struct {
	store *store.Store
}

// New builds a shard service.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// Slice is what one shard contributed.
type Slice struct {
	ShardID string `json:"shard_id"`
	Name    string `json:"name"`
	// Sources is how many sources sit on the shard.
	Sources int `json:"sources"`
	// Rows is how many of the scope's rows the shard holds.
	Rows int `json:"rows"`
	// Actors is how many distinct actors those rows cover.
	Actors int `json:"actors"`
	// Sum is the values on the shard added up.
	Sum int `json:"sum"`
	// Max is the largest value on the shard, zero when it holds nothing.
	Max int `json:"max"`
}

// Scan is what one pass over every shard produced.
type Scan struct {
	MetricID string `json:"metric_id"`
	TenantID string `json:"tenant_id"`
	// Slices is every shard's contribution, ordered by the shard's place in the
	// fan out.
	Slices []Slice `json:"slices"`
	// Shards is how many shards the scan covered.
	Shards int `json:"shards"`
	// Rows is the rows of every shard added up.
	Rows int `json:"rows"`
	// Sum is the values of every shard added up.
	Sum int `json:"sum"`
	// Loaded is how many shards came back with any rows at all.
	Loaded int `json:"loaded"`
}

// Run works one metric out on every shard at once.
//
// Every goroutine writes only its own place in the result, and the counter is
// waited out after the loop, so every place has been written by the time the
// totals are added up.
func (s *Service) Run(ctx context.Context, metricID string) (Scan, error) {
	held, err := scope.Read(ctx)
	if err != nil {
		return Scan{}, err
	}
	metric, err := s.store.Metric(metricID)
	if err != nil {
		return Scan{}, err
	}

	shards := s.store.ListShards()
	out := Scan{MetricID: metric.ID, TenantID: held.TenantID, Shards: len(shards)}
	if len(shards) == 0 {
		return out, nil
	}

	slices := make([]Slice, len(shards))
	var wg sync.WaitGroup
	for i, sh := range shards {
		wg.Add(1)
		go func(at int, sh model.Shard) {
			defer wg.Done()
			slices[at] = s.look(held, metric, sh)
		}(i, sh)
	}
	wg.Wait()

	out.Slices = slices
	for _, one := range slices {
		out.Rows += one.Rows
		out.Sum += one.Sum
		if one.Rows > 0 {
			out.Loaded++
		}
	}
	return out, nil
}

// look works out one shard's contribution.
func (s *Service) look(held scope.Scope, metric model.Metric, sh model.Shard) Slice {
	out := Slice{ShardID: sh.ID, Name: sh.Name}
	out.Sources = len(s.store.ListSources(store.SourceFilter{ShardID: sh.ID}))

	events := s.store.ListEvents(store.EventFilter{
		TenantID: held.TenantID,
		ShardID:  sh.ID,
		Name:     metric.Event,
		From:     held.Span.From,
		To:       held.Span.To,
	})
	out.Rows = len(events)
	if out.Rows == 0 {
		return out
	}

	values := make([]int, 0, len(events))
	names := make([]string, 0, len(events))
	for _, event := range events {
		values = append(values, event.Value)
		names = append(names, event.ActorID)
	}
	out.Actors = stat.Unique(names)
	out.Sum = stat.Sum(values)
	if largest, err := stat.Max(values); err == nil {
		out.Max = largest
	}
	return out
}

// Busiest hands back the shards that hold rows, most rows first.
func (sc Scan) Busiest() []Slice {
	out := make([]Slice, 0, len(sc.Slices))
	for _, one := range sc.Slices {
		if one.Rows == 0 {
			continue
		}
		out = append(out, one)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rows != out[j].Rows {
			return out[i].Rows > out[j].Rows
		}
		return out[i].ShardID < out[j].ShardID
	})
	return out
}

// Balanced reports whether no shard holds more than twice the average.
func (sc Scan) Balanced() bool {
	if sc.Shards == 0 || sc.Rows == 0 {
		return true
	}
	average := sc.Rows / sc.Shards
	for _, one := range sc.Slices {
		if one.Rows > 2*average+1 {
			return false
		}
	}
	return true
}

// Named reports whether every shard in the result carries its identifier.
//
// A shard that came back with nothing at all still names itself; a blank name
// means the caller read the result before the shard wrote it.
func (sc Scan) Named() bool {
	for _, one := range sc.Slices {
		if one.ShardID == "" {
			return false
		}
	}
	return true
}

// Blanks counts the places in the result no shard ever wrote.
func (sc Scan) Blanks() int {
	n := 0
	for _, one := range sc.Slices {
		if one.ShardID == "" {
			n++
		}
	}
	return n
}

// Total works the metric out over every shard added up.
func (s *Service) Total(ctx context.Context, metricID string) (int, error) {
	scan, err := s.Run(ctx, metricID)
	if err != nil {
		return 0, err
	}
	if !scan.Named() {
		return 0, errs.New(errs.CodeNoRows,
			"%d of %d shard(s) never reported", scan.Blanks(), scan.Shards)
	}
	return scan.Sum, nil
}

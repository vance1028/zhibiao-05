// Package quality checks the rows and writes down what is wrong with them.
//
// A check can find the same kind of problem on many rows, and the board only wants
// each kind written down once, with a count. Deciding whether a finding it just
// made is one it has already written down means asking whether two failures are
// the same kind of failure, which is what errs.SameKind answers.
package quality

import (
	"sort"
	"time"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

// Service checks the rows.
type Service struct {
	store *store.Store
}

// New builds a quality service.
func New(st *store.Store) *Service {
	return &Service{store: st}
}

// Finding is one kind of problem, with how often it came up.
type Finding struct {
	Code string `json:"code"`
	// Detail is the sentence for the first row it was found on.
	Detail string `json:"detail"`
	// Rows is how many rows carry this kind of problem.
	Rows int `json:"rows"`
	// FirstRow is the first row it was found on.
	FirstRow string `json:"first_row"`
	// AboutTheData reports whether it is about a row rather than about the ask.
	AboutTheData bool `json:"about_the_data"`
}

// Report is what one pass over the rows found.
type Report struct {
	// Rows is how many rows were checked.
	Rows int `json:"rows"`
	// Clean is how many rows had nothing wrong with them.
	Clean int `json:"clean"`
	// Findings is every kind of problem, worst first.
	Findings []Finding `json:"findings"`
	// Kinds is how many distinct kinds of problem there are.
	Kinds int `json:"kinds"`
	// Faults is how many rows had something wrong with them.
	Faults int `json:"faults"`
}

// checkRow works out what is wrong with one row, or nothing at all.
func (s *Service) checkRow(event model.Event, now time.Time, seenIDs map[string]bool) error {
	if event.Value < 0 {
		return errs.New(errs.CodeValueOutOfRange,
			"row %s carries a value of %s", event.ID, model.Whole(event.Value))
	}
	if event.ActorID == "" {
		return errs.New(errs.CodeValueMissing, "row %s names no actor", event.ID)
	}
	if len(event.Dims) == 0 {
		return errs.New(errs.CodeValueMissing, "row %s carries no dimension at all", event.ID)
	}
	if seenIDs[rowKey(event)] {
		return errs.New(errs.CodeDuplicateRow,
			"row %s repeats %s for actor %s at %s",
			event.ID, event.Name, event.ActorID, model.Stamp(event.At))
	}
	if event.At.After(now) {
		return errs.New(errs.CodeValueOutOfRange,
			"row %s is stamped %s, which is later than now", event.ID, model.Stamp(event.At))
	}
	source, err := s.store.Source(event.SourceID)
	if err != nil {
		return err
	}
	if source.Stale(now) {
		return errs.Wrap(errs.CodeSourceStale, errs.Sentinel(errs.CodeSourceStale),
			"row %s comes from %s, whose last drop was %s",
			event.ID, source.ID, model.Stamp(source.LastDropAt))
	}
	return nil
}

// Check looks every row of a span over and writes down what is wrong.
//
// Findings of the same kind are folded together, so the board reads one line per
// kind with a count rather than one line per row.
func (s *Service) Check(span window.Span) (Report, error) {
	if !span.To.After(span.From) {
		return Report{}, errs.New(errs.CodeBadRequest,
			"a span from %s to %s", model.Stamp(span.From), model.Stamp(span.To))
	}

	now := s.store.Now()
	events := s.store.ListEvents(store.EventFilter{From: span.From, To: span.To})
	out := Report{Rows: len(events)}

	seenIDs := map[string]bool{}
	held := make([]error, 0)
	counts := make([]int, 0)
	firsts := make([]string, 0)

	for _, event := range events {
		fault := s.checkRow(event, now, seenIDs)
		seenIDs[rowKey(event)] = true
		if fault == nil {
			out.Clean++
			continue
		}
		out.Faults++

		at := -1
		for i, known := range held {
			if errs.SameKind(known, fault) {
				at = i
				break
			}
		}
		if at >= 0 {
			counts[at]++
			continue
		}
		held = append(held, fault)
		counts = append(counts, 1)
		firsts = append(firsts, event.ID)
	}

	for i, fault := range held {
		out.Findings = append(out.Findings, Finding{
			Code:         string(errs.CodeOf(fault)),
			Detail:       errs.DetailOf(fault),
			Rows:         counts[i],
			FirstRow:     firsts[i],
			AboutTheData: errs.AboutTheData(fault),
		})
	}
	sort.Slice(out.Findings, func(i, j int) bool {
		if out.Findings[i].Rows != out.Findings[j].Rows {
			return out.Findings[i].Rows > out.Findings[j].Rows
		}
		return out.Findings[i].Code < out.Findings[j].Code
	})
	out.Kinds = len(out.Findings)
	return out, nil
}

// Fold folds a batch of failures into one line per kind.
//
// It is the same folding Check does, offered on its own so a caller can hand in
// failures from anywhere.
func Fold(faults []error) []Finding {
	held := make([]error, 0)
	counts := make([]int, 0)

	for _, fault := range faults {
		if fault == nil {
			continue
		}
		at := -1
		for i, known := range held {
			if errs.SameKind(known, fault) {
				at = i
				break
			}
		}
		if at >= 0 {
			counts[at]++
			continue
		}
		held = append(held, fault)
		counts = append(counts, 1)
	}

	out := make([]Finding, 0, len(held))
	for i, fault := range held {
		out = append(out, Finding{
			Code:         string(errs.CodeOf(fault)),
			Detail:       errs.DetailOf(fault),
			Rows:         counts[i],
			AboutTheData: errs.AboutTheData(fault),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rows != out[j].Rows {
			return out[i].Rows > out[j].Rows
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// Kinds is how many distinct kinds a batch of findings holds.
func Kinds(findings []Finding) int {
	return len(findings)
}

// Sources checks which sources have gone quiet.
func (s *Service) Sources() []Finding {
	now := s.store.Now()
	faults := make([]error, 0)
	for _, source := range s.store.ListSources(store.SourceFilter{}) {
		if source.Stale(now) {
			faults = append(faults, errs.New(errs.CodeSourceStale,
				"source %s last dropped anything at %s", source.ID, model.Stamp(source.LastDropAt)))
		}
	}
	return Fold(faults)
}

// rowKey is what makes two rows the same row: the same thing happening to the same
// actor at the same minute.
func rowKey(event model.Event) string {
	return event.Name + "/" + event.ActorID + "/" + model.Stamp(event.At)
}

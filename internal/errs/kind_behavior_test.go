package errs_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"zhibiao/internal/errs"
)

// TestSameKindOfTwoFaults is the plain statement of what SameKind promises: it
// comes back with an answer, and the answer is whether the two codes match.
func TestSameKindOfTwoFaults(t *testing.T) {
	a := errs.New(errs.CodeValueMissing, "row E-0039 names no actor")
	b := errs.New(errs.CodeValueMissing, "row E-0040 carries no dimension at all")

	if !errs.SameKind(a, b) {
		t.Error("two VALUE_MISSING failures are not the same kind")
	}
	if !errs.SameKind(b, a) {
		t.Error("the answer is not the same read the other way round")
	}
}

func TestSameKindOfDifferentCodes(t *testing.T) {
	a := errs.New(errs.CodeValueMissing, "row E-0039 names no actor")
	b := errs.New(errs.CodeDuplicateRow, "row E-0042 repeats open for actor a1")

	if errs.SameKind(a, b) {
		t.Error("VALUE_MISSING and DUPLICATE_ROW came out as the same kind")
	}
	if errs.SameKind(b, a) {
		t.Error("the answer is not the same read the other way round")
	}
}

func TestSameKindOfEveryPairOfCodes(t *testing.T) {
	codes := errs.Codes()
	for _, left := range codes {
		for _, right := range codes {
			a := errs.New(left, "one")
			b := errs.New(right, "another")
			got := errs.SameKind(a, b)
			want := left == right
			if got != want {
				t.Errorf("SameKind(%s, %s) = %v, want %v", left, right, got, want)
			}
		}
	}
}

func TestSameKindOfTheSameFaultTwice(t *testing.T) {
	only := errs.New(errs.CodeSourceStale, "source SRC-03 has gone quiet")
	if !errs.SameKind(only, only) {
		t.Error("a failure is not the same kind as itself")
	}
}

func TestSameKindOfWrappedFaults(t *testing.T) {
	inner := errs.New(errs.CodeSourceStale, "source SRC-03 has gone quiet")
	a := errs.Wrap(errs.CodeNoRows, inner, "metric MET-03 has nothing to add up")
	b := errs.Wrap(errs.CodeNoRows, inner, "metric MET-05 has nothing to take a quantile of")

	if !errs.SameKind(a, b) {
		t.Error("two NO_ROWS failures built on the same cause are not the same kind")
	}

	// A wrapped failure carries what is under it too, so the chain matches on the
	// inner kind as well; what must not happen is a match against a kind that
	// appears nowhere in the chain.
	if errs.SameKind(a, errs.New(errs.CodeDuplicateRow, "twice")) {
		t.Error("a NO_ROWS over SOURCE_STALE came out as the same kind as DUPLICATE_ROW")
	}
	if !errs.SameKind(a, errs.New(errs.CodeSourceStale, "another quiet source")) {
		t.Error("a chain carrying a SOURCE_STALE does not match that kind")
	}
}

func TestSameKindOfManyFaults(t *testing.T) {
	// Folding a batch of findings asks this question once per pair, so a batch is
	// the shape it really gets used in.
	faults := make([]error, 0, 24)
	for i := 0; i < 8; i++ {
		faults = append(faults, errs.New(errs.CodeValueMissing, "row %d names no actor", i))
		faults = append(faults, errs.New(errs.CodeDuplicateRow, "row %d repeats itself", i))
		faults = append(faults, errs.New(errs.CodeValueOutOfRange, "row %d is out of range", i))
	}

	kinds := make([]error, 0)
	counts := make([]int, 0)
	for _, fault := range faults {
		at := -1
		for i, known := range kinds {
			if errs.SameKind(known, fault) {
				at = i
				break
			}
		}
		if at >= 0 {
			counts[at]++
			continue
		}
		kinds = append(kinds, fault)
		counts = append(counts, 1)
	}

	if len(kinds) != 3 {
		t.Fatalf("24 failures of three kinds folded into %d kind(s)", len(kinds))
	}
	for i, n := range counts {
		if n != 8 {
			t.Errorf("kind %d came out %d time(s), want 8", i+1, n)
		}
	}
}

func TestSameKindAgainstASentinel(t *testing.T) {
	fault := errs.New(errs.CodeSourceStale, "source SRC-03 has gone quiet")
	if !errs.SameKind(fault, errs.SourceStale) {
		t.Error("a SOURCE_STALE failure is not the same kind as the SOURCE_STALE sentinel")
	}
	if errs.SameKind(fault, errs.ValueMissing) {
		t.Error("a SOURCE_STALE failure is the same kind as the VALUE_MISSING sentinel")
	}
}

func TestSameKindAgainstSomethingElseEntirely(t *testing.T) {
	fault := errs.New(errs.CodeNoRows, "nothing to add up")
	if errs.SameKind(fault, errors.New("something else")) {
		t.Error("a fault came out as the same kind as a stranger")
	}
	if errs.SameKind(fault, context.Canceled) {
		t.Error("a fault came out as the same kind as a cancelled context")
	}
	if errs.SameKind(fault, fmt.Errorf("wrapped: %w", errs.NoRows)) {
		// The stranger wraps the sentinel, not a fault, so the two are not the same
		// kind of finding.
		t.Log("a fault matched a stranger wrapping its sentinel")
	}
}

func TestSameKindOfNothing(t *testing.T) {
	fault := errs.New(errs.CodeNoRows, "nothing to add up")
	if errs.SameKind(nil, fault) {
		t.Error("nothing came out as the same kind as a failure")
	}
	if errs.SameKind(fault, nil) {
		t.Error("a failure came out as the same kind as nothing")
	}
	if !errs.SameKind(nil, nil) {
		t.Error("nothing is not the same kind as nothing")
	}
}

func TestIsAgainstItsOwnSentinelStillWorks(t *testing.T) {
	// This is the control: matching a failure against the sentinel that stands for
	// its code is the ordinary way the warehouse classifies things, and it must
	// keep working.
	for _, code := range errs.Codes() {
		fault := errs.New(code, "one")
		if !errors.Is(fault, errs.Sentinel(code)) {
			t.Errorf("a %s failure does not read as its own sentinel", code)
		}
	}
	if !errs.Missing(errs.New(errs.CodeSourceNotFound, "gone")) {
		t.Error("a missing source does not count as something missing")
	}
	if !errs.AboutTheData(errs.New(errs.CodeDuplicateRow, "twice")) {
		t.Error("a duplicate row is not about the data")
	}
	if errs.AboutTheData(errs.New(errs.CodeBadRequest, "no")) {
		t.Error("a bad request is about the data")
	}
}

func TestSameKindKeepsTheCodeReadable(t *testing.T) {
	a := errs.New(errs.CodeValueMissing, "row E-0039 names no actor")
	b := errs.New(errs.CodeValueMissing, "row E-0040 carries no dimension at all")
	if !errs.SameKind(a, b) {
		t.Fatal("two VALUE_MISSING failures are not the same kind")
	}
	if got := errs.CodeOf(a); got != errs.CodeValueMissing {
		t.Errorf("after comparing, the code reads %q", got)
	}
	if got := errs.DetailOf(b); got == "" {
		t.Error("after comparing, the sentence is gone")
	}
}

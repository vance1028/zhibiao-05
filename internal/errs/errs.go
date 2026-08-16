// Package errs carries the codes the analytics warehouse refuses work with.
//
// A failure knows its code, and two failures count as the same kind when their
// codes match. That comparison is what Is answers, and it has to answer it by
// looking at the two codes itself: handing the question straight back to the other
// failure only asks the same question the other way round, and neither side ever
// gets to a plain answer.
package errs

import (
	"errors"
	"fmt"
	"sort"
)

// Code names a kind of failure.
type Code string

// The codes the warehouse uses.
const (
	CodeBadRequest      Code = "BAD_REQUEST"
	CodeSourceNotFound  Code = "SOURCE_NOT_FOUND"
	CodeMetricNotFound  Code = "METRIC_NOT_FOUND"
	CodeTenantNotFound  Code = "TENANT_NOT_FOUND"
	CodeDimNotFound     Code = "DIM_NOT_FOUND"
	CodeNoScope         Code = "NO_SCOPE"
	CodeOutOfWindow     Code = "OUT_OF_WINDOW"
	CodeNoRows          Code = "NO_ROWS"
	CodeSourceStale     Code = "SOURCE_STALE"
	CodeValueMissing    Code = "VALUE_MISSING"
	CodeValueOutOfRange Code = "VALUE_OUT_OF_RANGE"
	CodeDuplicateRow    Code = "DUPLICATE_ROW"
	CodeNotAggregatable Code = "NOT_AGGREGATABLE"
)

// The sentinel that stands for each code.
var (
	BadRequest      = errors.New(string(CodeBadRequest))
	SourceNotFound  = errors.New(string(CodeSourceNotFound))
	MetricNotFound  = errors.New(string(CodeMetricNotFound))
	TenantNotFound  = errors.New(string(CodeTenantNotFound))
	DimNotFound     = errors.New(string(CodeDimNotFound))
	NoScope         = errors.New(string(CodeNoScope))
	OutOfWindow     = errors.New(string(CodeOutOfWindow))
	NoRows          = errors.New(string(CodeNoRows))
	SourceStale     = errors.New(string(CodeSourceStale))
	ValueMissing    = errors.New(string(CodeValueMissing))
	ValueOutOfRange = errors.New(string(CodeValueOutOfRange))
	DuplicateRow    = errors.New(string(CodeDuplicateRow))
	NotAggregatable = errors.New(string(CodeNotAggregatable))
)

var sentinels = map[Code]error{
	CodeBadRequest:      BadRequest,
	CodeSourceNotFound:  SourceNotFound,
	CodeMetricNotFound:  MetricNotFound,
	CodeTenantNotFound:  TenantNotFound,
	CodeDimNotFound:     DimNotFound,
	CodeNoScope:         NoScope,
	CodeOutOfWindow:     OutOfWindow,
	CodeNoRows:          NoRows,
	CodeSourceStale:     SourceStale,
	CodeValueMissing:    ValueMissing,
	CodeValueOutOfRange: ValueOutOfRange,
	CodeDuplicateRow:    DuplicateRow,
	CodeNotAggregatable: NotAggregatable,
}

// Fault is one refusal, carrying the code that names it and the failure it was
// built on top of.
type Fault struct {
	Code   Code
	Detail string
	cause  error
}

// New builds a fault with a code and a sentence.
func New(code Code, format string, args ...any) *Fault {
	return &Fault{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Wrap builds a fault on top of another failure.
func Wrap(code Code, cause error, format string, args ...any) *Fault {
	if cause == nil {
		return nil
	}
	return &Fault{Code: code, Detail: fmt.Sprintf(format, args...), cause: cause}
}

// Error renders the fault the way an analyst reads it.
func (f *Fault) Error() string {
	if f == nil {
		return ""
	}
	if f.cause != nil {
		return fmt.Sprintf("%s: %s: %v", f.Code, f.Detail, f.cause)
	}
	return fmt.Sprintf("%s: %s", f.Code, f.Detail)
}

// Unwrap hands back the failure underneath, if there is one.
func (f *Fault) Unwrap() error {
	if f == nil {
		return nil
	}
	return f.cause
}

// Is answers whether this fault counts as the target.
//
// Two faults are the same kind when their codes are the same, and this decides
// that here by reading both codes. Against anything else the target has to be the
// sentinel that stands for this fault's code.
func (f *Fault) Is(target error) bool {
	if f == nil || target == nil {
		return false
	}
	var other *Fault
	if errors.As(target, &other) {
		return other != nil && f.Code == other.Code
	}
	return target == sentinels[f.Code]
}

// CodeOf reads the code off the outermost fault in a chain.
func CodeOf(err error) Code {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault.Code
	}
	if err != nil {
		return CodeBadRequest
	}
	return ""
}

// DetailOf reads the sentence an analyst reads.
func DetailOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Deepest reads the code off the innermost fault in a chain.
func Deepest(err error) Code {
	last := Code("")
	for err != nil {
		var fault *Fault
		if !errors.As(err, &fault) {
			break
		}
		last = fault.Code
		err = fault.cause
	}
	return last
}

// SameKind reports whether two failures are the same kind of failure.
//
// It is the question the quality board asks when it decides whether a finding it
// just made is one it has already written down.
func SameKind(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return errors.Is(a, b)
}

// Missing reports whether a failure says something was not on the books.
func Missing(err error) bool {
	for _, kind := range []error{SourceNotFound, MetricNotFound, TenantNotFound, DimNotFound} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}

// AboutTheData reports whether a failure is about a row rather than about the ask.
func AboutTheData(err error) bool {
	for _, kind := range []error{ValueMissing, ValueOutOfRange, DuplicateRow, SourceStale} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}

// Known reports whether a code is one of ours.
func Known(code Code) bool {
	_, ok := sentinels[code]
	return ok
}

// Codes hands back every code the warehouse knows, in order.
func Codes() []Code {
	out := make([]Code, 0, len(sentinels))
	for code := range sentinels {
		out = append(out, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Sentinel hands back the sentinel that stands for a code.
func Sentinel(code Code) error {
	return sentinels[code]
}

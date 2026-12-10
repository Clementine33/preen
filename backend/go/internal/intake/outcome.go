package intake

import (
	"context"
	"errors"
	"slices"

	"github.com/Clementine33/preen/backend/internal/workset"
)

// outcome is how a run ended and the reason code recorded with it.
type outcome struct {
	result Result
	code   string
}

// stopError carries an outcome up from the step that hit it.
type stopError struct{ outcome }

func (e *stopError) Error() string { return string(e.result) + ": " + e.code }

func stop(result Result, code string) error { return &stopError{outcome{result, code}} }

// classify turns whatever ended a run into its outcome (ADR 0021 decisions 5):
// a busy or replaced record at the replacement is a refusal; a Workset that
// vanished or moved on mid-run, or shutdown, stops the run; anything else fails
// it. Either way the copies the run did not settle stay in the ledger.
func classify(ctx context.Context, err error) outcome {
	if ctx.Err() != nil {
		return outcome{ResultStopped, ReasonShutdown}
	}
	if se, ok := errors.AsType[*stopError](err); ok {
		return se.outcome
	}
	we, ok := workset.AsError(err)
	if !ok {
		return outcome{ResultFailed, "INTERNAL"}
	}
	switch {
	case we.Code == "RECORD_BUSY" || we.Code == "RECORD_COVERS_PENDING" || we.Code == "RECORD_REPLACED":
		return outcome{ResultRefused, we.Code}
	case we.Kind == workset.ErrKindNotFound || we.Code == "VERSION_CONFLICT" || we.Code == "COVER_DELIVERY_PENDING":
		return outcome{ResultStopped, we.Code}
	case we.Code == "PLAN_NOT_EXECUTABLE" &&
		(slices.Contains(we.Details, workset.ExecBlockedNotCurrent) || slices.Contains(we.Details, workset.ExecBlockedDraft)):
		return outcome{ResultStopped, we.Code}
	}
	return outcome{ResultFailed, we.Code}
}

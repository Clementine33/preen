package conversion

import (
	"context"
	"encoding/json"

	"github.com/Clementine33/preen/backend/internal/workset"
)

// reasonUnattended is recorded for every conversion member: conversion is not
// automated in this release and its verdict is always attention (ADR 0021).
const reasonUnattended = "CONVERSION_NOT_AUTOMATED"

var attentionVerdict = workset.MemberVerdict{Verdict: workset.VerdictAttention, ReasonCode: reasonUnattended}

var _ workset.UnattendedVerdictTask = (*Task)(nil)

// PlanVerdict is always attention.
func (*Task) PlanVerdict(json.RawMessage) (workset.MemberVerdict, error) {
	return attentionVerdict, nil
}

// ExecutionVerdict is always attention.
func (*Task) ExecutionVerdict(
	context.Context, json.RawMessage, workset.ExecutionComponentView,
) (workset.MemberVerdict, error) {
	return attentionVerdict, nil
}

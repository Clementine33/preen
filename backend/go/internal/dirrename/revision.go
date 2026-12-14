package dirrename

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/Clementine33/preen/backend/internal/workset"
)

func (*Task) RevisionMembers(in workset.RevisionFacts) ([]workset.RevisionMemberFacts, error) {
	d, err := decodeDraft(in.DraftSnapshot)
	if err != nil {
		return nil, err
	}
	excluded := map[string]bool{}
	for _, m := range d.Members {
		excluded[m.MemberID] = m.Excluded
	}
	payload, _ := json.Marshal(d.Common)
	out := make([]workset.RevisionMemberFacts, 0, len(in.Members))
	for _, m := range in.Members {
		out = append(
			out,
			workset.RevisionMemberFacts{
				MemberID:   m.MemberID,
				FolderPath: m.FolderPath,
				Excluded:   excluded[m.MemberID],
				Payload:    payload,
				Sources:    map[string]string{"template": "common"},
			},
		)
	}
	return out, nil
}
func (*Task) ReviewRevision(in workset.RevisionFacts) (workset.PlanReview, error) {
	if err := validateRevision(in); err != nil {
		return workset.PlanReview{}, err
	}
	common, err := decodeCommon([]byte(in.Detail.Steps[0].PolicyJSON))
	if err != nil {
		return workset.PlanReview{}, err
	}
	if err := validateCommon(common); err != nil {
		return workset.PlanReview{}, err
	}
	payload, _ := json.Marshal(common)
	review := workset.PlanReview{
		Payload: payload,
		Tags:    []string{},
		Units:   []workset.UnitReview{},
	}
	for _, c := range in.Detail.Components {
		var o Outcome
		if err := json.Unmarshal([]byte(c.OutcomeJSON), &o); err != nil {
			return review, err
		}
		operations := 0
		if o.Action == "rename" {
			operations = 1
		}
		review.Units = append(
			review.Units,
			workset.UnitReview{Payload: json.RawMessage(c.OutcomeJSON), Operations: operations},
		)
	}
	return review, nil
}
func validateRevision(in workset.RevisionFacts) error {
	if in.Detail == nil || in.Detail.Plan.TaskSchemaVersion != planSchemaVersion || len(in.Detail.Steps) != 1 ||
		in.Detail.Steps[0].PolicySchemaVersion != planSchemaVersion {
		return workset.NewError(
			workset.ErrKindInvalidArgument,
			"UNSUPPORTED_SCHEMA_VERSION",
			"unsupported rename revision",
			nil,
		)
	}
	return nil
}
func (t *Task) EvaluateRevision(ctx context.Context, in workset.RevisionFacts) (workset.RevisionHealth, error) {
	health := workset.RevisionHealth{StaleRoots: []int{}}
	if err := ctx.Err(); err != nil {
		return health, err
	}
	if err := validateRevision(in); err != nil {
		return health, err
	}
	common, err := decodeCommon([]byte(in.Detail.Steps[0].PolicyJSON))
	if err != nil {
		return health, err
	}
	if err = validateCommon(common); err != nil {
		return health, err
	}
	paths := make([]string, 0, len(in.Detail.Roots))
	for _, r := range in.Detail.Roots {
		if in.InputRoots == nil || slices.Contains(in.InputRoots, r.RootPath) {
			paths = append(paths, r.RootPath)
		}
	}
	works, err := t.catalog.RenameWorks(ctx, in.Detail.Plan.RootPath, paths)
	if err != nil {
		return health, err
	}
	directories, occupants, readErrors := t.readParentDirectories(ctx, paths)
	for _, err := range readErrors {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return health, err
		}
	}
	outcomes := map[int]Outcome{}
	for _, c := range in.Detail.Components {
		var o Outcome
		if err := json.Unmarshal([]byte(c.OutcomeJSON), &o); err != nil {
			return health, err
		}
		outcomes[c.RootIndex] = o
	}
	// A blocked folder is skipped by the run, never a reason to refuse it.
	for _, r := range in.Detail.Roots {
		if !slices.Contains(paths, r.RootPath) {
			continue
		}
		parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(r.RootPath)))
		directory := directories[parent]
		o := outcomes[r.RootIndex]
		live := planName(common, &workset.WorksetMember{
			MemberID: o.MemberID, FolderPath: r.RootPath,
		}, works[r.RootPath], directory, occupants[parent], parent)
		// Batch collisions are frozen globally; a per-root read cannot recreate
		// that reason. Comparing proposals also supports older mtime fingerprints.
		if o.ReasonCode == "TARGET_COLLISION" && live.ReasonCode == "" {
			live.Action, live.ReasonCode = o.Action, o.ReasonCode
		}
		if readErrors[parent] != nil || live != o {
			health.StaleRoots = append(health.StaleRoots, r.RootIndex)
		}
	}
	health.InputMoved = len(health.StaleRoots) > 0
	return health, nil
}

// MemberConclusion preserves this member's sole frozen component, including
// optional fields. Excluded members and members without input have no component.
func (*Task) MemberConclusion(components []json.RawMessage) (json.RawMessage, error) {
	if len(components) == 0 {
		return nil, nil
	}
	return components[0], nil
}

// MemberCategory files a member by its sole component: rename, blocked or
// unchanged (a noop: the folder already has its target name).
func (*Task) MemberCategory(components []json.RawMessage) string {
	if len(components) == 0 {
		return ""
	}
	var o Outcome
	if json.Unmarshal(components[0], &o) != nil {
		return ""
	}
	if o.Action == "noop" {
		return "unchanged"
	}
	return o.Action
}

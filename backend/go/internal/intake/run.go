package intake

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Clementine33/preen/backend/internal/library"
	"github.com/Clementine33/preen/backend/internal/workset"
)

// member pairs a ledger copy with the Workset member standing for it.
type member struct{ copyID, memberID string }

// execute runs every enabled step over the ledger's unfinished copies and
// settles the ledger from the verdicts. Copies a stopped or failed run could not
// judge go back to pending.
func (s *Service) execute(r *activeRun) outcome {
	ctx := s.ctx
	libraryID := r.sum.LibraryID
	cands := r.cands
	if len(cands) > workset.MaxMembers {
		slog.Warn("intake run refused", "library_id", libraryID,
			"reason_code", ReasonTooManyCandidates, "count", len(cands))
		return outcome{ResultRefused, ReasonTooManyCandidates}
	}
	lib, err := s.store.GetLibrary(libraryID)
	if err != nil {
		slog.Error("intake run failed", "library_id", libraryID, "reason_code", "INTERNAL", "err", err)
		return outcome{ResultFailed, "INTERNAL"}
	}
	members, settle, err := s.replaceWorkset(ctx, r, lib, cands)
	if err != nil {
		return ended(ctx, libraryID, err)
	}
	judged := make(map[string]bool, len(cands)) // copies this run is done with
	for _, st := range settle {
		judged[st.CopyID] = true
	}
	var runErr error
	var excluded []string // members an earlier step did not pass
	for _, st := range r.steps {
		var verdicts map[string]workset.MemberVerdict
		verdicts, runErr = s.runStep(ctx, r, st, members, excluded)
		next := members[:0:0]
		// A failed step still hands back the verdicts it had; a member without
		// one is unjudged.
		for _, m := range members {
			v, ok := verdicts[m.memberID]
			switch {
			case !ok:
			case v.Verdict == workset.VerdictPass:
				next = append(next, m)
			default:
				excluded = append(excluded, m.memberID)
				judged[m.copyID] = true
				// An ignored copy has no row left to settle and is not counted.
				if v.ReasonCode != ReasonIgnored {
					settle = append(settle, verdictSettlement(m.copyID, st.kind, v))
				}
			}
		}
		if runErr != nil {
			break
		}
		members = next
	}
	if runErr == nil {
		for _, m := range members {
			settle = append(settle, Settlement{CopyID: m.copyID, Done: true})
		}
	} else {
		// A copy this run did not judge is not re-judged: it goes back to pending
		// rather than keep an attention reason a later step never confirmed.
		for _, c := range cands {
			if !judged[c.CopyID] {
				settle = append(settle, Settlement{CopyID: c.CopyID, State: string(library.IntakePending)})
			}
		}
	}
	// Settle even after shutdown began: the verdicts already judged are final.
	if err = s.store.SettleIntake(libraryID, settle); err != nil {
		slog.Error("intake ledger not settled", "library_id", libraryID, "err", err)
		return outcome{ResultFailed, "INTERNAL"}
	}
	for _, st := range settle {
		switch {
		case st.Done:
			r.sum.Passed++
		case st.State == string(library.IntakeAttention):
			r.sum.Attention++
		default:
			r.sum.Deferred++
		}
	}
	if runErr != nil {
		return ended(ctx, libraryID, runErr)
	}
	return outcome{ResultSucceeded, ""}
}

// ended classifies what ended the run and logs it: the summary keeps only the
// reason code, so the error itself is otherwise lost. A stop (shutdown, a
// Workset the user moved on) is ordinary and stays quiet.
func ended(ctx context.Context, libraryID string, err error) outcome {
	o := classify(ctx, err)
	switch o.result {
	case ResultFailed:
		slog.Error("intake run failed", "library_id", libraryID, "reason_code", o.code, "err", err)
	case ResultRefused:
		slog.Warn("intake run refused", "library_id", libraryID, "reason_code", o.code)
	case ResultRunning, ResultSucceeded, ResultStopped, ResultInterrupted:
	}
	return o
}

// verdictSettlement maps a non-pass verdict to its ledger row: attention stays
// attention, defer goes back to pending, both with the step and reason.
func verdictSettlement(copyID, step string, v workset.MemberVerdict) Settlement {
	state := library.IntakePending
	if v.Verdict == workset.VerdictAttention {
		state = library.IntakeAttention
	}
	return Settlement{CopyID: copyID, State: string(state), Step: step, ReasonCode: v.ReasonCode}
}

// replaceWorkset replaces the library's Workset with the candidates. The busy
// checks run inside the replacement's transaction against the record that
// transaction reads as current (RefuseUnsettledCovers, and the always-on
// session check), and the record seen here is the expected one, so a Workset
// the user replaced meanwhile fails the replacement. Candidates that could not
// become members go back to pending right away.
func (s *Service) replaceWorkset(
	ctx context.Context, r *activeRun, lib *library.Library, cands []Candidate,
) ([]member, []Settlement, error) {
	first := r.steps[0].kind
	current, err := s.worksets.GetCurrentWorkset(ctx, lib.ID, first)
	if err != nil {
		return nil, nil, err
	}
	expected := ""
	if current != nil {
		expected = current.WorksetID
	}
	byDir := make(map[string]Candidate, len(cands))
	dirIDs := make([]string, 0, len(cands))
	for _, c := range cands {
		id := library.DirID(lib.ID, lib.RootPath, c.RelPath)
		byDir[id] = c
		dirIDs = append(dirIDs, id)
	}
	res, err := s.worksets.CreateCurrentWorkset(ctx, workset.CreateCurrentRequest{
		LibraryID:             lib.ID,
		OperationType:         first,
		Selection:             workset.Selection{DirIDs: dirIDs},
		ExpectedCurrentID:     expected,
		RefuseUnsettledCovers: true,
	})
	if err != nil {
		return nil, nil, err
	}
	r.sum.WorksetID = res.Workset.WorksetID
	s.saveAndNotify(r.sum)
	byRel := make(map[string]string, len(res.Workset.Members))
	for _, m := range res.Workset.Members {
		byRel[m.RelPath] = m.MemberID
	}
	var members []member
	var settle []Settlement
	for _, c := range cands {
		if id, ok := byRel[c.RelPath]; ok {
			members = append(members, member{copyID: c.CopyID, memberID: id})
			continue
		}
		settle = append(settle, Settlement{
			CopyID: c.CopyID, State: string(library.IntakePending), Step: first, ReasonCode: ReasonMemberUnavailable,
		})
	}
	return members, settle, nil
}

func upper(s string) string { return strings.ToUpper(s) }

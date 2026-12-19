package works

import "slices"

// EditionEvidence is the part of one accepted static list needed to interpret
// its subject's report. A problem rules out a direction even when slot selection
// has since discarded the conflicting row.
type EditionEvidence struct {
	Source        Source
	Language      string
	FirstRJ       WorkCode
	FirstLanguage string
	Problem       string
	// UnknownSlot blocks the legacy Japanese fallback even if no candidates survived.
	UnknownSlot bool
}

func projectEditions(target WorkCode, payload ImportEditions) EditionEvidence {
	rows := payload.Declarations
	if len(rows) == 0 {
		for _, item := range payload.Items {
			rows = append(rows, EditionDeclaration{ImportEditionItem: item})
		}
	}
	fact := EditionEvidence{Source: Source(payload.Source)}
	first, problem := editionOrder(rows, payload.EditionID)
	products, err := editionProducts(rows, first)
	if err != nil {
		fact.Problem, fact.UnknownSlot = err.Error(), true
		return fact
	}
	fact.Problem = problem
	var rootSlot string
	var languages []string
	for _, p := range products {
		id, item := p.id, p.item
		if p.problem != "" {
			fact.Problem = p.problem
		}
		if item.Language == "" || blocksJapaneseFallback(target, id, item.Language, item.DisplayOrder) {
			fact.UnknownSlot = true
		}
		if id != target && id != first || !p.selected(payload.Items) {
			continue
		}
		if id == target {
			fact.Language, languages = item.Language, p.codes
		}
		if id == first {
			rootSlot = item.Language
		}
	}
	if fact.Problem != "" {
		fact.UnknownSlot = true
	}
	// Backup lists can confirm the original's own slot, never another original.
	if fact.Source != SourceDLsite && (first != target || fact.Problem != "") {
		fact.Language = ""
		return fact
	}
	if fact.Language == "" || rootSlot == "" || fact.Problem != "" {
		return fact
	}
	if len(payload.Options) > 0 && !slices.Contains(payload.Options, fact.Language) {
		fact.Problem = "the product languages disagree with its edition slot"
		return fact
	}
	if first != target {
		if rootSlot == fact.Language || !IsTreeSlot(rootSlot) || !IsTreeSlot(fact.Language) {
			return fact
		}
		if isChineseSlot(fact.Language) && slices.Contains(payload.Options, TreeLanguageJapanese) &&
			!slices.Contains(languages, TreeLanguageJapanese) {
			fact.Problem = "the product includes Japanese but its edition is Chinese only"
			return fact
		}
	}
	fact.FirstRJ, fact.FirstLanguage, fact.UnknownSlot = first, rootSlot, false
	return fact
}

// Both products must survive per-language selection before they can establish a pair.
func (p *editionProduct) selected(items []ImportEditionItem) bool {
	return slices.ContainsFunc(items, func(item ImportEditionItem) bool {
		id, _ := ParseWorkCode(item.VersionRootRJ)
		return id == p.id && item.Language == p.item.Language && item.DisplayOrder == p.item.DisplayOrder
	})
}

func editionOrder(rows []EditionDeclaration, group *string) (WorkCode, string) {
	var first WorkCode
	order := map[WorkCode]int{}
	for _, row := range rows {
		id, valid := ParseWorkCode(row.VersionRootRJ)
		if !valid {
			if row.DisplayOrder == 1 {
				return "", "the first edition has no supported work number"
			}
			continue
		}
		if row.EditionID != nil {
			if group != nil && *group != *row.EditionID {
				return "", "the list mixes different edition groups"
			}
			group = row.EditionID
		}
		if n, seen := order[id]; seen && n != row.DisplayOrder {
			return "", "an edition has conflicting display orders"
		}
		order[id] = row.DisplayOrder
		if row.DisplayOrder == 1 {
			if first != "" && first != id {
				return "", "several editions claim first place"
			}
			first = id
		}
	}
	for _, n := range order {
		if n <= 0 {
			return "", ""
		}
	}
	return first, ""
}

// editionRefinements evaluates all proposals against the same reports. An
// original already named by another report cannot itself acquire an original.
func (ev Evidence) editionRefinements(claims map[WorkCode][]WorkCode) map[WorkCode]refinement {
	proposals := map[WorkCode]refinement{}
	originals := map[WorkCode][]WorkCode{}
	for id, report := range ev.Self {
		if report.OriginalRJ != nil {
			originals[*report.OriginalRJ] = append(originals[*report.OriginalRJ], id)
		}
		fact := ev.Editions[id]
		if report.Source != SourceDLsite || fact.Source != SourceDLsite || report.Role != RoleOriginal ||
			report.Language != nil || report.ParentRJ != nil || report.OriginalRJ != nil || len(ev.DeclaredChildren[id]) > 0 {
			continue
		}
		// resolveOne already diagnoses a conflicting incoming declaration.
		if len(claims[id]) != 0 {
			continue
		}
		if fact.Problem != "" {
			proposals[id] = refinement{problem: fact.Problem}
		} else if fact.FirstRJ != "" && fact.FirstRJ != id {
			proposals[id] = refinement{root: fact.FirstRJ}
			originals[fact.FirstRJ] = append(originals[fact.FirstRJ], id)
		}
	}
	for id, proposal := range proposals {
		root := proposal.root
		if root == "" {
			continue
		}
		proposal.blockers = slices.Clone(originals[id])
		if parent, known := ev.Self[root]; known {
			if parent.Role != RoleOriginal || parent.OriginalRJ != nil || parent.ParentRJ != nil ||
				proposals[root].root != "" {
				proposal.blockers = append(proposal.blockers, root)
			}
		} else {
			proposal.blockers = append(proposal.blockers, claims[root]...)
		}

		if len(proposal.blockers) != 0 {
			proposal.problem = "the proposed edition direction conflicts with another relation"
		}
		proposals[id] = proposal
	}
	return proposals
}

type refinement struct {
	root     WorkCode
	blockers []WorkCode
	problem  string
}

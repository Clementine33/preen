package works

import "slices"

// Slot languages are independent of the order in which editions were issued.
const (
	TreeLanguageJapanese = "JPN"
	langChineseHans      = "CHI_HANS"
	langChineseHant      = "CHI_HANT"
)

// Roles a node plays in the edition tree.
const (
	TreeRoleOriginal    = "original"
	TreeRoleEditionPage = "edition_page"
	TreeRoleTranslation = "translation"
)

// Presence is what the catalog knows about one work number: whether a works
// row exists and whether it is held, i.e. has at
// least one Copy in any Library right now.
type Presence struct {
	IsWork bool
	Held   bool
}

// TreeNode is one work number in the edition tree.
type TreeNode struct {
	Presence

	RJ        WorkCode
	Role      string
	Language  *string
	Relation  ResolvedRelation
	SourceURL *string
}

// EditionSlot is one language line of the edition tree. Held is true when the
// root or any translation under an edition page is held.
type EditionSlot struct {
	Language     string
	Label        *string
	Held         bool
	Root         TreeNode
	Translations []TreeNode
}

// BuildEditionTree resolves the work's language editions into at most three
// slots (JPN, CHI_HANS, CHI_HANT) from the union of its stored edition list,
// its resolved relation and the known children of each edition page
// (children: page -> resolved children). It returns nil when the
// tree holds no node besides the work itself.
func BuildEditionTree(
	self WorkCode,
	editions []LanguageEdition,
	relation ResolvedRelation,
	children map[WorkCode][]WorkCode,
	presence map[WorkCode]Presence,
) []EditionSlot {
	original, language := originalSlot(self, editions, relation)
	pages := map[string]WorkCode{}
	used := map[WorkCode]bool{}
	add := func(slot string, id WorkCode) {
		if IsTreeSlot(slot) && id != "" && pages[slot] == "" && !used[id] {
			pages[slot], used[id] = id, true
		}
	}
	if original == self && language == "" {
		// Conflicting numbers remain diagnostic nodes until the slots are known.
		return nil
	}
	add(language, original)
	var parent WorkCode
	if relation.Role != nil && *relation.Role == RoleChild && relation.ParentID != nil {
		parent = *relation.ParentID
	}
	if relation.Role != nil && relation.Language != nil {
		switch {
		case *relation.Role == RoleParent:
			add(*relation.Language, self)
		case parent != original:
			add(*relation.Language, parent)
		}
	}
	labels := map[WorkCode]*string{}
	for _, e := range editions {
		// Only a resolved role has already placed the work itself.
		if e.VersionRootRJ != original && (e.VersionRootRJ != self || relation.Role == nil) &&
			(isChineseSlot(e.Language) || isChineseSlot(language)) {
			add(e.Language, e.VersionRootRJ)
		}
		if pages[e.Language] == e.VersionRootRJ {
			labels[e.VersionRootRJ] = e.Label
		}
	}

	node := func(rj WorkCode, role string) TreeNode {
		return TreeNode{RJ: rj, Role: role, Presence: presence[rj]}
	}
	var slots []EditionSlot
	for _, slotLanguage := range []string{TreeLanguageJapanese, langChineseHans, langChineseHant} {
		root := pages[slotLanguage]
		if root == "" {
			continue
		}
		// The original's slot lists only the work itself, when it translates the
		// original directly, and that translation does not make the slot held.
		role, kids := TreeRoleOriginal, []WorkCode(nil)
		if root != original {
			role, kids = TreeRoleEditionPage, slices.Clone(children[root])
		}
		if root == parent {
			kids = append(kids, self)
		}
		slices.Sort(kids)
		kids = slices.Compact(kids)
		slot := EditionSlot{Language: slotLanguage, Label: labels[root], Root: node(root, role)}
		slot.Held = slot.Root.Held
		for _, kid := range kids {
			if used[kid] {
				continue
			}
			child := node(kid, TreeRoleTranslation)
			slot.Translations = append(slot.Translations, child)
			slot.Held = slot.Held || child.Held && root != original
		}
		slots = append(slots, slot)
	}

	if onlySelf(slots, self) {
		return nil
	}
	return slots
}

func originalSlot(self WorkCode, editions []LanguageEdition, relation ResolvedRelation) (WorkCode, string) {
	if relation.Role != nil && *relation.Role == RoleOriginal {
		if relation.EditionLanguage != nil {
			return self, *relation.EditionLanguage
		}
		if relation.UnknownSlot {
			return self, ""
		}
		for _, e := range editions {
			if blocksJapaneseFallback(self, e.VersionRootRJ, e.Language, e.DisplayOrder) {
				return self, ""
			}
		}
		// Legacy lists name only the separate Chinese pages.
		return self, TreeLanguageJapanese
	}
	if relation.OriginalID == nil {
		return "", ""
	}
	id := *relation.OriginalID
	for _, e := range editions {
		if e.VersionRootRJ == id && IsTreeSlot(e.Language) {
			return id, e.Language
		}
	}
	if relation.UnknownSlot || relation.Language != nil && *relation.Language == TreeLanguageJapanese {
		return id, ""
	}
	return id, TreeLanguageJapanese
}

// Legacy lists contain only separate Chinese pages or an unordered Japanese self.
func blocksJapaneseFallback(self, id WorkCode, language string, order int) bool {
	if self == id {
		return language != TreeLanguageJapanese || order != 0
	}
	return language == TreeLanguageJapanese
}

// IsTreeSlot reports whether the language has a slot in the edition tree.
func IsTreeSlot(language string) bool {
	return language == TreeLanguageJapanese || isChineseSlot(language)
}

// IsChinesePage reports whether a source listing check applies to this slot.
func (s EditionSlot) IsChinesePage() bool {
	return s.Root.Role == TreeRoleEditionPage && isChineseSlot(s.Language)
}

// DropUnlistedPages removes the Chinese slots whose root the source is known to
// have no page for. A slot stays when it is held, or when its root is the work
// itself or the work's resolved parent. The slots carry their final Held flags.
// It returns nil when only the work itself remains.
func DropUnlistedPages(
	slots []EditionSlot,
	self WorkCode,
	parent *WorkCode,
	editions []LanguageEdition,
) []EditionSlot {
	unlisted := map[WorkCode]bool{}
	for _, e := range editions {
		if e.Listed != nil && !*e.Listed {
			unlisted[e.VersionRootRJ] = true
		}
	}
	slots = slices.DeleteFunc(slots, func(slot EditionSlot) bool {
		root := slot.Root.RJ
		return slot.IsChinesePage() && unlisted[root] && !slot.Held &&
			root != self && (parent == nil || root != *parent)
	})
	if onlySelf(slots, self) {
		return nil
	}
	return slots
}

// onlySelf reports whether the slots hold no node besides the work itself.
func onlySelf(slots []EditionSlot, self WorkCode) bool {
	nodes := 0
	for _, slot := range slots {
		nodes += 1 + len(slot.Translations)
	}
	return nodes == 0 || (nodes == 1 && slots[0].Root.RJ == self)
}

func isChineseSlot(language string) bool {
	return language == langChineseHans || language == langChineseHant
}

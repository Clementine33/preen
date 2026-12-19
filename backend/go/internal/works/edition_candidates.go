package works

import (
	"errors"
	"slices"
	"strings"
)

// EditionDeclaration is one source row before either product or slot selection.
// Language may contain several comma-separated codes.
type EditionDeclaration struct {
	ImportEditionItem

	EditionID *string
}

type editionProduct struct {
	id          WorkCode
	item        ImportEditionItem
	codes       []string
	labels      map[string]*string
	splitLabels bool
	problem     string
}

// EditionCandidates assigns at most one slot to each product before the
// scraper looks up competing products in the same slot.
func EditionCandidates(rows []EditionDeclaration) ([]ImportEditionItem, error) {
	first, _ := editionOrder(rows, nil)
	products, err := editionProducts(rows, first)
	if err != nil {
		return nil, err
	}
	// Keep declarations even when indistinguishable products have no slots.
	items := []ImportEditionItem{}
	for _, p := range products {
		if p.item.Language != "" {
			items = append(items, p.item)
		}
	}
	return items, nil
}

func editionProducts(rows []EditionDeclaration, first WorkCode) ([]editionProduct, error) {
	products := []editionProduct{}
	at := map[WorkCode]int{}
	for _, row := range rows {
		id, ok := ParseWorkCode(row.VersionRootRJ)
		if !ok {
			// Retired stores' numbers still occur in DLsite edition lists.
			continue
		}
		if row.DisplayOrder < 0 {
			return nil, errors.New("language_editions contains an invalid declaration")
		}
		i, seen := at[id]
		if !seen {
			i = len(products)
			at[id] = i
			products = append(products, editionProduct{id: id, item: row.ImportEditionItem})
		}
		if err := products[i].add(row); err != nil {
			return nil, err
		}
	}
	if len(rows) != 0 && len(products) == 0 {
		return nil, errors.New("language_editions lists no work number")
	}
	japaneseFirst := false
	if i, ok := at[first]; ok {
		p := &products[i]
		japaneseFirst = p.problem == "" && len(p.codes) == 1 && p.codes[0] == TreeLanguageJapanese
	}
	for i := range products {
		p := &products[i]
		p.item.Language = p.slot(products, japaneseFirst)
		if p.splitLabels {
			p.item.Label = p.labels[p.item.Language]
			if editionLabel(p.item.Label) != p.item.Language {
				p.item.Label = nil
			}
		}
	}
	return products, nil
}

// Per-language labels on split rows describe the product's supported languages.
// Only a single unambiguous label can select the slot directly.
func (p *editionProduct) add(row EditionDeclaration) error {
	label := editionLabel(row.Label)
	if label != "" && p.labels == nil {
		p.labels = map[string]*string{}
	}
	hasLabel := false
	for code := range strings.SplitSeq(row.Language, ",") {
		code = strings.TrimSpace(code)
		if code == "" {
			return errors.New("language_editions contains an empty language")
		}
		if !slices.Contains(p.codes, code) {
			p.codes = append(p.codes, code)
		}
		if label != "" {
			if previous := editionLabel(p.labels[code]); previous != "" && previous != label {
				p.problem = "an edition has conflicting language labels"
			}
			p.labels[code] = row.Label
			hasLabel = hasLabel || code == label
		}
	}
	if label != "" && !hasLabel {
		p.problem = "an edition label contradicts its languages"
	}
	previous := editionLabel(p.item.Label)
	if p.item.Label == nil || previous == "" && label != "" {
		p.item.Label = row.Label
	} else if label != "" && previous != label {
		p.splitLabels = true
	}
	return nil
}

func editionLabel(label *string) string {
	if label != nil {
		switch *label {
		case "日本語", "日语", "日語":
			return TreeLanguageJapanese
		case "简体中文", "簡體中文", "簡体中文", "中国語(簡体字)":
			return langChineseHans
		case "繁体中文", "繁體中文", "中国語(繁体字)":
			return langChineseHant
		}
	}
	return ""
}

func (p *editionProduct) slot(products []editionProduct, japaneseFirst bool) string {
	if label := editionLabel(p.item.Label); !p.splitLabels && slices.Contains(p.codes, label) {
		return label
	}
	japanese := slices.Contains(p.codes, TreeLanguageJapanese)
	chinese := slices.ContainsFunc(p.codes, isChineseSlot)
	if japanese && chinese {
		// A Japanese-only first page leaves the later bilingual page its Chinese slot.
		if japaneseFirst && p.item.DisplayOrder > 1 && p.problem == "" {
			return *PreferredLanguage(p.codes)
		}
		// A subtitled first product leaves the Chinese slots for separate
		// later editions. Two unlabeled Japanese candidates are inconclusive.
		for _, other := range products {
			if other.id == p.id {
				continue
			}
			if p.item.DisplayOrder != 1 || other.item.DisplayOrder <= 1 ||
				slices.Contains(other.codes, TreeLanguageJapanese) {
				return ""
			}
		}
		return TreeLanguageJapanese
	}
	if code := PreferredLanguage(p.codes); code != nil {
		return *code
	}
	return p.codes[0]
}

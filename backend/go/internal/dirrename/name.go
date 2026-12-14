package dirrename

import (
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Clementine33/preen/backend/internal/librarypath"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/workset"
)

func planName(
	common Common, m *workset.WorksetMember, work Work,
	entries Directory, occupants map[string][]string, root string,
) Outcome {
	template := common.Template
	o := Outcome{
		MemberID:   m.MemberID,
		SourceName: filepath.Base(filepath.FromSlash(m.FolderPath)),
		WorkCode:   work.Code,
		Action:     "blocked",
	}
	disk := o.SourceName
	entry, exists := entries[disk]
	if !exists {
		o.ReasonCode = "SOURCE_MISSING"
		return o
	}
	if !entry.Directory || entry.Symlink {
		o.ReasonCode = "SOURCE_NOT_DIRECTORY"
		return o
	}
	if work.Code == "" {
		o.ReasonCode = "WORK_UNBOUND"
		return o
	}
	fields, _ := tokens(template)
	replacements := []string{}
	for _, key := range fields {
		value := work.field(key, common)
		if key == "title" {
			value = stripTitle(value, common)
		}
		if strings.TrimSpace(value) == "" {
			o.ReasonCode = "METADATA_MISSING"
			return o
		}
		replacements = append(replacements, "{"+key+"}", value)
	}
	o.RawName = strings.NewReplacer(replacements...).Replace(template)
	o.TargetName = strings.TrimRight(strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, o.RawName)), " .")
	if !librarypath.NameFits(root, o.TargetName) {
		o.ReasonCode = "NAME_TOO_LONG"
		return o
	}
	if librarypath.IsReservedName(o.TargetName) {
		o.ReasonCode = "NAME_RESERVED"
		return o
	}
	codes := works.CodesInDirName(o.TargetName)
	if codes.Kind != works.DirCodeSingle || string(codes.Code) != work.Code {
		o.ReasonCode = "WORK_CODE_AMBIGUOUS"
		return o
	}
	if o.TargetName == disk {
		o.Action = "noop"
		return o
	}
	names := occupants[librarypath.RootPathKey(filepath.ToSlash(filepath.Join(root, o.TargetName)))]
	if len(names) > 0 {
		o.ReasonCode = "TARGET_EXISTS"
		if len(names) == 1 && names[0] == disk {
			o.ReasonCode = "CASE_ONLY_RENAME"
		}
		return o
	}
	o.Action = "rename"
	return o
}

func isVariationSelector(r rune) bool {
	return r == '\uFE0E' || r == '\uFE0F'
}

func stripVariationSelectors(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !isVariationSelector(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type runeSpan struct {
	r         rune
	start     int
	end       int
	endWithVS int
}

func buildRuneSpans(value string) []runeSpan {
	spans := make([]runeSpan, 0, len(value))
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		if isVariationSelector(r) {
			if len(spans) > 0 {
				spans[len(spans)-1].endWithVS = i + size
			}
		} else {
			spans = append(spans, runeSpan{r: r, start: i, end: i + size, endWithVS: i + size})
		}
		i += size
	}
	return spans
}

func matchRunesAt(spans []runeSpan, at int, target []rune) bool {
	if at+len(target) > len(spans) {
		return false
	}
	for i, want := range target {
		if spans[at+i].r != want {
			return false
		}
	}
	return true
}

func findRunes(spans []runeSpan, from int, target []rune) int {
	for i := from; i+len(target) <= len(spans); i++ {
		if matchRunesAt(spans, i, target) {
			return i
		}
	}
	return -1
}

func removeTitleFilter(value string, f TitleFilter) (string, bool) {
	startRunes := []rune(stripVariationSelectors(f.Start))
	endRunes := []rune(stripVariationSelectors(f.End))
	if len(startRunes) == 0 || len(endRunes) == 0 {
		return value, false
	}
	spans := buildRuneSpans(value)
	var out strings.Builder
	pos := 0
	lastCopied := 0
	matched := false
	for pos < len(spans) {
		sIdx := findRunes(spans, pos, startRunes)
		if sIdx < 0 {
			break
		}
		eIdx := findRunes(spans, sIdx+len(startRunes), endRunes)
		if eIdx < 0 {
			break
		}
		out.WriteString(value[lastCopied:spans[sIdx].start])
		lastCopied = spans[eIdx+len(endRunes)-1].endWithVS
		pos = eIdx + len(endRunes)
		matched = true
	}
	if !matched {
		return value, false
	}
	out.WriteString(value[lastCopied:])
	return out.String(), true
}

func stripTitle(value string, common Common) string {
	changed := false
	for _, f := range common.TitleFilters {
		next, matched := removeTitleFilter(value, f)
		if !matched {
			continue
		}
		if strings.TrimSpace(next) == "" {
			continue
		}
		value = next
		changed = true
	}
	if changed {
		return strings.Join(strings.Fields(value), " ")
	}
	return value
}

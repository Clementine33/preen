package dirrename

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Clementine33/preen/backend/internal/librarypath"
	"github.com/Clementine33/preen/backend/internal/works"
	"github.com/Clementine33/preen/backend/internal/workset"
)

var bracketedTitle = regexp.MustCompile(`(?s)【.*?】`)
var tildeTitle = regexp.MustCompile(`(?s)~.*?~|～.*?～`)
var bookTitle = regexp.MustCompile(`(?s)《.*?》`)

// followed finds the directory a hand rename left behind: the single directory
// in the same parent that carries the recorded folder's work code and is not
// another member's. None or several leave the member missing.
func followed(recorded string, entries Directory, taken map[string]bool) string {
	if _, exists := entries[recorded]; exists {
		return ""
	}
	want := works.CodesInDirName(recorded)
	if want.Kind != works.DirCodeSingle {
		return ""
	}
	found := ""
	for name, entry := range entries {
		if !entry.Directory || entry.Symlink || taken[name] {
			continue
		}
		if got := works.CodesInDirName(name); got.Kind == works.DirCodeSingle && got.Code == want.Code {
			if found != "" {
				return ""
			}
			found = name
		}
	}
	return found
}

func planName(
	common Common, m *workset.WorksetMember, work Work,
	entries Directory, occupants map[string][]string, root string, observed string,
) Outcome {
	template := common.Template
	o := Outcome{
		MemberID:     m.MemberID,
		SourceName:   filepath.Base(filepath.FromSlash(m.FolderPath)),
		WorkCode:     work.Code,
		Action:       "blocked",
		ObservedName: observed,
	}
	disk := o.SourceName
	if observed != "" {
		disk = observed
	}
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

func stripTitle(value string, common Common) string {
	if common.StripBracketedTitle {
		value = bracketedTitle.ReplaceAllString(value, "")
	}
	if common.StripTildeTitle {
		value = tildeTitle.ReplaceAllString(value, "")
	}
	if common.StripBookTitle {
		value = bookTitle.ReplaceAllString(value, "")
	}
	return value
}

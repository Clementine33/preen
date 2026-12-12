package librarypath

import "strings"

// IsReservedName reports a directory name no platform can hold: empty, a dot
// reference, or a Windows device name with or without an extension.
func IsReservedName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return true
	}
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" {
		return true
	}
	return len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' &&
		base[3] <= '9'
}

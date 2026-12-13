package autoscan

// WallNow lets tests simulate a wall clock that ran on during system suspend.
var WallNow = &wallNow

// Selected exposes the change-batch mapping to table tests.
func (sc Scope) Selected(root string, dirs []string) ([]string, error) {
	return sc.selected(root, dirs)
}

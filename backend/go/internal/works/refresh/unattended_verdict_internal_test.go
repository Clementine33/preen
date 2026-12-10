package refresh

import (
	"os"
	"regexp"
	"testing"
)

// TestPlanReasonsClassified fails when planning can emit a skip reason the
// verdict table does not name, so a new reason is classified on purpose.
func TestPlanReasonsClassified(t *testing.T) {
	src, err := os.ReadFile("plan.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?:ReasonCode\s*=|reasonAlreadyComplete\s*=)\s*"([A-Z_]+)"`)
	matches := re.FindAllStringSubmatch(string(src), -1)
	if len(matches) == 0 {
		t.Fatal("found no reason codes: the guard pattern is stale")
	}
	seen := map[string]bool{}
	for _, m := range matches {
		seen[m[1]] = true
		if _, ok := planSkipVerdicts[m[1]]; !ok {
			t.Errorf("skip reason %s has no unattended verdict", m[1])
		}
	}
	for code := range planSkipVerdicts {
		if !seen[code] {
			t.Errorf("verdict table names %s, which planning no longer emits", code)
		}
	}
}

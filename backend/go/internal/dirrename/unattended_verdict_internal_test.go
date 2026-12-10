package dirrename

import (
	"os"
	"regexp"
	"testing"
)

// TestPlanReasonsClassified fails when planning can emit a block reason the
// verdict table does not name, so a new reason is classified on purpose.
func TestPlanReasonsClassified(t *testing.T) {
	re := regexp.MustCompile(`ReasonCode\s*=\s*"([A-Z_]+)"`)
	seen := map[string]bool{}
	for _, file := range []string{"name.go", "plan.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]] = true
			if _, ok := planBlockVerdicts[m[1]]; !ok {
				t.Errorf("block reason %s has no unattended verdict", m[1])
			}
		}
	}
	for code := range planBlockVerdicts {
		if !seen[code] {
			t.Errorf("verdict table names %s, which planning no longer emits", code)
		}
	}
}

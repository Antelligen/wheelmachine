package api

import "testing"

// A name is found as it is written first; else the same name in another case or with spaces around it; and a name only the case
// tells apart, with none written so, is more than one.
func TestANameIsFoundAsWrittenFirstThenInAnyCase(t *testing.T) {
	pairs := func(p ...[2]string) func(yield func(id, name string) bool) error {
		return func(yield func(id, name string) bool) error {
			for _, x := range p {
				if !yield(x[0], x[1]) {
					return nil
				}
			}
			return nil
		}
	}
	if id, err := find("project", "  research ", pairs([2]string{"prj_1", "Research"})); err != nil || id != "prj_1" {
		t.Fatalf("in another case: %q %v", id, err)
	}
	if id, err := find("project", "research", pairs([2]string{"prj_2", "Research"}, [2]string{"prj_1", "research"})); err != nil || id != "prj_1" {
		t.Fatalf("as written, before another case: %q %v", id, err)
	}
	if _, err := find("project", "research", pairs([2]string{"prj_1", "Research"}, [2]string{"prj_2", "RESEARCH"})); err == nil {
		t.Fatal("two names only the case tells apart: one taken")
	}
	if _, err := find("project", "nowhere", pairs([2]string{"prj_1", "Research"})); err == nil {
		t.Fatal("a name nobody gave: one taken")
	}
}

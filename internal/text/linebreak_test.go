package text

import "testing"

func TestAnywherePunctuation(t *testing.T) {
	runes := []rune("ab(cd), ef")
	b := Breaks(runes, BreakOptions{Anywhere: true})
	for _, i := range []int{3, 6, 7} { // after "(", before ")" and ","
		if b[i] != BreakNone {
			t.Errorf("break allowed at %d", i)
		}
	}
	if b[4] != BreakEmergency {
		t.Error("no emergency break inside the word")
	}
}

func TestBreakAllIsEmergency(t *testing.T) {
	b := Breaks([]rune("ab cd"), BreakOptions{BreakAll: true})
	if b[1] != BreakEmergency || b[4] != BreakEmergency {
		t.Errorf("letters: %v", b)
	}
	if b[3] != BreakAllowed {
		t.Errorf("space: %v", b)
	}
}

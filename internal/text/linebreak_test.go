package text

import (
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
)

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

// Control characters other than tabs and line breaks are shown, as
// missing glyphs of the first font (like Pango).
func TestControlCharactersVisible(t *testing.T) {
	s := NewShaper(fonts.NewLibrary())
	sh := s.Shape("a\x01b\x7f", Spec{Families: []string{"serif"}, Weight: 400, Size: 16})
	for _, g := range sh.Glyphs {
		if r := sh.Runes[g.Start]; r < 0x20 || r == 0x7f {
			if g.ID != 0 || g.Advance <= 0 {
				t.Errorf("U+%04X: glyph %d, advance %v", r, g.ID, g.Advance)
			}
		}
	}
}

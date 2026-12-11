package text

import (
	"math"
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

// Space characters a font lacks keep the font of the preceding text and
// are drawn with its space glyph, with HarfBuzz's widths.
func TestFallbackSpaces(t *testing.T) {
	s := NewShaper(fonts.NewLibrary())
	spec := Spec{Families: []string{"serif"}, Weight: 400, Size: 20}
	sh := s.Shape("a b c", spec)
	if len(sh.Glyphs) != 5 {
		t.Fatalf("%d glyphs", len(sh.Glyphs))
	}
	if sh.Glyphs[1].Face != sh.Glyphs[0].Face {
		t.Error("em space changed font")
	}
	// The em space is 1em wide (in the font or by fallback), the en space
	// half of it.
	if a, b := sh.Glyphs[1].Advance, sh.Glyphs[3].Advance; math.Abs(a-20) > 0.5 || math.Abs(b-10) > 0.5 {
		t.Errorf("em space %v, en space %v", a, b)
	}
}

// No breaks before combining marks or after zero width joiners, between
// the two regional indicators of a flag or before emoji modifiers.
func TestBreaksJoinersAndEmoji(t *testing.T) {
	for _, s := range []string{"字\u0301", "じ\u200d字\u200d😂", "🇫🇷", "👍🏽"} {
		r := []rune(s)
		b := Breaks(r, BreakOptions{})
		for i := 1; i < len(r); i++ {
			if b[i] != BreakNone {
				t.Errorf("%q: break before rune %d", s, i)
			}
		}
	}
	r := []rune("🇫🇷🇩🇪")
	if b := Breaks(r, BreakOptions{}); b[2] != BreakAllowed {
		t.Errorf("no break between two flags: %v", b)
	}
}

// No breaks before inseparable characters or postfixes after ideographs.
func TestBreaksInseparableAndPostfix(t *testing.T) {
	for _, s := range []string{"文…", "文℃", "文％"} {
		r := []rune(s)
		if b := Breaks(r, BreakOptions{}); b[1] != BreakNone {
			t.Errorf("%q: break before rune 1", s)
		}
	}
}

// URLs can break after slashes (not before them, nor between a slash and
// a number).
func TestBreaksAfterSlash(t *testing.T) {
	s := []rune("a/b x/1 c//d")
	b := Breaks(s, BreakOptions{})
	for i, want := range map[int]Break{2: BreakAllowed, 6: BreakNone, 1: BreakNone, 10: BreakNone, 11: BreakAllowed} {
		if b[i] != want {
			t.Errorf("break before %q (%d) is %v, want %v", s[i], i, b[i], want)
		}
	}
}

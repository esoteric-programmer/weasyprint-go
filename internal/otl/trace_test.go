package otl

import (
	"os"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
)

// TestTrace shapes $OTL_TRACE_TEXT with $OTL_TRACE_FONT in script
// $OTL_TRACE_SCRIPT (a debugging aid, with OTL_TRACE=1).
func TestTrace(t *testing.T) {
	font, text, sc := os.Getenv("OTL_TRACE_FONT"), os.Getenv("OTL_TRACE_TEXT"), os.Getenv("OTL_TRACE_SCRIPT")
	if font == "" {
		t.Skip("OTL_TRACE_FONT not set")
	}
	data, err := os.ReadFile(font)
	if err != nil {
		t.Fatal(err)
	}
	f, err := fonts.Parse(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlan(f, Options{Scripts: ScriptTags(sc), Script: sc})
	out := p.Shape(Input{Runes: []rune(text), Size: f.UnitsPerEm / 1024})
	for _, g := range out {
		t.Logf("%d@%d", g.ID, g.Cluster)
	}
}

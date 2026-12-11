package otl

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
	"github.com/esoteric-programmer/weasyprint-go/internal/unorm"
)

// Feature is an OpenType feature setting.
type Feature struct {
	Tag   string
	Value int
}

// Arabic joining forms, given per rune in Input.Masks.
const (
	MaskIsol = 1 << iota
	MaskFina
	MaskMedi
	MaskInit
)

// Plan is the shaping plan of a font for a script, language, direction
// and feature settings.
type Plan struct {
	font            *fonts.Font
	gsub, gpos      *layoutTable
	gdef            *gdef
	hasGlyphClasses bool
	stages          [2][]stageMap
	features        []featureMap // sorted by tag
	globalMask      uint32
	kernTable       bool // apply the legacy kern table
	rtl             bool
	arabic          bool
	hebrew          bool
	hasGPOSMark     bool
	script          string    // ISO 15924 code
	chosenScript    [2]string // OpenType script tags found in GSUB and GPOS
	shaper          *shaperDef
	shaperData      any
	// ArabicFallback reports that the font has no GSUB joining forms:
	// the caller substitutes Unicode presentation forms.
	ArabicFallback bool
	// features found in the font's GSUB/GPOS for the script.
	found map[string]bool
	// VarDelta returns the delta of a variation store item for the
	// font's variation instance (nil for default instances).
	varDelta func(outer, inner int) float64
}

// Options select a plan.
type Options struct {
	Scripts  []string // OpenType script tags, in order of preference
	Script   string   // ISO 15924 script code ("Deva"), selecting the shaper
	Language string   // BCP 47 language tag
	RTL      bool
	Arabic   bool // use the Arabic shaper (joining forms)
	Features []Feature
	// VarCoords are the normalized coordinates of a variable font
	// instance (for feature variations), VarDelta gives its variation
	// store deltas (for GDEF/GPOS variation device tables).
	VarCoords []float64
	VarDelta  func(outer, inner int) float64
}

type planKey struct {
	font *fonts.Font
	key  string
}

var plans sync.Map

// NewPlan returns the (cached) plan for a font and options.
func NewPlan(f *fonts.Font, o Options) *Plan {
	var kb strings.Builder
	kb.WriteString(strings.Join(o.Scripts, ","))
	kb.WriteByte('|')
	kb.WriteString(o.Script)
	kb.WriteByte('|')
	kb.WriteString(o.Language)
	if o.RTL {
		kb.WriteString("|r")
	}
	if o.Arabic {
		kb.WriteString("|a")
	}
	for _, ft := range o.Features {
		kb.WriteString("|" + ft.Tag + "=" + strconv.Itoa(ft.Value))
	}
	kb.WriteString("|")
	for _, c := range o.VarCoords {
		kb.WriteString(strconv.FormatFloat(c, 'g', -1, 64) + ",")
	}
	k := planKey{f, kb.String()}
	if p, ok := plans.Load(k); ok {
		return p.(*Plan)
	}
	// Goroutines building the same plan at once keep the first one.
	p, _ := plans.LoadOrStore(k, buildPlan(f, o))
	return p.(*Plan)
}

func buildPlan(f *fonts.Font, o Options) (p *Plan) {
	if o.Arabic && o.Script == "" {
		o.Script = "Arab"
	}
	p = &Plan{font: f, rtl: o.RTL, arabic: o.Arabic, found: map[string]bool{}, varDelta: o.VarDelta,
		hebrew: len(o.Scripts) > 0 && o.Scripts[0] == "hebr", script: o.Script}
	defer func() {
		if recover() != nil {
			p = &Plan{font: f, rtl: o.RTL, arabic: o.Arabic, found: map[string]bool{}, kernTable: true,
				shaper: &defaultShaper, globalMask: globalBitMask}
		}
	}()
	p.gsub = newLayoutTable(f.Table("GSUB"), false)
	p.gpos = newLayoutTable(f.Table("GPOS"), true)
	p.gdef = newGDEF(f.Table("GDEF"))
	p.hasGlyphClasses = p.gdef != nil && p.gdef.classDef != 0
	langs := languageTags(o.Language)
	tables := [2]*layoutTable{p.gsub, p.gpos}
	var ls [2]int
	var subst [2]map[int]int
	for ti, t := range tables {
		if t == nil {
			continue
		}
		ls[ti], p.chosenScript[ti] = t.selectLangSys(o.Scripts, langs)
		subst[ti] = t.featureVariations(t.matchFeatureVariations(o.VarCoords))
	}
	p.shaper = categorize(p, o)

	// Features (hb_ot_shape_collect_features).
	b := &mapBuilder{}
	b.enableFeature("rvrn", fNone)
	b.addGSUBPause(nil)
	if o.RTL {
		b.enableFeature("rtla", fNone)
		b.addFeature("rtlm", fNone, 1)
	} else {
		b.enableFeature("ltra", fNone)
		b.enableFeature("ltrm", fNone)
	}
	b.addFeature("frac", fNone, 1)
	b.addFeature("numr", fNone, 1)
	b.addFeature("dnom", fNone, 1)
	b.addFeature("rand", fRandom|fGlobal, mapMaxValue)
	if p.shaper.collectFeatures != nil {
		p.shaper.collectFeatures(b, p)
	}
	for _, ft := range []struct {
		tag   string
		flags featureFlags
	}{{"abvm", fGlobal}, {"blwm", fGlobal}, {"ccmp", fGlobal}, {"locl", fGlobal},
		{"mark", fGlobalManualJoiners}, {"mkmk", fGlobalManualJoiners}, {"rlig", fGlobal},
		{"calt", fGlobal}, {"clig", fGlobal}, {"curs", fGlobal}, {"dist", fGlobal},
		{"kern", fGlobalHasFallback}, {"liga", fGlobal}, {"rclt", fGlobal}} {
		b.addFeature(ft.tag, ft.flags, 1)
	}
	kernOn := true
	for _, uf := range o.Features {
		b.addFeature(uf.Tag, fGlobal, uf.Value)
		if uf.Tag == "kern" {
			kernOn = uf.Value != 0
		}
	}
	if p.shaper.overrideFeatures != nil {
		p.shaper.overrideFeatures(b, p)
	}
	b.compile(p, tables, ls, subst)
	if p.shaper.dataCreate != nil {
		p.shaperData = p.shaper.dataCreate(p)
	}

	gposKern := false
	if p.gpos != nil && ls[1] != 0 {
		gposKern = p.gpos.hasFeature(ls[1], "kern")
		p.hasGPOSMark = p.gpos.hasFeature(ls[1], "mark")
	}
	p.kernTable = kernOn && !gposKern && len(f.Table("kern")) > 0
	if o.Arabic {
		p.ArabicFallback = !p.found["init"] && !p.found["medi"] && !p.found["fina"] && !p.found["isol"]
	}
	return p
}

// HasFeature reports whether the font has a GSUB or GPOS feature for the
// plan's script and language.
func (p *Plan) HasFeature(tag string) bool { return p.found[tag] }

// languageTags returns the OpenType language system tags of a BCP 47
// language tag.
func languageTags(lang string) []string {
	if lang == "" {
		return nil
	}
	l := strings.ToLower(lang)
	if i := strings.IndexAny(l, "-_"); i >= 0 {
		l = l[:i]
	}
	s, ok := langTags[l]
	if !ok {
		if len(l) == 3 {
			return []string{strings.ToUpper(l) + " "}
		}
		return nil
	}
	var out []string
	for i := 0; i+4 <= len(s); i += 4 {
		out = append(out, s[i:i+4])
	}
	return out
}

// shaper is the state of one shaping call.
type shaper struct {
	*Plan
	buf            []Glyph
	k              float64 // Pango units per font unit
	size           float64
	nextLigID      uint8
	depth          int
	brokenSyllable bool      // a broken syllable was found
	passLen        int       // buffer length when the current lookup pass started
	ref            lookupRef // the lookup being applied
}

// passDelta is the change of the buffer length during the current lookup
// pass (HarfBuzz's out_len - idx).
func (s *shaper) passDelta() int { return len(s.buf) - s.passLen }

func (s *shaper) scale(v int) int32 {
	return int32(math.Round(float64(v) * s.k))
}

func isDefaultIgnorable(r rune) bool {
	switch {
	case r == 0x00ad, r == 0x034f, r == 0x061c, r == 0x115f, r == 0x1160,
		r == 0x17b4, r == 0x17b5, r >= 0x180b && r <= 0x180f,
		r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e,
		r >= 0x2060 && r <= 0x206f, r == 0x3164, r >= 0xfe00 && r <= 0xfe0f,
		r == 0xfeff, r == 0xffa0, r >= 0xfff0 && r <= 0xfff8,
		r >= 0x1bca0 && r <= 0x1bca3, r >= 0x1d173 && r <= 0x1d17a, r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return false
}

// Input is a run of text to shape.
type Input struct {
	Runes []rune
	// Offset is added to the clusters (the index of Runes[0] in the
	// whole text).
	Offset int
	// Size is the font size in px.
	Size float64
	// Masks are per-rune feature masks (Arabic joining forms), or nil.
	Masks []uint32
	// Glyphs, if not nil, overrides the nominal glyph of runes (non-zero
	// entries), e.g. for presentation forms.
	Glyphs []uint16
}

// Shape shapes a run. The glyphs are returned in logical order.
func (p *Plan) Shape(in Input) (out []Glyph) {
	f := p.font
	s := &shaper{Plan: p, size: in.Size, k: in.Size * 1024 / f.UnitsPerEm}
	s.buf = make([]Glyph, 0, len(in.Runes))
	var formMasks [4]uint32
	if in.Masks != nil {
		formMasks = [4]uint32{p.mask1("isol"), p.mask1("fina") | p.mask1("fin2") | p.mask1("fin3"),
			p.mask1("medi") | p.mask1("med2"), p.mask1("init")}
	}
	continued := false
	for i, r := range in.Runes {
		g := Glyph{cp: r, Cluster: in.Offset + i, mask: p.globalMask}
		if in.Masks != nil {
			for k, fm := range formMasks {
				if in.Masks[i]&(1<<k) != 0 {
					g.mask |= fm
				}
			}
		}
		s.setUnicodeProps(&g)
		if in.Glyphs != nil && in.Glyphs[i] != 0 {
			g.ID = in.Glyphs[i]
		} else {
			g.ID = s.nominal(r)
		}
		// Grapheme clusters (HarfBuzz's monotone graphemes level).
		cont := g.unicodeMark || g.zwj || (r >= 0x1f3fb && r <= 0x1f3ff) ||
			(r >= 0xff9e && r <= 0xff9f) || (r >= 0xe0020 && r <= 0xe007f)
		if i > 0 && isRegionalIndicator(r) && isRegionalIndicator(in.Runes[i-1]) && !continued {
			cont = true
		}
		if i > 0 && in.Runes[i-1] == 0x200d && isPictographic(r) {
			cont = true
		}
		continued = cont && i > 0
		if continued {
			g.Cluster = s.buf[len(s.buf)-1].Cluster
		}
		s.buf = append(s.buf, g)
	}
	defer func() {
		if e := recover(); e != nil {
			if e != errBounds {
				panic(e)
			}
			// Broken tables: nominal glyphs with default advances.
			out = s.fallbackOutput(in)
		}
	}()
	sh := p.shaper
	if sh.preprocessText != nil {
		sh.preprocessText(s)
	}
	if in.Glyphs == nil {
		s.normalize()
	}
	s.fractions()
	if sh.setupMasks != nil {
		sh.setupMasks(s)
	}
	for i := range s.buf {
		s.setProps(&s.buf[i], 0)
		if !s.hasGlyphClasses {
			g := &s.buf[i]
			if g.nonSpacing && !g.ignorable {
				g.props = propMark
			} else {
				g.props = propBase
			}
		}
	}
	// Substitutions.
	s.applyStages(0)
	if sh.postprocessGSUB != nil {
		sh.postprocessGSUB(s)
	}
	// Positions.
	for i := range s.buf {
		g := &s.buf[i]
		if g.ignorable && !g.substituted {
			continue
		}
		g.XAdvance = s.scale(int(f.Advance(g.ID)))
		if w, ok := s.fallbackSpace(g.cp); ok {
			g.XAdvance = s.scale(w)
		}
	}
	hasGPOS := p.gpos != nil && len(p.gpos.lookups) > 0
	adjust := !hasGPOS && !p.kernTable && !s.rtl
	zeroMarks := func() {
		for i := range s.buf {
			g := &s.buf[i]
			if g.props&propMark != 0 {
				if adjust {
					g.XOffset -= g.XAdvance
					g.YOffset -= g.YAdvance
				}
				g.XAdvance, g.YAdvance = 0, 0
			}
		}
	}
	if sh.zeroMarks == zeroMarksEarly {
		zeroMarks()
	}
	if hasGPOS {
		s.applyStages(1)
	}
	if p.kernTable {
		s.applyKernTable()
	}
	if sh.zeroMarks == zeroMarksLate {
		zeroMarks()
	}
	s.propagateAttachments()
	for i := range s.buf {
		if g := &s.buf[i]; g.ignorable && !g.substituted {
			g.XAdvance, g.YAdvance, g.XOffset, g.YOffset = 0, 0, 0, 0
			g.ID = 0
		}
	}
	if !hasGPOS && !p.kernTable && sh.fallbackPosition {
		for i := range s.buf {
			if g := &s.buf[i]; g.nonSpacing {
				g.ccc = recategorize(g.cp, g.ccc)
			}
		}
		s.fallbackMarkPositions()
	}
	return s.buf
}

// applyStages applies the lookups of GSUB (table 0) or GPOS (1), stage by
// stage, with the pauses between them.
func (s *shaper) applyStages(ti int) {
	t := s.gsub
	if ti == 1 {
		t = s.gpos
	}
	for _, st := range s.stages[ti] {
		if t != nil {
			for _, lr := range st.lookups {
				before := ""
				if traceShaping {
					before = s.traceString()
				}
				s.applyLookupAll(t, lr)
				if traceShaping {
					if after := s.traceString(); after != before {
						fmt.Fprintf(os.Stderr, "lookup %d table %d | %s\n", lr.index, ti, after)
					}
				}
			}
		}
		if st.pause != nil {
			st.pause(s)
			if traceShaping {
				fmt.Fprintf(os.Stderr, "pause | %s\n", s.traceString())
			}
		}
	}
}

func (s *shaper) fallbackOutput(in Input) []Glyph {
	out := make([]Glyph, len(in.Runes))
	for i, r := range in.Runes {
		g := Glyph{cp: r, Cluster: in.Offset + i}
		s.setUnicodeProps(&g)
		g.ID = s.nominal(r)
		if !g.ignorable {
			g.XAdvance = s.scale(int(s.font.Advance(g.ID)))
		}
		out[i] = g
	}
	return out
}

func (s *shaper) setUnicodeProps(g *Glyph) {
	r := g.cp
	g.ignorable = isDefaultIgnorable(r) || r == '\n' || r == '\r' // Pango shows line breaks as empty glyphs
	g.zwnj = r == 0x200c
	g.zwj = r == 0x200d
	g.letterOrMark = letterOrMark(r)
	g.hidden = g.ignorable && (r == 0x034f || (r >= 0x180b && r <= 0x180d) || r == 0x180f || (r >= 0xe0020 && r <= 0xe007f))
	if r >= 0x300 {
		g.nonSpacing = unicode.Is(unicode.Mn, r)
		g.unicodeMark = g.nonSpacing || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r)
		g.ccc = modifiedCCC(r, unorm.CombiningClass(r))
	} else {
		g.nonSpacing, g.unicodeMark, g.ccc = false, false, 0
	}
}

// fallbackSpace returns the advance (in font units) of a space character
// the font lacks, drawn with its space glyph (HarfBuzz's
// _hb_ot_shape_fallback_spaces).
func (s *shaper) fallbackSpace(r rune) (int, bool) {
	f := s.font
	if r < 0x2000 && r != 0x00a0 || f.GlyphIndex(r) != 0 {
		return 0, false
	}
	upem := f.UnitsPerEm
	em := func(n float64) (int, bool) { return int(math.Round(upem / n)), true }
	switch r {
	case 0x2001, 0x2003, 0x3000:
		return em(1)
	case 0x2000, 0x2002:
		return em(2)
	case 0x2004:
		return em(3)
	case 0x2005:
		return em(4)
	case 0x2009:
		return em(5)
	case 0x2006:
		return em(6)
	case 0x200a:
		return em(16)
	case 0x205f:
		return int(math.Round(upem * 4 / 18)), true
	case 0x2007:
		for d := '0'; d <= '9'; d++ {
			if g := f.GlyphIndex(d); g != 0 {
				return int(f.Advance(g)), true
			}
		}
	case 0x2008:
		for _, c := range []rune{'.', ','} {
			if g := f.GlyphIndex(c); g != 0 {
				return int(f.Advance(g)), true
			}
		}
	case 0x202f:
		if g := f.GlyphIndex(' '); g != 0 {
			return int(f.Advance(g)) / 2, true
		}
	}
	return 0, false
}

// nominal returns the glyph of a character, with the replacements
// Pango and HarfBuzz make for spaces and controls.
func (s *shaper) nominal(r rune) uint16 {
	f := s.font
	switch {
	case r == '\n' || r == '\r':
		return 0
	case isDefaultIgnorable(r):
		// Kept for the substitutions (joiners can be in lookups);
		// hidden after shaping.
		return f.GlyphIndex(r)
	case r == '\t':
		return f.GlyphIndex(' ')
	}
	g := f.GlyphIndex(r)
	if g == 0 && unicode.Is(unicode.Zs, r) {
		g = f.GlyphIndex(' ')
	}
	if g == 0 && r == 0x2011 {
		g = f.GlyphIndex(0x2010)
	}
	return g
}

// normalize decomposes characters missing from the font, reorders marks
// and composes characters the font has (HarfBuzz's "composed diacritics"
// normalization): characters followed by marks are fully decomposed
// before recomposition, others only when the font lacks them.
func (s *shaper) normalize() {
	f := s.font
	in := s.buf
	n := len(in)
	out := make([]Glyph, 0, n)
	emit := func(g Glyph, shortest bool) {
		if g.ignorable || g.cp < 0x80 {
			out = append(out, g)
			return
		}
		if shortest && g.ID != 0 {
			out = append(out, g)
			return
		}
		if parts := s.decompose(g.cp, shortest); parts != nil {
			for _, r := range parts {
				ng := g
				ng.cp = r
				s.setUnicodeProps(&ng)
				ng.ID = f.GlyphIndex(r)
				out = append(out, ng)
			}
			return
		}
		out = append(out, g)
	}
	shortCircuit := s.shaper.norm != normComposedDiacriticsNoShortCircuit
	allSimple := true
	for i := 0; i < n; {
		end := i + 1
		for end < n && !in[end].unicodeMark {
			end++
		}
		if end < n {
			end-- // the base of the following marks
		}
		for ; i < end; i++ {
			emit(in[i], shortCircuit)
		}
		if i >= n {
			break
		}
		allSimple = false
		end = i + 1
		for end < n && in[end].unicodeMark {
			end++
		}
		for ; i < end; i++ {
			emit(in[i], s.shaper.norm == normNone)
		}
	}
	if allSimple {
		s.buf = out
		return
	}
	// Reorder marks by combining class.
	for i := 0; i < len(out); i++ {
		if out[i].ccc == 0 {
			continue
		}
		j := i
		for j < len(out) && out[j].ccc != 0 {
			j++
		}
		if j-i > 1 && j-i <= 32 {
			seg := out[i:j]
			sort.SliceStable(seg, func(a, b int) bool { return seg[a].ccc < seg[b].ccc })
		}
		i = j
	}
	// A CGJ that does not block reordering is skippable.
	for i := 1; i+1 < len(out); i++ {
		if out[i].cp == 0x034f && (out[i+1].ccc == 0 || out[i-1].ccc <= out[i+1].ccc) {
			out[i].hidden = false
		}
	}
	if s.shaper.norm == normNone {
		s.buf = out
		return
	}
	// Recompose.
	res := out[:0:0]
	starter := 0
	for k, g := range out {
		if k > 0 && g.unicodeMark && (starter == len(res)-1 || res[len(res)-1].ccc < g.ccc) {
			if c, ok := s.compose(res[starter].cp, g.cp); ok {
				if id := f.GlyphIndex(c); id != 0 {
					st := &res[starter]
					cl := st.Cluster
					st.cp = c
					st.ID = id
					s.setUnicodeProps(st)
					st.Cluster = min(cl, g.Cluster)
					continue
				}
			}
		}
		res = append(res, g)
		if g.ccc == 0 {
			starter = len(res) - 1
		}
	}
	s.buf = res
}

// decompose returns the canonical decomposition of r into characters the
// font has: the shortest one, or the longest one (HarfBuzz's decompose).
func (s *shaper) decompose(r rune, shortest bool) []rune {
	var a, b rune
	var ok bool
	if s.shaper.decompose != nil {
		a, b, ok = s.shaper.decompose(s, r)
	} else {
		a, b, ok = unorm.Decompose(r)
	}
	if !ok {
		return nil
	}
	f := s.font
	if b != 0 && f.GlyphIndex(b) == 0 {
		return nil
	}
	hasA := f.GlyphIndex(a) != 0
	pair := func(head []rune) []rune {
		if b != 0 {
			return append(head, b)
		}
		return head
	}
	if shortest && hasA {
		return pair([]rune{a})
	}
	if parts := s.decompose(a, shortest); parts != nil {
		return pair(parts)
	}
	if hasA {
		return pair([]rune{a})
	}
	return nil
}

// applyKernTable applies the legacy kern table: the kerning of a pair is
// split between the two glyphs, as HarfBuzz does.
func (s *shaper) applyKernTable() {
	m := &matcher{s: s, flag: 8, mask: ^uint32(0), ignoreZWNJ: true, ignoreZWJ: true}
	for i := 0; i < len(s.buf); i++ {
		j := m.next(i)
		if j < 0 {
			break
		}
		if s.buf[i].ignorable || s.buf[i].props&propMark != 0 {
			continue
		}
		k := s.font.KernTable(s.buf[i].ID, s.buf[j].ID)
		if k == 0 {
			continue
		}
		kern := s.scale(int(k))
		k1 := kern >> 1
		k2 := kern - k1
		s.buf[i].XAdvance += k1
		s.buf[j].XAdvance += k2
		s.buf[j].XOffset += k2
	}
}

// Combining classes used by fallback mark positioning.
const (
	cccAttachedBelowLeft  = 200
	cccAttachedBelow      = 202
	cccAttachedAbove      = 214
	cccAttachedAboveRight = 216
	cccBelowLeft          = 218
	cccBelow              = 220
	cccBelowRight         = 222
	cccAboveLeft          = 228
	cccAbove              = 230
	cccAboveRight         = 232
	cccDoubleBelow        = 233
	cccDoubleAbove        = 234
)

type extents struct {
	xBearing, yBearing, width, height int32
}

func (s *shaper) extents(id uint16) (extents, bool) {
	x0, y0, x1, y1, ok := s.font.GlyphExtents(id)
	if !ok {
		return extents{}, false
	}
	return extents{s.scale(x0), s.scale(y1), s.scale(x1 - x0), s.scale(y0 - y1)}, true
}

// fallbackMarkPositions positions marks around their bases with glyph
// extents, for fonts without GPOS (HarfBuzz's fallback positioning).
func (s *shaper) fallbackMarkPositions() {
	start := 0
	for i := 1; i < len(s.buf); i++ {
		if !s.buf[i].unicodeMark {
			s.positionCluster(start, i)
			start = i
		}
	}
	s.positionCluster(start, len(s.buf))
}

func (s *shaper) positionCluster(start, end int) {
	if end-start < 2 {
		return
	}
	for i := start; i < end; i++ {
		if !s.buf[i].unicodeMark {
			j := i + 1
			for j < end && s.buf[j].unicodeMark {
				j++
			}
			s.positionAroundBase(i, j)
			i = j - 1
		}
	}
}

func (s *shaper) positionAroundBase(base, end int) {
	b := &s.buf[base]
	be, ok := s.extents(b.ID)
	if !ok {
		for i := base + 1; i < end; i++ {
			if s.buf[i].ccc != 0 {
				s.buf[i].XAdvance, s.buf[i].YAdvance = 0, 0
			}
		}
		return
	}
	be.yBearing += b.YOffset
	be.xBearing = 0
	be.width = s.scale(int(s.font.Advance(b.ID)))
	ligID := b.ligID
	numComps := int(b.ligComps)
	var xOff, yOff int32
	if !s.rtl {
		xOff -= b.XAdvance
		yOff -= b.YAdvance
	}
	component := be
	lastComp := -1
	lastClass := -1
	cluster := be
	for i := base + 1; i < end; i++ {
		g := &s.buf[i]
		if g.ccc == 0 {
			if !s.rtl {
				xOff -= g.XAdvance
				yOff -= g.YAdvance
			} else {
				xOff += g.XAdvance
				yOff += g.YAdvance
			}
			continue
		}
		if numComps > 1 {
			comp := int(g.ligComp) - 1
			if ligID == 0 || ligID != g.ligID || comp >= numComps || comp < 0 {
				comp = numComps - 1
			}
			if lastComp != comp {
				lastComp = comp
				lastClass = -1
				component = be
				if !s.rtl {
					component.xBearing += int32(comp) * component.width / int32(numComps)
				} else {
					component.xBearing += int32(numComps-1-comp) * component.width / int32(numComps)
				}
				component.width /= int32(numComps)
			}
		}
		if int(g.ccc) != lastClass {
			lastClass = int(g.ccc)
			cluster = component
		}
		s.positionMark(&cluster, g)
		g.XAdvance, g.YAdvance = 0, 0
		g.XOffset += xOff
		g.YOffset += yOff
	}
}

func (s *shaper) positionMark(be *extents, g *Glyph) {
	me, ok := s.extents(g.ID)
	if !ok {
		return
	}
	yGap := int32(math.Round(s.size * 1024 / 16))
	g.XOffset, g.YOffset = 0, 0
	switch g.ccc {
	case cccDoubleBelow, cccDoubleAbove:
		if !s.rtl {
			g.XOffset += be.xBearing + be.width - me.width/2 - me.xBearing
		} else {
			g.XOffset += be.xBearing - me.width/2 - me.xBearing
		}
	case cccAttachedBelowLeft, cccBelowLeft, cccAboveLeft:
		g.XOffset += be.xBearing - me.xBearing
	case cccAttachedAboveRight, cccBelowRight, cccAboveRight:
		g.XOffset += be.xBearing + be.width - me.width - me.xBearing
	default:
		g.XOffset += be.xBearing + (be.width-me.width)/2 - me.xBearing
	}
	switch g.ccc {
	case cccDoubleBelow, cccBelowLeft, cccBelow, cccBelowRight, cccAttachedBelowLeft, cccAttachedBelow:
		if g.ccc != cccAttachedBelowLeft && g.ccc != cccAttachedBelow {
			be.height -= yGap
		}
		g.YOffset = be.yBearing + be.height - me.yBearing
		if (yGap > 0) == (g.YOffset > 0) {
			be.height -= g.YOffset
			g.YOffset = 0
		}
		be.height += me.height
	case cccDoubleAbove, cccAboveLeft, cccAbove, cccAboveRight, cccAttachedAbove, cccAttachedAboveRight:
		if g.ccc != cccAttachedAbove && g.ccc != cccAttachedAboveRight {
			be.yBearing += yGap
			be.height -= yGap
		}
		g.YOffset = be.yBearing - (me.yBearing + me.height)
		if (yGap > 0) != (g.YOffset > 0) {
			correction := -g.YOffset / 2
			be.yBearing += correction
			be.height -= correction
			g.YOffset += correction
		}
		be.yBearing -= me.height
		be.height += me.height
	}
}

// fractions marks the digits around fraction slashes for the numr, frac
// and dnom features (HarfBuzz's automatic fractions).
func (s *shaper) fractions() {
	if !s.found["frac"] && (!s.found["numr"] || !s.found["dnom"]) {
		return
	}
	isDigit := func(i int) bool { return unicode.IsDigit(s.buf[i].cp) }
	for i := range s.buf {
		if s.buf[i].cp != 0x2044 {
			continue
		}
		start, end := i, i+1
		for start > 0 && isDigit(start-1) {
			start--
		}
		for end < len(s.buf) && isDigit(end) {
			end++
		}
		if start == i || end == i+1 {
			continue
		}
		numr, frac, dnom := s.mask1("numr"), s.mask1("frac"), s.mask1("dnom")
		pre, post := numr|frac, frac|dnom
		if s.rtl {
			pre, post = post, pre
		}
		for j := start; j < i; j++ {
			s.buf[j].mask |= pre
		}
		s.buf[i].mask |= frac
		for j := i + 1; j < end; j++ {
			s.buf[j].mask |= post
		}
	}
}

// modifiedCCC returns HarfBuzz's modified combining class of a character
// (Hebrew, Arabic, Syriac, Telugu, Thai, Lao and Tibetan classes are
// renumbered for a better mark order).
func modifiedCCC(r rune, c uint8) uint8 {
	switch r {
	case 0x1a60, 0x0fc6:
		return 254
	case 0x0f39:
		return 127
	}
	switch {
	case c >= 10 && c <= 26:
		return [...]uint8{22, 15, 16, 17, 23, 18, 19, 20, 21, 14, 24, 12, 25, 13, 10, 11, 26}[c-10]
	case c >= 27 && c <= 35:
		return [...]uint8{28, 29, 30, 31, 32, 33, 27, 34, 35}[c-27]
	}
	switch c {
	case 84:
		return 4
	case 91:
		return 5
	case 103:
		return 3
	case 130:
		return 132
	case 132:
		return 131
	}
	return c
}

// recategorize maps modified combining classes to positional classes for
// fallback mark positioning (HarfBuzz's recategorize_combining_class).
func recategorize(u rune, c uint8) uint8 {
	if c >= 200 {
		return c
	}
	if u&^0xff == 0x0e00 {
		if c == 0 {
			switch u {
			case 0x0e31, 0x0e34, 0x0e35, 0x0e36, 0x0e37, 0x0e47, 0x0e4c, 0x0e4d, 0x0e4e:
				c = cccAboveRight
			case 0x0eb1, 0x0eb4, 0x0eb5, 0x0eb6, 0x0eb7, 0x0ebb, 0x0ecc, 0x0ecd:
				c = cccAbove
			case 0x0ebc:
				c = cccBelow
			}
		} else if u == 0x0e3a {
			c = cccBelowRight
		}
	}
	switch c {
	case 22, 15, 16, 17, 23, 18, 19, 20, 21, 24, 25:
		return cccBelow
	case 13:
		return cccAttachedAbove
	case 10:
		return cccAboveRight
	case 11, 14:
		return cccAboveLeft
	case 26:
		return cccAbove
	case 28, 29, 31, 32, 27, 34, 35, 36:
		return cccAbove
	case 30, 33:
		return cccBelow
	case 3:
		return cccBelowRight
	case 107:
		return cccAboveRight
	case 118, 129, 131:
		return cccBelow
	case 122, 132:
		return cccAbove
	}
	return c
}

var dageshForms = [...]rune{0xfb30, 0xfb31, 0xfb32, 0xfb33, 0xfb34, 0xfb35, 0xfb36, 0, 0xfb38, 0xfb39,
	0xfb3a, 0xfb3b, 0xfb3c, 0, 0xfb3e, 0, 0xfb40, 0xfb41, 0, 0xfb43, 0xfb44, 0, 0xfb46, 0xfb47, 0xfb48,
	0xfb49, 0xfb4a}

// compose composes two characters, with the Hebrew presentation forms
// HarfBuzz's Hebrew shaper uses for fonts without mark positioning.
func (s *shaper) compose(a, b rune) (rune, bool) {
	if s.shaper.compose != nil {
		return s.shaper.compose(s, a, b)
	}
	if c, ok := unorm.Compose(a, b); ok || !s.hebrew || s.hasGPOSMark {
		return c, ok
	}
	switch b {
	case 0x05b4:
		if a == 0x05d9 {
			return 0xfb1d, true
		}
	case 0x05b7:
		switch a {
		case 0x05f2:
			return 0xfb1f, true
		case 0x05d0:
			return 0xfb2e, true
		}
	case 0x05b8:
		if a == 0x05d0 {
			return 0xfb2f, true
		}
	case 0x05b9:
		if a == 0x05d5 {
			return 0xfb4b, true
		}
	case 0x05bc:
		if a >= 0x05d0 && a <= 0x05ea {
			c := dageshForms[a-0x05d0]
			return c, c != 0
		} else if a == 0xfb2a {
			return 0xfb2c, true
		} else if a == 0xfb2b {
			return 0xfb2d, true
		}
	case 0x05bf:
		switch a {
		case 0x05d1:
			return 0xfb4c, true
		case 0x05db:
			return 0xfb4d, true
		case 0x05e4:
			return 0xfb4e, true
		}
	case 0x05c1:
		switch a {
		case 0x05e9:
			return 0xfb2a, true
		case 0xfb49:
			return 0xfb2c, true
		}
	case 0x05c2:
		switch a {
		case 0x05e9:
			return 0xfb2b, true
		case 0xfb49:
			return 0xfb2d, true
		}
	}
	return 0, false
}

func isRegionalIndicator(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// isPictographic approximates Extended_Pictographic.
func isPictographic(r rune) bool {
	return (r >= 0x1f000 && r <= 0x1faff) || (r >= 0x2600 && r <= 0x27bf) || (r >= 0x2300 && r <= 0x23ff) ||
		(r >= 0x2b00 && r <= 0x2bff) || r == 0x00a9 || r == 0x00ae || r == 0x203c || r == 0x2049 || r == 0x2122 ||
		(r >= 0x2190 && r <= 0x21ff) || (r >= 0x1fc00 && r <= 0x1fffd)
}

func unormDecompose(r rune) (rune, rune, bool) { return unorm.Decompose(r) }
func unormCompose(a, b rune) (rune, bool)      { return unorm.Compose(a, b) }
func isUnicodeMark(r rune) bool                { return unicode.In(r, unicode.Mn, unicode.Mc, unicode.Me) }

// traceShaping prints the buffer after each lookup (OTL_TRACE=1).
var traceShaping = os.Getenv("OTL_TRACE") != ""

func (s *shaper) traceString() string {
	var b strings.Builder
	for i, g := range s.buf {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d@%d", g.ID, g.Cluster)
	}
	return b.String()
}

package otl

// Glyph properties (as HarfBuzz's glyph props).
const (
	propBase = 0x02
	propLig  = 0x04
	propMark = 0x08
)

// Attachment types.
const (
	attachMark    = 1
	attachCursive = 2
)

// Glyph is a glyph of a shaped run. Positions are in units of 1/1024 px
// (Pango units).
type Glyph struct {
	ID uint16
	// Cluster is the index of the first rune of the glyph's cluster in
	// the shaped text.
	Cluster int
	// Positions.
	XAdvance, YAdvance, XOffset, YOffset int32

	cp          rune // character (0 for glyphs without one)
	mask        uint32
	props       uint8
	ccc         uint8
	unicodeMark bool // general category Mn, Mc or Me
	nonSpacing  bool // general category Mn
	ligID       uint8
	ligComp     uint8
	ligComps    uint8
	substituted bool // replaced by a substitution
	ligated     bool // formed by a ligature substitution
	multiplied  bool // a component of a multiple substitution
	ignorable   bool
	hidden      bool // default ignorables never skipped (CGJ, FVS, tags)
	zwnj, zwj   bool
	attachChain int
	attachType  uint8
	// letterOrMark: the general category is a letter, mark or Cf, Cn, Co
	// or Cs (the character continues a word).
	letterOrMark bool
	// Shaper variables (HarfBuzz's syllable, category and auxiliary).
	syllable uint8
	shCat    uint8
	shPos    uint8
}

// Rune returns the character the glyph stands for (0 for ligatures of
// several characters and glyphs added by substitutions).
func (g *Glyph) Rune() rune { return g.cp }

// IsMark reports whether the glyph was classified as a mark.
func (g *Glyph) IsMark() bool { return g.props&propMark != 0 }

// matcher decides which glyphs a lookup skips and matches (HarfBuzz's
// skipping iterator).
type matcher struct {
	s           *shaper
	flag        uint16
	filterSet   int
	mask        uint32 // glyphs without these bits don't match
	ignoreZWNJ  bool
	ignoreZWJ   bool
	perSyllable bool
	syllable    uint8
}

// inputMatcher returns the matcher of the input glyphs of a lookup
// applied with the settings of ref.
func (s *shaper) inputMatcher(t *layoutTable, l *lookup, ref lookupRef) *matcher {
	return &matcher{s: s, flag: l.flag, filterSet: l.filterSet, mask: ref.mask,
		ignoreZWNJ: t.gpos, ignoreZWJ: ref.autoZWJ, perSyllable: !t.gpos && ref.perSyllable}
}

// contextMatcher returns the matcher of backtrack and lookahead glyphs.
func (m *matcher) contextMatcher(autoZWNJ bool) *matcher {
	return &matcher{s: m.s, flag: m.flag, filterSet: m.filterSet, mask: ^uint32(0),
		ignoreZWNJ: m.ignoreZWNJ || autoZWNJ, ignoreZWJ: true, perSyllable: m.perSyllable}
}

// reset sets the syllable glyphs must be in (when matching per syllable).
func (m *matcher) reset(sameAsCurrent bool, cur int) {
	m.syllable = 0
	if m.perSyllable && sameAsCurrent && cur >= 0 && cur < len(m.s.buf) {
		m.syllable = m.s.buf[cur].syllable
	}
}

// ignoredByFlag reports whether the lookup flag makes the glyph invisible.
func (m *matcher) ignoredByFlag(g *Glyph) bool {
	p := g.props
	if p&propBase != 0 && m.flag&2 != 0 {
		return true
	}
	if p&propLig != 0 && m.flag&4 != 0 {
		return true
	}
	if p&propMark != 0 {
		if m.flag&8 != 0 {
			return true
		}
		if m.flag&0x10 != 0 {
			return !m.s.gdef.inMarkSet(m.filterSet, g.ID)
		}
		if t := m.flag >> 8; t != 0 && uint16(m.s.gdef.markAttachClass(g.ID)) != t {
			return true
		}
	}
	return false
}

const (
	skipNo = iota
	skipYes
	skipMaybe
)

func (m *matcher) maySkip(g *Glyph) int {
	if m.ignoredByFlag(g) {
		return skipYes
	}
	if g.ignorable && !g.hidden && !g.substituted && (m.ignoreZWNJ || !g.zwnj) && (m.ignoreZWJ || !g.zwj) {
		return skipMaybe
	}
	return skipNo
}

// skip reports whether glyph g is skipped when nothing is matched.
func (m *matcher) skip(g *Glyph) bool { return m.maySkip(g) != skipNo }

const (
	matchNo = iota
	matchYes
	matchMaybe
)

// match classifies glyph j: matched (1), not matched (0) or skipped (-1).
func (m *matcher) match(j int, f func(g *Glyph) bool) int {
	g := &m.s.buf[j]
	sk := m.maySkip(g)
	if sk == skipYes {
		return -1
	}
	mm := matchMaybe
	if g.mask&m.mask == 0 || (m.syllable != 0 && m.syllable != g.syllable) {
		mm = matchNo
	} else if f != nil {
		mm = matchNo
		if f(g) {
			mm = matchYes
		}
	}
	if mm == matchYes || (mm == matchMaybe && sk == skipNo) {
		return 1
	}
	if sk == skipNo {
		return 0
	}
	return -1
}

// nextMatch returns the next glyph after i that matches f, or -1.
func (m *matcher) nextMatch(i int, f func(g *Glyph) bool) int {
	for j := i + 1; j < len(m.s.buf); j++ {
		switch m.match(j, f) {
		case 1:
			return j
		case 0:
			return -1
		}
	}
	return -1
}

// prevMatch returns the previous glyph before i that matches f, or -1.
func (m *matcher) prevMatch(i int, f func(g *Glyph) bool) int {
	for j := i - 1; j >= 0; j-- {
		switch m.match(j, f) {
		case 1:
			return j
		case 0:
			return -1
		}
	}
	return -1
}

// next returns the next glyph after i that is not skipped, or -1.
func (m *matcher) next(i int) int { return m.nextMatch(i, nil) }

// prev returns the previous glyph before i that is not skipped, or -1.
func (m *matcher) prev(i int) int { return m.prevMatch(i, nil) }

// matchFunc tests the k-th glyph of a sequence.
type matchFunc func(g uint16, k int) bool

// matchInput matches count-1 more glyphs after i (the first glyph is at
// i). It returns the positions of the matched glyphs and true.
func (m *matcher) matchInput(i, count int, f matchFunc) ([]int, bool) {
	m.reset(true, i)
	pos := make([]int, 0, count)
	pos = append(pos, i)
	buf := m.s.buf
	firstID, firstComp := buf[i].ligID, buf[i].ligComp
	const (
		ligbaseNotChecked = iota
		ligbaseMayNotSkip
		ligbaseMaySkip
	)
	ligbase := ligbaseNotChecked
	j := i
	for k := 1; k < count; k++ {
		j = m.nextMatch(j, func(g *Glyph) bool { return f(g.ID, k) })
		if j < 0 {
			return nil, false
		}
		thisID, thisComp := buf[j].ligID, buf[j].ligComp
		if firstID != 0 && firstComp != 0 {
			// Components attached to a ligature component must all be
			// attached to the same one, unless the ligature is skipped.
			if firstID != thisID || firstComp != thisComp {
				if ligbase == ligbaseNotChecked {
					found := false
					b := i
					for b > 0 && buf[b-1].ligID == firstID {
						b--
						if buf[b].ligComp == 0 {
							found = true
							break
						}
					}
					ligbase = ligbaseMayNotSkip
					if found && m.maySkip(&buf[b]) == skipYes {
						ligbase = ligbaseMaySkip
					}
				}
				if ligbase == ligbaseMayNotSkip {
					return nil, false
				}
			}
		} else if thisID != 0 && thisComp != 0 && thisID != firstID {
			return nil, false
		}
		pos = append(pos, j)
	}
	return pos, true
}

// matchBacktrack matches count glyphs before i (the k-th one being the
// k-th glyph backwards).
func (m *matcher) matchBacktrack(i, count int, f matchFunc) bool {
	m.reset(m.s.passDelta() == 0, i)
	j := i
	for k := 0; k < count; k++ {
		j = m.prevMatch(j, func(g *Glyph) bool { return f(g.ID, k) })
		if j < 0 {
			return false
		}
	}
	return true
}

// matchLookahead matches count glyphs after last, the last input glyph of
// a sequence starting at start.
func (m *matcher) matchLookahead(start, last, count int, f matchFunc) bool {
	m.reset(start == last, start)
	j := last
	for k := 0; k < count; k++ {
		j = m.nextMatch(j, func(g *Glyph) bool { return f(g.ID, k) })
		if j < 0 {
			return false
		}
	}
	return true
}

// mergeClusters gives the glyphs [start, end) the smallest of their
// clusters.
func (s *shaper) mergeClusters(start, end int) {
	if end-start < 2 {
		return
	}
	c := s.buf[start].Cluster
	for i := start + 1; i < end; i++ {
		if s.buf[i].Cluster < c {
			c = s.buf[i].Cluster
		}
	}
	// Extend to the glyphs of the same clusters around.
	for start > 0 && s.buf[start-1].Cluster == s.buf[start].Cluster {
		start--
	}
	for end < len(s.buf) && s.buf[end].Cluster == s.buf[end-1].Cluster {
		end++
	}
	for i := start; i < end; i++ {
		s.buf[i].Cluster = c
	}
}

// setGlyph replaces the glyph id of buf[i] and updates its properties.
func (s *shaper) setGlyph(i int, id uint16, classGuess uint8) {
	g := &s.buf[i]
	g.ID = id
	g.substituted = true
	s.setProps(g, classGuess)
}

func (s *shaper) setProps(g *Glyph, classGuess uint8) {
	if s.hasGlyphClasses {
		switch s.gdef.glyphClass(g.ID) {
		case 1:
			g.props = propBase
		case 2:
			g.props = propLig
		case 3:
			g.props = propMark
		default:
			g.props = 0
		}
		return
	}
	if classGuess != 0 {
		g.props = classGuess
	}
}

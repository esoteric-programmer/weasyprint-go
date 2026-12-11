package otl

import "unicode"

// Helpers shared by the syllabic shapers (Indic, Khmer, Myanmar, USE),
// ported from HarfBuzz (hb-ot-shaper-syllabic.cc,
// hb-ot-shaper-vowel-constraints.cc and hb_ot_layout_lookup_would_substitute).

// flag is HarfBuzz's FLAG for shaper categories and positions.
func flag(x uint8) uint64 { return 1 << x }

// syllableEnd returns the end of the syllable starting at start.
func (s *shaper) syllableEnd(start int) int {
	syl := s.buf[start].syllable
	end := start + 1
	for end < len(s.buf) && s.buf[end].syllable == syl {
		end++
	}
	return end
}

// forEachSyllable calls f with the bounds of each syllable. f may change
// the buffer length only within its syllable; the returned end is used.
func (s *shaper) forEachSyllable(f func(start, end int) int) {
	for start := 0; start < len(s.buf); {
		end := s.syllableEnd(start)
		start = f(start, end)
	}
}

// reverseRange reverses the glyphs [start, end).
func (s *shaper) reverseRange(start, end int) {
	for i, j := start, end-1; i < j; i, j = i+1, j-1 {
		s.buf[i], s.buf[j] = s.buf[j], s.buf[i]
	}
}

// moveGlyph moves the glyph at from to position to, shifting the others.
func (s *shaper) moveGlyph(from, to int) {
	g := s.buf[from]
	if from < to {
		copy(s.buf[from:to], s.buf[from+1:to+1])
	} else {
		copy(s.buf[to+1:from+1], s.buf[to:from])
	}
	s.buf[to] = g
}

// dottedCircle returns a glyph for U+25CC with the cluster, mask and
// syllable of g, or false if the font lacks it.
func (s *shaper) dottedCircle(g *Glyph, cat, pos uint8, setPos bool) (Glyph, bool) {
	id := s.font.GlyphIndex(0x25cc)
	if id == 0 {
		return Glyph{}, false
	}
	// Like in HarfBuzz, the glyph has no Unicode or glyph properties.
	dc := Glyph{ID: id, cp: 0x25cc, Cluster: g.Cluster, mask: g.mask, syllable: g.syllable, shCat: cat}
	if setPos {
		dc.shPos = pos
	}
	return dc, true
}

// insertDottedCircles inserts a dotted circle at the start of broken
// clusters (after a repha, if rephaCat >= 0).
func (s *shaper) insertDottedCircles(brokenType uint8, dcCat uint8, rephaCat int, dcPos int) bool {
	if s.font.GlyphIndex(0x25cc) == 0 {
		return false
	}
	out := make([]Glyph, 0, len(s.buf)+4)
	last := uint8(0)
	for i := 0; i < len(s.buf); {
		syl := s.buf[i].syllable
		if last != syl && syl&0x0f == brokenType {
			last = syl
			dc, _ := s.dottedCircle(&s.buf[i], dcCat, uint8(max(dcPos, 0)), dcPos >= 0)
			if rephaCat >= 0 {
				for i < len(s.buf) && s.buf[i].syllable == last && int(s.buf[i].shCat) == rephaCat {
					out = append(out, s.buf[i])
					i++
				}
			}
			out = append(out, dc)
			continue
		}
		out = append(out, s.buf[i])
		i++
	}
	s.buf = out
	return true
}

// vowelConstraintsPreprocess inserts dotted circles inside vowel sequences
// that look like other vowels (hb-ot-shaper-vowel-constraints.cc).
func (s *shaper) vowelConstraintsPreprocess() {
	rules := vowelConstraints[s.script]
	if rules == nil {
		return
	}
	out := make([]Glyph, 0, len(s.buf)+2)
	n := len(s.buf)
	dc := func(next *Glyph) Glyph {
		g := *next
		g.cp = 0x25cc
		g.ID = s.nominal(0x25cc)
		return g
	}
	i := 0
	for ; i+1 < n; i++ {
		cur := s.buf[i].cp
		matched := false
		for _, r := range rules {
			if r.first != cur {
				continue
			}
			if r.third != 0 {
				if s.buf[i+1].cp == r.second[0] && i+2 < n && s.buf[i+2].cp == r.third {
					out = append(out, s.buf[i])
					i++
					matched = true
				}
				break
			}
			for _, c := range r.second {
				if s.buf[i+1].cp == c {
					matched = true
				}
			}
			break
		}
		out = append(out, s.buf[i])
		if matched {
			out = append(out, dc(&s.buf[i+1]), s.buf[i+1])
			i++
		}
	}
	out = append(out, s.buf[i:]...)
	s.buf = out
}

// wouldSubstitute reports whether any of the lookups would substitute the
// glyph sequence (hb_ot_layout_lookup_would_substitute).
func (p *Plan) wouldSubstitute(lookups []lookupRef, glyphs []uint16, zeroContext bool) bool {
	t := p.gsub
	if t == nil {
		return false
	}
	for _, lr := range lookups {
		l := t.lookup(lr.index)
		if l == nil {
			continue
		}
		for _, so := range l.subtables {
			if p.wouldApply(t.d, l.typ, so, glyphs, zeroContext) {
				return true
			}
		}
	}
	return false
}

func (p *Plan) wouldApply(d data, typ uint16, so int, glyphs []uint16, zeroContext bool) bool {
	n := len(glyphs)
	matchRest := func(count int, f func(k int, g uint16) bool) bool {
		if n != count {
			return false
		}
		for k := 1; k < count; k++ {
			if !f(k, glyphs[k]) {
				return false
			}
		}
		return true
	}
	switch typ {
	case 1, 2, 3:
		return n == 1 && d.coverage(so+int(d.u16(so+2)), glyphs[0]) >= 0
	case 4:
		ci := d.coverage(so+int(d.u16(so+2)), glyphs[0])
		if ci < 0 || ci >= int(d.u16(so+4)) {
			return false
		}
		set := so + int(d.u16(so+6+2*ci))
		for k := 0; k < int(d.u16(set)); k++ {
			lo := set + int(d.u16(set+2+2*k))
			if matchRest(int(d.u16(lo+2)), func(k int, g uint16) bool { return g == d.u16(lo+4+2*(k-1)) }) {
				return true
			}
		}
	case 5:
		switch d.u16(so) {
		case 1:
			ci := d.coverage(so+int(d.u16(so+2)), glyphs[0])
			if ci < 0 || ci >= int(d.u16(so+4)) {
				return false
			}
			set := so + int(d.u16(so+6+2*ci))
			for k := 0; k < int(d.u16(set)); k++ {
				r := set + int(d.u16(set+2+2*k))
				if matchRest(int(d.u16(r)), func(k int, g uint16) bool { return g == d.u16(r+4+2*(k-1)) }) {
					return true
				}
			}
		case 2:
			cd := so + int(d.u16(so+4))
			c := d.class(cd, glyphs[0])
			if c >= int(d.u16(so+6)) || d.u16(so+8+2*c) == 0 {
				return false
			}
			set := so + int(d.u16(so+8+2*c))
			for k := 0; k < int(d.u16(set)); k++ {
				r := set + int(d.u16(set+2+2*k))
				if matchRest(int(d.u16(r)), func(k int, g uint16) bool { return d.class(cd, g) == int(d.u16(r+4+2*(k-1))) }) {
					return true
				}
			}
		case 3:
			return matchRest(int(d.u16(so+2)), func(k int, g uint16) bool { return d.coverage(so+int(d.u16(so+6+2*k)), g) >= 0 })
		}
	case 6:
		switch d.u16(so) {
		case 1:
			ci := d.coverage(so+int(d.u16(so+2)), glyphs[0])
			if ci < 0 || ci >= int(d.u16(so+4)) {
				return false
			}
			set := so + int(d.u16(so+6+2*ci))
			for k := 0; k < int(d.u16(set)); k++ {
				r := set + int(d.u16(set+2+2*k))
				nb := int(d.u16(r))
				ip := r + 2 + 2*nb
				ni := int(d.u16(ip))
				nla := int(d.u16(ip + 2 + 2*(ni-1)))
				if zeroContext && (nb != 0 || nla != 0) {
					continue
				}
				if matchRest(ni, func(k int, g uint16) bool { return g == d.u16(ip+2+2*(k-1)) }) {
					return true
				}
			}
		case 2:
			icd := so + int(d.u16(so+6))
			c := d.class(icd, glyphs[0])
			if c >= int(d.u16(so+10)) || d.u16(so+12+2*c) == 0 {
				return false
			}
			set := so + int(d.u16(so+12+2*c))
			for k := 0; k < int(d.u16(set)); k++ {
				r := set + int(d.u16(set+2+2*k))
				nb := int(d.u16(r))
				ip := r + 2 + 2*nb
				ni := int(d.u16(ip))
				nla := int(d.u16(ip + 2 + 2*(ni-1)))
				if zeroContext && (nb != 0 || nla != 0) {
					continue
				}
				if matchRest(ni, func(k int, g uint16) bool { return d.class(icd, g) == int(d.u16(ip+2+2*(k-1))) }) {
					return true
				}
			}
		case 3:
			nb := int(d.u16(so + 2))
			ip := so + 4 + 2*nb
			ni := int(d.u16(ip))
			nla := int(d.u16(ip + 2 + 2*ni))
			if zeroContext && (nb != 0 || nla != 0) {
				return false
			}
			return matchRest(ni, func(k int, g uint16) bool { return d.coverage(so+int(d.u16(ip+2+2*k)), g) >= 0 })
		}
	case 8:
		return n == 1 && d.coverage(so+int(d.u16(so+2)), glyphs[0]) >= 0
	}
	return false
}

// stageLookups returns the GSUB lookups of the stage of a feature.
func (p *Plan) stageLookups(tag string) []lookupRef {
	st := p.featureStage(tag)
	if st < 0 || st >= len(p.stages[0]) {
		return nil
	}
	return p.stages[0][st].lookups
}

// letterOrMark reports whether a character's general category is between
// HarfBuzz's FORMAT and NON_SPACING_MARK (Cf, Cn, Co, Cs, letters and
// marks): such characters continue words.
func letterOrMark(r rune) bool {
	if r < 0x80 {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r) ||
		!unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z, unicode.C)
}

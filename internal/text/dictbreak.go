package text

// Dictionary-based word breaking for Thai, Lao, Khmer and Burmese, whose
// words are not separated by spaces (line breaking class SA). This is a
// port of the Thai, Lao, Khmer and Burmese break engines of ICU
// (icu4c/source/common/dictbe.cpp and the BytesDictionaryMatcher of
// dictionarydata.cpp; Copyright © 2016 and later Unicode, Inc. and others,
// Unicode License V3, see dictionaries/LICENSE), with ICU's word lists.

import (
	"bufio"
	"compress/gzip"
	"embed"
	"sort"
	"strings"
	"sync"
)

//go:embed dictionaries/*.txt.gz
var dictFiles embed.FS

type runeRange struct{ lo, hi rune }

type runeSet []runeRange

func (s runeSet) has(r rune) bool {
	for _, rg := range s {
		if r >= rg.lo && r <= rg.hi {
			return true
		}
	}
	return false
}

// without returns the set minus the given ranges.
func (s runeSet) without(rs ...runeRange) runeSet {
	var out runeSet
	for _, rg := range s {
		parts := []runeRange{rg}
		for _, x := range rs {
			var next []runeRange
			for _, p := range parts {
				if x.hi < p.lo || x.lo > p.hi {
					next = append(next, p)
					continue
				}
				if p.lo < x.lo {
					next = append(next, runeRange{p.lo, x.lo - 1})
				}
				if p.hi > x.hi {
					next = append(next, runeRange{x.hi + 1, p.hi})
				}
			}
			parts = next
		}
		out = append(out, parts...)
	}
	return out
}

// breakEngine is the break engine of one script.
type breakEngine struct {
	file  string
	chars runeSet // [[:Script:]&[:LineBreak=SA:]]: the range of the engine
	marks runeSet // the marks of chars (and space)
	begin runeSet // characters that can begin a word
	end   runeSet // characters that can end a word
	thai  bool    // Thai suffixes (PAIYANNOI, MAIYAMOK); minimum span in code points

	once  sync.Once
	words []string // sorted
}

const (
	thaiPaiyannoi = 0x0E2F
	thaiMaiyamok  = 0x0E46
	dictLookahead = 3
	// Will not combine a non-word with a preceding dictionary word longer
	// than this.
	dictRootCombineThreshold = 3
	// Will not combine a non-word that shares at least this much prefix
	// with a dictionary word, with a preceding word.
	dictPrefixCombineThreshold = 3
	// Minimum number of characters for two words.
	dictMinWordSpan = 4
	// Maximum number of candidate words at one position.
	possibleWordListMax = 20
)

var (
	thaiChars    = runeSet{{0x0E01, 0x0E3A}, {0x0E40, 0x0E4E}}
	laoChars     = runeSet{{0x0E81, 0x0E82}, {0x0E84, 0x0E84}, {0x0E86, 0x0E8A}, {0x0E8C, 0x0EA3}, {0x0EA5, 0x0EA5}, {0x0EA7, 0x0EBD}, {0x0EC0, 0x0EC4}, {0x0EC6, 0x0EC6}, {0x0EC8, 0x0ECE}, {0x0EDC, 0x0EDF}}
	khmerChars   = runeSet{{0x1780, 0x17D3}, {0x17D7, 0x17D7}, {0x17DC, 0x17DD}}
	burmeseChars = runeSet{{0x1000, 0x103F}, {0x1050, 0x108F}, {0x109A, 0x109F}, {0xA9E0, 0xA9EF}, {0xA9FA, 0xA9FE}, {0xAA60, 0xAA7F}}

	breakEngines = []*breakEngine{
		{
			file:  "thai",
			chars: thaiChars,
			marks: runeSet{{0x20, 0x20}, {0x0E31, 0x0E31}, {0x0E34, 0x0E3A}, {0x0E47, 0x0E4E}},
			begin: runeSet{{0x0E01, 0x0E2E}, {0x0E40, 0x0E44}},
			end:   thaiChars.without(runeRange{0x0E31, 0x0E31}, runeRange{0x0E40, 0x0E44}),
			thai:  true,
		},
		{
			file:  "lao",
			chars: laoChars,
			marks: runeSet{{0x20, 0x20}, {0x0EB1, 0x0EB1}, {0x0EB4, 0x0EBC}, {0x0EC8, 0x0ECE}},
			begin: runeSet{{0x0E81, 0x0EAE}, {0x0EDC, 0x0EDD}, {0x0EC0, 0x0EC4}},
			end:   laoChars.without(runeRange{0x0EC0, 0x0EC4}),
		},
		{
			file:  "khmer",
			chars: khmerChars,
			marks: runeSet{{0x20, 0x20}, {0x17B4, 0x17D3}, {0x17DD, 0x17DD}},
			begin: runeSet{{0x1780, 0x17B3}},
			end:   khmerChars.without(runeRange{0x17D2, 0x17D2}),
		},
		{
			file:  "burmese",
			chars: burmeseChars,
			marks: runeSet{{0x20, 0x20}, {0x102B, 0x103E}, {0x1056, 0x1059}, {0x105E, 0x1060}, {0x1062, 0x1064}, {0x1067, 0x106D}, {0x1071, 0x1074}, {0x1082, 0x108D}, {0x108F, 0x108F}, {0x109A, 0x109D}, {0xA9E5, 0xA9E5}, {0xAA7B, 0xAA7D}},
			begin: runeSet{{0x1000, 0x102A}},
			end:   burmeseChars,
		},
	}
)

// engineFor returns the break engine handling r, or nil.
func engineFor(r rune) *breakEngine {
	if r < 0x0E01 || r > 0xAA7F {
		return nil
	}
	for _, e := range breakEngines {
		if e.chars.has(r) {
			return e
		}
	}
	return nil
}

func (e *breakEngine) load() {
	e.once.Do(func() {
		f, err := dictFiles.Open("dictionaries/" + e.file + ".txt.gz")
		if err != nil {
			return
		}
		defer func() { _ = f.Close() }()
		z, err := gzip.NewReader(f)
		if err != nil {
			return
		}
		sc := bufio.NewScanner(z)
		for sc.Scan() {
			if w := sc.Text(); w != "" {
				e.words = append(e.words, w)
			}
		}
		if !sort.StringsAreSorted(e.words) {
			sort.Strings(e.words)
		}
	})
}

// matches finds the dictionary words starting text (at most maxLength
// runes long): their lengths (at most len(lengths)) and the number of
// runes read, including the first one matching no word (ICU's
// BytesDictionaryMatcher.matches).
func (e *breakEngine) matches(text []rune, maxLength int, lengths []int) (count, prefix int) {
	lo, hi := 0, len(e.words)
	var buf []byte
	for i := 0; i < len(text); i++ {
		buf = append(buf, string(text[i])...)
		p := string(buf)
		l := lo + sort.Search(hi-lo, func(j int) bool { return e.words[lo+j] >= p })
		h := l + sort.Search(hi-l, func(j int) bool { return !strings.HasPrefix(e.words[l+j], p) })
		lo, hi = l, h
		prefix = i + 1
		if lo == hi {
			break // no match
		}
		if e.words[lo] == p {
			if count < len(lengths) {
				lengths[count] = i + 1
				count++
			}
			if hi-lo == 1 {
				break // final value
			}
		}
		if i+1 >= maxLength {
			break
		}
	}
	return count, prefix
}

// cursor is ICU's UText position in a range of text.
type cursor struct {
	text []rune
	pos  int
}

// next returns the rune at the position and moves after it (-1 at the end).
func (c *cursor) next() rune {
	if c.pos >= len(c.text) {
		return -1
	}
	c.pos++
	return c.text[c.pos-1]
}

// current returns the rune at the position (-1 at the end).
func (c *cursor) current() rune {
	if c.pos >= len(c.text) {
		return -1
	}
	return c.text[c.pos]
}

// previous moves before the previous rune and returns it.
func (c *cursor) previous() rune {
	if c.pos == 0 {
		return -1
	}
	c.pos--
	return c.text[c.pos]
}

// possibleWord is the list of dictionary words at a position.
type possibleWord struct {
	count, prefix, offset, mark, current int
	lengths                              [possibleWordListMax]int
}

// candidates fills the list of candidates if needed, selects the longest
// and returns their number.
func (w *possibleWord) candidates(c *cursor, e *breakEngine, rangeEnd int) int {
	start := c.pos
	if start != w.offset {
		w.offset = start
		w.count, w.prefix = e.matches(c.text[start:], rangeEnd-start, w.lengths[:])
		if w.count <= 0 {
			c.pos = start
		}
	}
	if w.count > 0 {
		c.pos = start + w.lengths[w.count-1]
	}
	w.current = w.count - 1
	w.mark = w.current
	return w.count
}

// acceptMarked selects the marked candidate and moves after it.
func (w *possibleWord) acceptMarked(c *cursor) int {
	c.pos = w.offset + w.lengths[w.mark]
	return w.lengths[w.mark]
}

// backUp moves to the next shorter candidate if there is one.
func (w *possibleWord) backUp(c *cursor) bool {
	if w.current > 0 {
		w.current--
		c.pos = w.offset + w.lengths[w.current]
		return true
	}
	return false
}

// divide returns the word boundaries inside text, all of whose runes are
// handled by the engine (ICU's divideUpDictionaryRange).
func (e *breakEngine) divide(text []rune) []int {
	rangeEnd := len(text)
	if e.thai && rangeEnd <= dictMinWordSpan || rangeEnd < dictMinWordSpan {
		return nil // not enough characters for two words
	}
	e.load()
	if len(e.words) == 0 {
		return nil
	}
	c := &cursor{text: text}
	var words [dictLookahead]possibleWord
	for i := range words {
		words[i].offset = -1
	}
	var breaks []int
	wordsFound := 0
	for c.pos < rangeEnd {
		current := c.pos
		wordLength := 0

		// Look for candidate words at the current position.
		w := &words[wordsFound%dictLookahead]
		candidates := w.candidates(c, e, rangeEnd)
		if candidates == 1 {
			// If we found exactly one, use that.
			wordLength = w.acceptMarked(c)
			wordsFound++
		} else if candidates > 1 {
			// If there was more than one, see which one can take us
			// forward the most words.
			if c.pos < rangeEnd {
			search:
				for {
					if words[(wordsFound+1)%dictLookahead].candidates(c, e, rangeEnd) > 0 {
						// Followed by another dictionary word; mark the
						// first word as a good candidate.
						w.mark = w.current
						if c.pos >= rangeEnd {
							break search
						}
						// See if any of the possible second words is
						// followed by a third word.
						for {
							if words[(wordsFound+2)%dictLookahead].candidates(c, e, rangeEnd) > 0 {
								w.mark = w.current
								break search
							}
							if !words[(wordsFound+1)%dictLookahead].backUp(c) {
								break
							}
						}
					}
					if !w.backUp(c) {
						break
					}
				}
			}
			wordLength = w.acceptMarked(c)
			wordsFound++
		}

		// We come here after having either found a word or not. We look
		// ahead to the next word. If it's not a dictionary word, we will
		// combine it with the word we just found (if there is one), but
		// only if the preceding word does not exceed the threshold.
		var uc rune
		if c.pos < rangeEnd && wordLength < dictRootCombineThreshold {
			// If it is a dictionary word, do nothing. If it isn't, then if
			// there is no preceding word, or the non-word shares less
			// than the minimum threshold of characters with a dictionary
			// word, then scan to resynchronize.
			nw := &words[wordsFound%dictLookahead]
			if nw.candidates(c, e, rangeEnd) <= 0 && (wordLength == 0 || nw.prefix < dictPrefixCombineThreshold) {
				// Look for a plausible word boundary.
				remaining := rangeEnd - (current + wordLength)
				chars := 0
				for {
					pcIndex := c.pos
					pc := c.next()
					pcSize := c.pos - pcIndex
					chars += pcSize
					remaining -= pcSize
					if remaining <= 0 {
						break
					}
					uc = c.current()
					if e.end.has(pc) && e.begin.has(uc) {
						// Maybe. See if it's in the dictionary.
						n := words[(wordsFound+1)%dictLookahead].candidates(c, e, rangeEnd)
						c.pos = current + wordLength + chars
						if n > 0 {
							break
						}
					}
				}
				// Bump the word count if there wasn't already one.
				if wordLength <= 0 {
					wordsFound++
				}
				// Update the length with the passed-over characters.
				wordLength += chars
			} else {
				// Back up to where we were for the next iteration.
				c.pos = current + wordLength
			}
		}

		// Never stop before a combining mark.
		for c.pos < rangeEnd && e.marks.has(c.current()) {
			c.pos++
			wordLength++
		}

		// Look ahead for possible suffixes if a dictionary word does not
		// follow.
		if e.thai && c.pos < rangeEnd && wordLength > 0 {
			if words[wordsFound%dictLookahead].candidates(c, e, rangeEnd) <= 0 && isThaiSuffix(c.current()) {
				uc = c.current()
				if uc == thaiPaiyannoi {
					if !isThaiSuffix(c.previous()) {
						// Skip over the previous end and PAIYANNOI.
						c.next()
						idx := c.pos
						c.next()
						wordLength += c.pos - idx
						uc = c.current()
					} else {
						c.next() // restore the position
					}
				}
				if uc == thaiMaiyamok {
					if c.previous() != thaiMaiyamok {
						// Skip over the previous end and MAIYAMOK.
						c.next()
						idx := c.pos
						c.next()
						wordLength += c.pos - idx
					} else {
						c.next()
					}
				}
			} else {
				c.pos = current + wordLength
			}
		}

		// Did we find a word on this iteration? If so, push it on the
		// break stack.
		if wordLength > 0 {
			breaks = append(breaks, current+wordLength)
		}
	}
	// Don't return a break for the end of the range.
	if n := len(breaks); n > 0 && breaks[n-1] >= rangeEnd {
		breaks = breaks[:n-1]
	}
	return breaks
}

func isThaiSuffix(r rune) bool { return r == thaiPaiyannoi || r == thaiMaiyamok }

// dictionaryBreaks adds the word boundaries of Thai, Lao, Khmer and
// Burmese runs to the break opportunities.
func dictionaryBreaks(runes []rune, out []Break) {
	for i := 0; i < len(runes); {
		e := engineFor(runes[i])
		if e == nil {
			i++
			continue
		}
		j := i + 1
		for j < len(runes) && e.chars.has(runes[j]) {
			j++
		}
		// Like ICU, find words between the rule-based breaks: marks
		// attached to a previous character belong to its segment when the
		// rules break after them.
		start := i
		if i > 0 && e.marks.has(runes[i]) {
			if c := classify(runes[i-1]); c != clSP && c != clBK && c != clZW {
				k := i
				for k < j && e.marks.has(runes[k]) {
					k++
				}
				if k < j && out[k] != BreakNone && out[k] != BreakEmergency {
					start = k
				}
			}
		}
		for _, b := range e.divide(runes[start:j]) {
			if out[start+b] == BreakNone || out[start+b] == BreakEmergency {
				out[start+b] = BreakAllowed
			}
		}
		i = j
	}
}

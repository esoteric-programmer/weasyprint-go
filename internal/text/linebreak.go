package text

// Break is the kind of line break opportunity before a rune.
type Break uint8

const (
	BreakNone Break = iota
	BreakAllowed
	BreakMandatory
	BreakHyphen // after a soft hyphen: a hyphen is shown if broken here
	// BreakEmergency is a break inside a word allowed by word-break:
	// break-all or overflow-wrap: anywhere. It is only used when no other
	// break opportunity fits in the line, but it counts for the
	// min-content width.
	BreakEmergency
)

type lbClass uint8

const (
	clAL lbClass = iota // alphabetic / other
	clSP                // space
	clBA                // break after (hyphens, tab)
	clBB                // break before
	clB2                // em dash: break before and after
	clHY                // hyphen-minus
	clID                // ideographic
	clCL                // closing punctuation
	clOP                // opening punctuation
	clEX                // exclamation / interrogation
	clIS                // infix separator , . : ;
	clGL                // glue (no break)
	clZW                // zero width space
	clNU                // numeric
	clCM                // combining
	clQU                // quotation
	clNS                // non-starter (small kana, etc.)
	clBK                // mandatory break
	clSH                // soft hyphen
	clPR                // prefix numeric
	clPO                // postfix numeric
	clWJ                // word joiner
	clCB                // contingent break (object replacement: atomic inlines)
	clRI                // regional indicator (flags: pairs)
	clEB                // emoji base (ideographic, takes modifiers)
	clEM                // emoji modifier (ideographic)
	clIN                // inseparable (leaders, ellipsis)
	clSY                // symbols allowing a break after (slash)
)

// lbRange gives the line breaking class of a range of code points.
type lbRange struct {
	lo, hi rune
	cl     lbClass
}

// classify returns the line breaking class of a rune (UAX #14, see
// gen_linebreak.py).
func classify(r rune) lbClass {
	if r == 0x00ad {
		return clSH // a break shows a hyphen
	}
	if r == '/' {
		return clSY
	}
	lo, hi := 0, len(lbRanges)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case r < lbRanges[m].lo:
			hi = m
		case r > lbRanges[m].hi:
			lo = m + 1
		default:
			return lbRanges[m].cl
		}
	}
	return clAL
}

// BreakOptions controls line breaking.
type BreakOptions struct {
	BreakAll bool // word-break: break-all (emergency breaks between letters)
	KeepAll  bool // word-break: keep-all
	Anywhere bool // overflow-wrap: anywhere (emergency breaks anywhere)
	Loose    bool // line-break: loose (breaks before inseparables and postfixes after ideographs)
}

// Breaks computes break opportunities. The result has len(runes)+1
// entries; entry i is the opportunity before rune i (entry 0 is never a
// break opportunity, the last entry is always the end of text).
func Breaks(runes []rune, opt BreakOptions) []Break {
	n := len(runes)
	out := make([]Break, n+1)
	if n == 0 {
		return out
	}
	cls := make([]lbClass, n)
	for i, r := range runes {
		cls[i] = classify(r)
		if opt.KeepAll && cls[i] == clID {
			cls[i] = clAL
		}
	}
	// Combining marks take the class of their base.
	// (LB9: no break before them.)
	attached := make([]bool, n)
	for i := 1; i < n; i++ {
		if cls[i] == clCM && cls[i-1] != clSP && cls[i-1] != clBK && cls[i-1] != clZW {
			cls[i] = cls[i-1]
			attached[i] = true
		}
	}
	// Regional indicators pair up (LB30a): riOdd[i] is whether rune i is
	// the second of a pair.
	riSecond := make([]bool, n)
	for i := 1; i < n; i++ {
		if cls[i] == clRI && cls[i-1] == clRI && !riSecond[i-1] {
			riSecond[i] = true
		}
	}
	for i := 1; i < n; i++ {
		before := cls[i-1]
		after := cls[i]
		switch {
		case attached[i]:
			out[i] = BreakNone
			continue
		case runes[i-1] == 0x200d && before != clBK && before != clSP && before != clZW:
			// LB8a: no break after a zero width joiner.
			out[i] = BreakNone
			continue
		case after == clRI && riSecond[i]:
			out[i] = BreakNone // LB30a
			continue
		case before == clEB && after == clEM:
			out[i] = BreakNone // LB30b
			continue
		case opt.Loose && before == clID && (after == clIN || after == clPO):
			out[i] = BreakAllowed
			continue
		case after == clIN && before != clBK && before != clSP && before != clZW:
			out[i] = BreakNone // LB22
			continue
		}
		// Otherwise emoji and regional indicators break like
		// ideographs (LB31).
		norm := func(c lbClass) lbClass {
			switch c {
			case clEB, clEM, clRI:
				return clID
			case clIN:
				return clAL
			}
			return c
		}
		before, after = norm(before), norm(after)
		// Find the class before any spaces.
		j := i - 1
		for j >= 0 && cls[j] == clSP {
			j--
		}
		var beforeSP lbClass = clAL
		if j >= 0 {
			beforeSP = norm(cls[j])
		}
		b := BreakNone
		switch {
		case before == clBK:
			b = BreakMandatory
		case after == clBK || after == clSP || after == clZW:
			b = BreakNone
		case before == clZW:
			b = BreakAllowed
		case after == clCM:
			b = BreakNone
		case before == clWJ || after == clWJ || before == clGL || after == clGL:
			b = BreakNone
		case after == clCL || after == clEX || after == clIS || after == clSY:
			b = BreakNone // LB13
		case before == clSP:
			// Break after spaces unless the preceding non-space forbids it.
			if beforeSP == clOP {
				b = BreakNone
			} else {
				b = BreakAllowed
			}
		case before == clOP:
			b = BreakNone
		case before == clQU || after == clQU:
			b = BreakNone
		case before == clCB || after == clCB:
			b = BreakAllowed
		case after == clNS:
			b = BreakNone
		case before == clSH:
			b = BreakHyphen
		case before == clB2 && after == clB2:
			b = BreakNone
		case after == clBA || after == clHY:
			b = BreakNone
		case after == clBB:
			b = BreakAllowed
		case before == clHY:
			if after == clNU || i < 2 || cls[i-2] == clSP {
				b = BreakNone
			} else {
				b = BreakAllowed
			}
		case before == clBA:
			b = BreakAllowed
		case before == clB2 || after == clB2:
			b = BreakAllowed
		case before == clPR && (after == clNU || after == clID || after == clAL):
			b = BreakNone
		case after == clPO && (before == clNU || before == clID || before == clAL):
			b = BreakNone // LB23a, LB24, LB25
		case before == clPO && after == clAL, before == clAL && after == clPR:
			b = BreakNone // LB24
		case before == clIS && after == clOP:
			b = BreakAllowed
		case before == clSY && after == clNU:
			b = BreakNone // LB25
		case before == clSY && (after == clAL || after == clID):
			b = BreakAllowed // LB31 (URLs break after slashes)
		case before == clIS && after == clNU && !(i >= 2 && cls[i-2] == clNU):
			b = BreakAllowed
		case before == clCL && runes[i-1] == '}' && (after == clAL || after == clNU):
			b = BreakAllowed
		case before == clID || after == clID:
			b = BreakAllowed
		case opt.BreakAll && (before == clAL || before == clNU) && (after == clAL || after == clNU):
			b = BreakEmergency
		default:
			b = BreakNone
		}
		// Breaks anywhere, except before closing punctuation and after
		// opening punctuation, which would start a line with ")" or ","
		// (overflow-wrap still breaks there when nothing else fits).
		if b == BreakNone && opt.Anywhere && before != clSP && after != clSP && after != clCM &&
			after != clCL && after != clEX && after != clIS && after != clNS && before != clOP {
			b = BreakEmergency
		}
		out[i] = b
	}
	out[n] = BreakAllowed
	return out
}

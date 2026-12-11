package layout

import (
	"math"
	"sort"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
)

type flexItem struct {
	box              *Box
	base, hypo       float64 // main size of content box
	minMain, maxMain float64
	outerExtra       float64 // margins+borders+paddings on the main axis
	target           float64
	frozen           bool
	laid             *Box
	cross            float64 // outer cross size
	grow, shrink     float64
	done             bool // finished on a previous page
}

func (c *Context) flexContentWidth(box *Box, outer, minimum bool) float64 {
	row := !isColumn(box.Style)
	var w float64
	for _, ch := range box.Children {
		if ch.IsAbsolutelyPositioned() {
			continue
		}
		cw := c.contentWidth(ch, true, minimum)
		if row && !minimum {
			w += cw
		} else {
			w = math.Max(w, cw)
		}
	}
	if l, ok := box.Style.Get(css.PWidth).(css.Length); ok && !l.IsPercent() {
		w = l.V - boxSizingWidthStyle(box.Style)
	}
	return adjustWidth(box, outer, w)
}

func isColumn(s *css.Style) bool {
	d := s.Kw(css.PFlexDirection)
	return d == "column" || d == "column-reverse"
}

func (c *Context) flexLayout(box *Box, bottomSpace float64, skip Skip, cb *Box, cbi cbInfo, pageIsEmpty bool, abs, fixed *absList) blockResult {
	column0 := isColumn(box.Style)
	if column0 && skip != nil && !math.IsInf(c.PageBottom, 1) {
		if definiteHeight(box, cbi) {
			return c.flexColumnPaged(box, bottomSpace, skip, cb, cbi, pageIsEmpty, abs, fixed)
		}
		return c.flexAsBlock(box, bottomSpace, skip, cbi, pageIsEmpty, abs, fixed)
	}
	if box.EstablishesBFC() {
		c.createBFC()
	}
	resolvePercentages(box, cbi.W)
	if math.IsNaN(box.W) || box.W == 0 && box.Style.IsAuto(css.PWidth) {
		box.W = specifiedWidth(box, cbi.W)
	}
	if box.IsInline || box.IsFloated() || box.IsAbsolutelyPositioned() {
		box.ML, box.MR = nanTo0(box.ML), nanTo0(box.MR)
		if math.IsNaN(box.W) {
			box.W = c.shrinkToFit(box, cbi.W-box.ML-box.MR-box.PL-box.PR-box.BL-box.BR)
		}
	} else {
		blockLevelWidth(box, cbi.W, true, cbi.Style)
	}
	box.MT, box.MB = nanTo0(box.MT), nanTo0(box.MB)
	specH := containerHeight(box, cbi)
	column := isColumn(box.Style)
	dir := box.Style.Kw(css.PFlexDirection)
	reverse := dir == "row-reverse" || dir == "column-reverse"
	wrap := box.Style.Kw(css.PFlexWrap) != "nowrap"
	wrapReverse := box.Style.Kw(css.PFlexWrap) == "wrap-reverse"

	if box.Style.Kw(css.PPosition) != "static" {
		abs = &absList{}
	}
	var children []*Box
	var items []*flexItem
	for i, ch := range box.Children {
		if ch.IsAbsolutelyPositioned() {
			ph := ch.Copy()
			ph.IsAbsPlaceholder = true
			ph.X, ph.Y = box.ContentX(), box.ContentY()
			ph.index = i
			if ch.Style.Kw(css.PPosition) == "fixed" {
				fixed.add(ph)
			} else {
				abs.add(ph)
			}
			children = append(children, ph)
			continue
		}
		if ch.RunningName != "" {
			c.addRunning(ch)
			continue
		}
		items = append(items, &flexItem{box: ch})
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].box.Style.Num(css.POrder) < items[j].box.Style.Num(css.POrder)
	})
	mainSize := box.W
	mainDefinite := true
	if column {
		mainSize = specH
		mainDefinite = !math.IsNaN(specH)
		if !mainDefinite {
			mainSize = math.Inf(1)
		}
	}
	gapMain, gapCross := 0.0, 0.0
	if l, ok := box.Style.Get(css.PColumnGap).(css.Length); ok {
		gapMain = l.Resolve(box.W)
	}
	if l, ok := box.Style.Get(css.PRowGap).(css.Length); ok {
		gapCross = l.Resolve(box.W)
	}
	if column {
		gapMain, gapCross = gapCross, gapMain
	}
	itemCB := cbInfo{W: box.W, H: specH, HAuto: math.IsNaN(specH), Style: box.Style}

	// Base sizes.
	for _, it := range items {
		b := it.box.Copy()
		resolvePercentages(b, box.W)
		b.ML, b.MR, b.MT, b.MB = nanTo0(b.ML), nanTo0(b.MR), nanTo0(b.MT), nanTo0(b.MB)
		it.box = b
		s := b.Style
		it.grow = s.Num(css.PFlexGrow)
		it.shrink = s.Num(css.PFlexShrink)
		if column {
			it.outerExtra = b.MT + b.MB + b.PT + b.PB + b.BT + b.BB
		} else {
			it.outerExtra = b.ML + b.MR + b.PL + b.PR + b.BL + b.BR
		}
		basis := math.NaN()
		if l, ok := s.Get(css.PFlexBasis).(css.Length); ok {
			if !l.IsPercent() || !column || mainDefinite {
				ref := box.W
				if column {
					ref = specH
				}
				basis = l.Resolve(ref)
				if column {
					basis -= boxSizingHeight(b)
				} else {
					basis -= boxSizingWidth(b)
				}
			}
		}
		if math.IsNaN(basis) {
			if column {
				basis = specifiedHeight(b, itemCB)
			} else {
				basis = specifiedWidth(b, box.W)
			}
		}
		contentH := math.NaN() // height of the content, when laid out
		if math.IsNaN(basis) {
			if column {
				w := c.flexItemCrossWidth(b, box)
				lb := c.layoutFlexItem(b, w, math.NaN(), itemCB)
				basis = lb.H
				contentH = lb.H
			} else {
				basis = c.maxContent(b, false)
			}
		}
		it.base = math.Max(0, basis)
		// Min/max main sizes.
		if column {
			mn, mx := minMaxHeight(b, itemCB)
			if b.Style.IsAuto(css.PMinHeight) && !isScrollContainer(b) {
				auto := contentH
				if math.IsNaN(auto) || !b.Style.IsAuto(css.PHeight) {
					auto = c.contentHeightSuggestion(b, c.flexItemCrossWidth(b, box), itemCB)
				}
				if h := specifiedHeight(b, itemCB); !math.IsNaN(h) {
					auto = math.Min(auto, h)
				}
				mn = math.Max(mn, math.Min(auto, mx))
			}
			it.minMain, it.maxMain = mn, mx
		} else {
			mn, mx := minMaxWidth(b, box.W)
			if b.Style.IsAuto(css.PMinWidth) && !isScrollContainer(b) {
				auto := c.contentSizeSuggestion(b)
				if w := specifiedWidth(b, box.W); !math.IsNaN(w) {
					auto = math.Min(auto, w)
				}
				mn = math.Min(auto, mx)
			}
			it.minMain, it.maxMain = mn, mx
		}
		it.hypo = math.Max(it.minMain, math.Min(it.maxMain, it.base))
	}

	// Lines.
	var lines [][]*flexItem
	var cur []*flexItem
	used := 0.0
	for _, it := range items {
		outer := it.hypo + it.outerExtra
		gap := 0.0
		if len(cur) > 0 {
			gap = gapMain
		}
		if wrap && len(cur) > 0 && used+gap+outer > mainSize+1e-6 {
			lines = append(lines, cur)
			cur, used = nil, 0
			gap = 0
		}
		cur = append(cur, it)
		used += gap + outer
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}

	// Resolve flexible lengths.
	for _, line := range lines {
		avail := mainSize
		if math.IsInf(avail, 1) {
			for _, it := range line {
				it.target = it.hypo
			}
			continue
		}
		resolveFlexible(line, avail-gapMain*float64(len(line)-1))
	}

	// Cross sizes.
	for _, line := range lines {
		for _, it := range line {
			if column {
				w := c.flexItemCrossWidth(it.box, box)
				it.laid = c.layoutFlexItem(it.box, w, it.target, itemCB)
				it.cross = it.laid.MarginWidth()
			} else {
				it.laid = c.layoutFlexItem(it.box, it.target, math.NaN(), itemCB)
				it.cross = it.laid.MarginHeight()
			}
		}
	}
	lineCross := make([]float64, len(lines))
	for i, line := range lines {
		for _, it := range line {
			lineCross[i] = math.Max(lineCross[i], it.cross)
		}
		if !column {
			above, below := flexBaseline(line, box)
			lineCross[i] = math.Max(lineCross[i], above+below)
		}
	}
	crossSize := 0.0
	if column {
		crossSize = box.W
	} else if !math.IsNaN(specH) {
		crossSize = specH
	} else {
		for i, lc := range lineCross {
			crossSize += lc
			if i > 0 {
				crossSize += gapCross
			}
		}
	}
	if len(lines) == 1 && (column || !math.IsNaN(specH)) {
		lineCross[0] = crossSize
	}
	// Pagination of row flex lines.
	var resume Skip
	paged := !column && !math.IsInf(c.PageBottom, 1) && !box.IsInline && !math.IsInf(bottomSpace, -1)
	if paged {
		index := map[*flexItem]int{}
		for i, it := range items {
			index[it] = i
		}
		limit := c.PageBottom - bottomSpace - box.PB - box.BB
		top := box.ContentY()
		total := 0.0
		for i, lc := range lineCross {
			total += lc
			if i > 0 {
				total += gapCross
			}
		}
		startLine := 0
		var itemSkips Skip
		if skip != nil {
			k, v := skipFirst(skip)
			for li, line := range lines {
				if index[line[0]] == k {
					startLine = li
				}
			}
			itemSkips = v
		}
		if skip != nil || top+total > limit+1e-6 {
			var keepLines [][]*flexItem
			var keepCross []float64
			y := top
			for li := startLine; li < len(lines); li++ {
				line := lines[li]
				cont := li == startLine && itemSkips != nil
				if cont {
					lineCross[li] = 0
					for _, it := range line {
						sk, has := itemSkips[index[it]]
						it.done = !has
						if it.laid != nil {
							c.unlayoutFootnotes([]*Box{it.laid})
						}
						it.laid, _ = c.layoutFlexItemPaged(it.box, it.target, itemCB, sk, !has, false, y, 0)
						it.cross = it.laid.MarginHeight()
						lineCross[li] = math.Max(lineCross[li], it.cross)
					}
				}
				lc := lineCross[li]
				if y+lc > limit+1e-6 {
					canMove := len(keepLines) > 0 || !pageIsEmpty
					if canMove && !cont && lc <= c.PageBottom-c.PageTop-bottomSpace {
						resume = Skip{index[line[0]]: nil}
						break
					}
					sks := Skip{}
					lc = 0
					for _, it := range line {
						var sk Skip
						has := true
						if cont {
							sk, has = itemSkips[index[it]]
						}
						var rs Skip
						if it.laid != nil {
							c.unlayoutFootnotes([]*Box{it.laid})
						}
						it.laid, rs = c.layoutFlexItemPaged(it.box, it.target, itemCB, sk, !has, true, y, bottomSpace+box.PB+box.BB)
						it.cross = it.laid.MarginHeight()
						lc = math.Max(lc, it.cross)
						if rs != nil {
							sks[index[it]] = rs
						}
					}
					if len(sks) > 0 {
						lc = math.Max(lc, limit-y)
						keepLines = append(keepLines, line)
						keepCross = append(keepCross, lc)
						resume = Skip{index[line[0]]: sks}
						break
					}
				}
				keepLines = append(keepLines, line)
				keepCross = append(keepCross, lc)
				y += lc + gapCross
			}
			if len(keepLines) == 0 && skip == nil && resume != nil {
				// Nothing fits: the container goes to the next
				// fragmentainer.
				for _, line := range lines {
					for _, it := range line {
						if it.laid != nil {
							c.unlayoutFootnotes([]*Box{it.laid})
						}
					}
				}
				if box.EstablishesBFC() {
					c.finishBFC(nil)
				}
				return blockResult{}
			}
			lines, lineCross = keepLines, keepCross
			crossSize = 0
			for i, lc := range lineCross {
				crossSize += lc
				if i > 0 {
					crossSize += gapCross
				}
			}
		} else {
			paged = false
		}
	}

	// align-content.
	totalCross := 0.0
	for i, lc := range lineCross {
		totalCross += lc
		if i > 0 {
			totalCross += gapCross
		}
	}
	freeCross := crossSize - totalCross
	crossStart := 0.0
	crossBetween := 0.0
	ac := box.Style.Kw(css.PAlignContent)
	if len(lines) > 1 && freeCross > 0 {
		switch ac {
		case "flex-end", "end":
			crossStart = freeCross
		case "center":
			crossStart = freeCross / 2
		case "space-between":
			crossBetween = freeCross / float64(len(lines)-1)
		case "space-around":
			crossBetween = freeCross / float64(len(lines))
			crossStart = crossBetween / 2
		case "space-evenly":
			crossBetween = freeCross / float64(len(lines)+1)
			crossStart = crossBetween
		case "normal", "stretch":
			extra := freeCross / float64(len(lines))
			for i := range lineCross {
				lineCross[i] += extra
			}
		}
	}

	// Positioning.
	cx, cy := box.ContentX(), box.ContentY()
	lineOrder := make([]int, len(lines))
	if resume != nil || skip != nil {
		crossStart, crossBetween = 0, 0
	}
	crossPos := crossStart
	for i := range lineOrder {
		lineOrder[i] = i
	}
	if wrapReverse {
		for i, j := 0, len(lineOrder)-1; i < j; i, j = i+1, j-1 {
			lineOrder[i], lineOrder[j] = lineOrder[j], lineOrder[i]
		}
	}
	mainUsed := 0.0
	for _, li := range lineOrder {
		line := lines[li]
		lc := lineCross[li]
		sumMain := 0.0
		for i, it := range line {
			if column {
				sumMain += it.laid.MarginHeight()
			} else {
				sumMain += it.laid.MarginWidth()
			}
			if i > 0 {
				sumMain += gapMain
			}
		}
		ms := mainSize
		if math.IsInf(ms, 1) {
			ms = sumMain
		}
		free := ms - sumMain
		// Auto margins on the main axis take the free space before
		// justify-content.
		if free > 0 && resume == nil && skip == nil {
			autos := 0
			for _, it := range line {
				a, b := mainAutoMargins(it.laid, column)
				if a {
					autos++
				}
				if b {
					autos++
				}
			}
			if autos > 0 {
				per := free / float64(autos)
				for _, it := range line {
					a, b := mainAutoMargins(it.laid, column)
					growMargins(it.laid, column, a, b, per)
				}
				free = 0
			}
		}
		start, between := 0.0, 0.0
		jc := box.Style.Kw(css.PJustifyContent)
		if free > 0 {
			switch jc {
			case "flex-end", "end", "right":
				start = free
			case "center":
				start = free / 2
			case "space-between":
				if len(line) > 1 {
					between = free / float64(len(line)-1)
				}
			case "space-around":
				between = free / float64(len(line))
				start = between / 2
			case "space-evenly":
				between = free / float64(len(line)+1)
				start = between
			}
		}
		if reverse && (jc == "normal" || jc == "flex-start" || jc == "start") {
			start = free
		}
		order := line
		if reverse {
			order = make([]*flexItem, len(line))
			for i := range line {
				order[i] = line[len(line)-1-i]
			}
		}
		above, below := 0.0, 0.0
		if !column {
			above, below = flexBaseline(line, box)
		}
		pos := start
		for _, it := range order {
			b := it.laid
			align := flexAlign(b, box)
			var itemCross, outerCross float64
			if column {
				outerCross = b.MarginWidth()
			} else {
				outerCross = b.MarginHeight()
			}
			itemCross = outerCross
			off := 0.0
			// Auto margins on the cross axis take the free space instead
			// of align-self.
			if ca, cb := mainAutoMargins(b, !column); (ca || cb) && lc-itemCross > 0 && resume == nil && skip == nil {
				growMargins(b, !column, ca, cb, (lc-itemCross)/float64(btoi(ca)+btoi(cb)))
				align = "flex-start"
				itemCross = lc
			}
			switch align {
			case "flex-end", "end", "self-end":
				off = lc - itemCross
			case "center":
				off = (lc - itemCross) / 2
			case "normal", "stretch":
				if column {
					if b.Style.IsAuto(css.PWidth) && math.Abs(itemCross-lc) > 1e-6 {
						w := lc - (b.ML + b.MR + b.PL + b.PR + b.BL + b.BR)
						b = c.layoutFlexItem(it.box, math.Max(0, w), it.target, itemCB)
						it.laid = b
					}
				} else if b.Style.IsAuto(css.PHeight) {
					h := lc - (b.MT + b.MB + b.PT + b.PB + b.BT + b.BB)
					// (Items with an aspect ratio take the stretched size
					// instead of the one given by their ratio.)
					if h > b.H || aspectRatio(b) > 0 {
						b.H = math.Max(0, h)
					}
				}
			}
			switch {
			case align == "baseline" && !column && wrapReverse:
				off = lc - below - itemBaseline(b)
			case align == "baseline" && !column:
				off = above - itemBaseline(b)
			case wrapReverse:
				off = lc - itemCross - off
			}
			if column {
				b.Translate(cx+crossPos+off-b.X, cy+pos-b.Y)
				pos += b.MarginHeight() + gapMain + between
			} else {
				b.Translate(cx+pos-b.X, cy+crossPos+off-b.Y)
				pos += b.MarginWidth() + gapMain + between
			}
			if it.done {
				continue
			}
			children = append(children, b)
		}
		mainUsed = math.Max(mainUsed, pos-gapMain-between)
		crossPos += lc + gapCross + crossBetween
	}
	nb := box.CopyWith(children)
	if skip != nil {
		nb.NoStartDecor = true
	}
	if paged && (resume != nil || skip != nil) {
		nb.H = math.Max(0, crossSize)
		if resume != nil {
			nb.NoEndDecor = true
			nb.MB, nb.PB, nb.BB = 0, 0, 0
		}
	} else if !math.IsNaN(specH) {
		nb.H = specH
	} else if column {
		nb.H = math.Max(0, mainUsed)
	} else {
		nb.H = math.Max(0, crossSize)
	}
	mn, mx := minMaxHeight(nb, cbi)
	nb.H = math.Max(mn, math.Min(mx, nb.H))
	c.adoptPlaceholders(nb.Children, abs, fixed)
	if box.Style.Kw(css.PPosition) != "static" {
		for _, a := range abs.boxes {
			c.absoluteLayout(a, nb, fixed)
		}
	}
	for _, ch := range nb.Children {
		relativePositioning(ch, nb.W, nb.H)
	}
	if box.EstablishesBFC() {
		c.finishBFC(nil)
	}
	np := nextPage{Break: "any", set: true}
	_, np.Page = pageValues(nb)
	// Column flex containers taller than the page are paginated as a
	// block flow, unless their height is definite: then the flex layout
	// is kept and cut into pages.
	if column && !math.IsInf(c.PageBottom, 1) && !box.IsInline && !math.IsInf(bottomSpace, -1) &&
		c.overflowsPage(bottomSpace, nb.BorderBoxY()+nb.BorderHeight()) {
		c.removePlaceholders([]*Box{nb}, abs, fixed)
		if !math.IsNaN(specH) {
			return c.flexColumnPaged(box, bottomSpace, nil, cb, cbi, pageIsEmpty, abs, fixed)
		}
		return c.flexAsBlock(box, bottomSpace, nil, cbi, pageIsEmpty, abs, fixed)
	}
	return blockResult{box: nb, next: np, resume: resume}
}

// flexBaseline returns the largest distances of the shared baseline of the
// baseline-aligned items of a row flex line to the top and bottom of their
// margin boxes (CSS Flexbox §8.3), or zeros without such items.
func flexBaseline(line []*flexItem, box *Box) (above, below float64) {
	// (Negative distances are possible: baselines can be outside of items.)
	above, below = math.Inf(-1), math.Inf(-1)
	for _, it := range line {
		if it.laid == nil || flexAlign(it.laid, box) != "baseline" {
			continue
		}
		if a, b := mainAutoMargins(it.laid, true); a || b {
			continue // auto margins take precedence
		}
		y := itemBaseline(it.laid)
		above = math.Max(above, y)
		below = math.Max(below, it.laid.MarginHeight()-y)
	}
	if math.IsInf(above, -1) {
		return 0, 0
	}
	return above, below
}

// itemBaseline returns the distance of the first baseline of a flex item to
// the top of its margin box. Items without baseline use the bottom of their
// border box.
func itemBaseline(b *Box) float64 {
	if y, ok := firstBaseline(b); ok {
		return y - b.Y
	}
	return b.MarginHeight() - b.MB
}

// isScrollContainer reports whether a box is a scroll container (its
// automatic minimum size is 0). Replaced elements are not, although the
// user agent style sheet gives images overflow: hidden (clip in HTML).
func isScrollContainer(b *Box) bool {
	ov := b.Style.Kw(css.POverflow)
	return b.Kind != KReplaced && ov != "visible" && ov != "clip"
}

// contentSizeSuggestion returns the min-content width of the content of
// a flex item, ignoring its own width and min/max-width (CSS Flexbox
// §4.5): with an auto min-width, an item is not narrower than the
// smaller of this and its specified width.
func (c *Context) contentSizeSuggestion(b *Box) float64 {
	nb := b.Copy()
	st := b.Style.Copy()
	st.Set(css.PWidth, css.Keyword("auto"))
	st.Set(css.PMinWidth, css.Keyword("auto"))
	st.Set(css.PMaxWidth, css.Keyword("none"))
	nb.Style = st
	return c.minContent(nb, false)
}

// contentHeightSuggestion is the height of the content of an item of a
// column flex container at width w, ignoring its own height and
// min/max-height.
func (c *Context) contentHeightSuggestion(b *Box, w float64, cbi cbInfo) float64 {
	nb := b.Copy()
	st := b.Style.Copy()
	st.Set(css.PHeight, css.Keyword("auto"))
	st.Set(css.PMinHeight, css.Keyword("auto"))
	st.Set(css.PMaxHeight, css.Keyword("none"))
	nb.Style = st
	return c.layoutFlexItem(nb, w, math.NaN(), cbi).H
}

// definiteHeight reports whether a box has a definite height.
func definiteHeight(box *Box, cbi cbInfo) bool {
	b := box.Copy()
	resolvePercentages(b, cbi.W)
	return !math.IsNaN(containerHeight(b, cbi))
}

// flexColumnPaged paginates a column flex container with a definite
// height taller than the page. The container is laid out whole, so that
// the alignment of the items and its absolutely positioned children are
// kept, then cut into pages: each fragment fills its page, and the items
// that do not fit move to the next fragment (an item is not broken)
// with the content after them, so the container grows by the space left
// at the page bottoms, like in WeasyPrint.
//
// skip is {first item of the fragment, by position: {offset of the
// fragment in the content of the whole container, in thousandths of px:
// nil}}.
func (c *Context) flexColumnPaged(box *Box, bottomSpace float64, skip Skip, cb *Box, cbi cbInfo, pageIsEmpty bool, abs, fixed *absList) blockResult {
	start, consumed := 0, 0.0
	if skip != nil {
		var rest Skip
		start, rest = skipFirst(skip)
		k, _ := skipFirst(rest)
		consumed = float64(k) / 1000
	}
	saved := c.saveBottom()
	c.PageBottom = math.Inf(1)
	full := c.flexLayout(box, math.Inf(-1), nil, cb, cbi, pageIsEmpty, abs, fixed).box
	c.restoreBottom(saved)
	if full == nil {
		return blockResult{}
	}
	top := full.ContentY()
	var items []*Box
	for _, ch := range full.Children {
		if !ch.IsAbsPlaceholder && !ch.IsAbsolutelyPositioned() {
			items = append(items, ch)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Y < items[j].Y })

	nb := full
	if skip != nil {
		nb.NoStartDecor = true
		nb.Translate(0, -(nb.MT + nb.BT + nb.PT))
		nb.Y += nb.MT + nb.BT + nb.PT
		nb.MT, nb.BT, nb.PT = 0, 0, 0
	}
	fragTop := nb.ContentY()
	limit := c.PageBottom - bottomSpace
	next := len(items)
	for i := start; i < len(items); i++ {
		bottom := fragTop + items[i].Y + items[i].MarginHeight() - top - consumed
		if bottom <= limit+1e-6 {
			continue
		}
		atTop := items[i].Y-top <= consumed+1e-6
		switch {
		case !atTop || i > start:
			next = i
		case skip == nil && !pageIsEmpty:
			c.removePlaceholders([]*Box{full}, abs, fixed)
			return blockResult{}
		default:
			next = i + 1 // an item taller than the page overflows it
		}
		break
	}
	remaining := full.H - consumed
	last := next == len(items) && fragTop+remaining+nb.PB+nb.BB <= limit+1e-6
	h := remaining
	nextOffset := consumed
	if !last {
		h = math.Max(0, limit-fragTop)
		nextOffset = consumed + h
		if next < len(items) {
			nextOffset = items[next].Y - top
		}
		if next == start && nextOffset <= consumed+1e-6 {
			// No progress (no room on the page): end here.
			h, last = remaining, true
		}
	}
	var children, dropped []*Box
	for _, ch := range full.Children {
		keep := false
		if ch.IsAbsPlaceholder || ch.IsAbsolutelyPositioned() {
			o := ch.Y - top
			keep = (o >= consumed || skip == nil) && (last || o < nextOffset)
		} else {
			idx := sort.Search(len(items), func(i int) bool { return items[i].Y >= ch.Y })
			for idx < len(items) && items[idx] != ch {
				idx++
			}
			keep = idx >= start && idx < next
		}
		if !keep {
			dropped = append(dropped, ch)
			continue
		}
		ch.Translate(0, fragTop-top-consumed)
		children = append(children, ch)
	}
	c.removePlaceholders(dropped, abs, fixed)
	nb.Children = children
	nb.H = h
	res := blockResult{box: nb, next: nextPage{Break: "any", set: true}}
	_, res.next.Page = pageValues(nb)
	if !last {
		nb.NoEndDecor = true
		nb.MB, nb.PB, nb.BB = 0, 0, 0
		res.resume = Skip{next: Skip{int(math.Round(nextOffset * 1000)): nil}}
	}
	return res
}

// flexAsBlock lays out a flex container as a block container, used to
// paginate column flex containers.
func (c *Context) flexAsBlock(box *Box, bottomSpace float64, skip Skip, cbi cbInfo, pageIsEmpty bool, abs, fixed *absList) blockResult {
	b := box.CopyWith(box.Children)
	b.Kind = KBlock
	b.Orig = box.Original()
	resolvePercentages(b, cbi.W)
	b.W = specifiedWidth(b, cbi.W)
	b.H = math.NaN()
	blockLevelWidth(b, cbi.W, true, cbi.Style)
	b.MT, b.MB = nanTo0(b.MT), nanTo0(b.MB)
	res := c.blockContainerLayout(b, bottomSpace, skip, pageIsEmpty, abs, fixed, nil, false, cbi)
	if res.box != nil {
		res.box.Kind = KBlock
	}
	return res
}

// layoutFlexItemPaged lays out a flex item at vertical position y, possibly
// fragmenting it at the page bottom, or as an empty continuation box.
func (c *Context) layoutFlexItemPaged(orig *Box, w float64, cbi cbInfo, skip Skip, empty, constrained bool, y, bottomSpace float64) (*Box, Skip) {
	b := orig.Copy()
	b.X, b.Y = 0, y
	b.W = w
	b.H = math.NaN()
	if empty {
		b.Children = nil
		b.H = 0
		b.NoStartDecor = true
		return b, nil
	}
	if (b.Kind != KBlock && b.Kind != KInlineBlock) || isMonolithic(b) {
		nb := c.layoutFlexItem(orig, w, math.NaN(), cbi)
		nb.Translate(0, y-nb.Y)
		return nb, nil
	}
	saved := c.saveBottom()
	bs := math.Inf(-1)
	if constrained {
		bs = bottomSpace
	} else {
		c.PageBottom = math.Inf(1)
	}
	c.createBFC()
	res := c.blockContainerLayout(b, bs, skip, true, &absList{}, &absList{}, nil, false, cbi)
	c.finishBFC(res.box)
	c.restoreBottom(saved)
	if res.box == nil {
		b.Children = nil
		b.H = 0
		rs := skip
		if rs == nil {
			rs = Skip{0: nil}
		}
		return b, rs
	}
	return res.box, res.resume
}

// flexItemCrossWidth returns the content width of an item of a column
// flex container: its width, the available width when it is stretched,
// or else its fit-content width.
func (c *Context) flexItemCrossWidth(b *Box, container *Box) float64 {
	if w := specifiedWidth(b, container.W); !math.IsNaN(w) {
		return w
	}
	avail := math.Max(0, container.W-nanTo0(b.ML)-nanTo0(b.MR)-b.PL-b.PR-b.BL-b.BR)
	// (Items with auto margins are not stretched.)
	if a := flexAlign(b, container); (a == "normal" || a == "stretch") && !b.Style.IsAuto(css.PMarginLeft) && !b.Style.IsAuto(css.PMarginRight) {
		return avail
	}
	return c.shrinkToFit(b, avail)
}

// flexAlign returns the used align-self of a flex item.
func flexAlign(b, container *Box) string {
	align := b.Style.Kw(css.PAlignSelf)
	if align == "auto" || align == "normal" {
		align = container.Style.Kw(css.PAlignItems)
	}
	return align
}

func resolveFlexible(line []*flexItem, avail float64) {
	sumHypo := 0.0
	for _, it := range line {
		sumHypo += it.hypo + it.outerExtra
	}
	growing := sumHypo < avail
	for _, it := range line {
		it.frozen = false
		it.target = it.base
		if (growing && it.grow == 0) || (!growing && it.shrink == 0) || (growing && it.base > it.hypo) || (!growing && it.base < it.hypo) {
			it.target = it.hypo
			it.frozen = true
		}
	}
	for iter := 0; iter < 10; iter++ {
		free := avail
		var unfrozen []*flexItem
		for _, it := range line {
			if it.frozen {
				free -= it.target + it.outerExtra
			} else {
				free -= it.base + it.outerExtra
				unfrozen = append(unfrozen, it)
			}
		}
		if len(unfrozen) == 0 {
			break
		}
		if growing {
			sum := 0.0
			for _, it := range unfrozen {
				sum += it.grow
			}
			if sum < 1 && sum > 0 {
				free = free * sum
			}
			for _, it := range unfrozen {
				if sum > 0 {
					it.target = it.base + free*it.grow/sum
				}
			}
		} else {
			sum := 0.0
			for _, it := range unfrozen {
				sum += it.shrink * it.base
			}
			for _, it := range unfrozen {
				if sum > 0 {
					it.target = it.base + free*it.shrink*it.base/sum
				}
			}
		}
		violation := 0.0
		for _, it := range unfrozen {
			clamped := math.Max(it.minMain, math.Min(it.maxMain, it.target))
			violation += clamped - it.target
			it.target = clamped
		}
		for _, it := range unfrozen {
			if violation == 0 || (violation > 0 && it.target == it.minMain) || (violation < 0 && it.target == it.maxMain) {
				it.frozen = true
			}
		}
		if violation == 0 {
			break
		}
	}
	for _, it := range line {
		it.target = math.Max(0, it.target)
	}
}

// layoutFlexItem lays out an item with a given content width (and
// optionally height) at (0, 0).
// adoptPlaceholders adds to abs and fixed the absolutely positioned boxes
// in laid out flex or grid items whose containing block is outside the
// items (items are laid out with lists of their own).
func (c *Context) adoptPlaceholders(items []*Box, abs, fixed *absList) {
	var walk func(b *Box, inAbsCB, inFixedCB bool)
	walk = func(b *Box, inAbsCB, inFixedCB bool) {
		for _, ch := range b.Children {
			if ch.IsAbsPlaceholder {
				if ch.Style.Kw(css.PPosition) == "fixed" {
					if !inFixedCB {
						fixed.add(ch)
					}
				} else if !inAbsCB {
					abs.add(ch)
				}
				continue
			}
			if ch.Style == nil || ch.Kind == KText || ch.Kind == KLine {
				walk(ch, inAbsCB, inFixedCB)
				continue
			}
			tr := ch.Style.Transforms() != nil || ch.Style.Filters() != nil
			walk(ch, inAbsCB || tr || ch.Style.Kw(css.PPosition) != "static", inFixedCB || tr)
		}
	}
	for _, it := range items {
		if it.IsAbsPlaceholder || it.Style == nil {
			continue
		}
		tr := it.Style.Transforms() != nil || it.Style.Filters() != nil
		walk(it, tr || it.Style.Kw(css.PPosition) != "static", tr)
	}
}

func (c *Context) layoutFlexItem(orig *Box, w, h float64, cbi cbInfo) *Box {
	b := orig.Copy()
	b.X, b.Y = 0, 0
	b.W = w
	if !math.IsNaN(h) {
		b.H = h
	} else {
		b.H = specifiedHeight(b, cbi)
	}
	saved := c.saveBottom()
	c.PageBottom = math.Inf(1)
	defer func() { c.restoreBottom(saved) }()
	switch b.Kind {
	case KReplaced:
		if math.IsNaN(b.H) {
			b.H = math.NaN()
			ww := b.W
			c.replacedWidthHeight(b, cbi)
			b.W = ww
			if r, _ := replacedRatio(b); r > 0 && b.Style.IsAuto(css.PHeight) {
				b.H = ww / r
			}
		}
		return b
	case KFlex, KGrid:
		// The flex algorithm decides the margins of the item: they are not
		// resolved again against the container (filling its line).
		ml, mr := b.ML, b.MR
		var res blockResult
		if b.Kind == KGrid {
			res = c.gridLayout(b, math.Inf(-1), nil, nil, cbi, true, &absList{}, &absList{})
		} else {
			res = c.flexLayout(b, math.Inf(-1), nil, nil, cbi, true, &absList{}, &absList{})
		}
		if res.box != nil {
			res.box.ML, res.box.MR = nanTo0(ml), nanTo0(mr)
			return res.box
		}
		return b
	case KTableWrapper:
		c.tableWrapperWidth(b, cbi)
	}
	c.createBFC()
	res := c.blockContainerLayout(b, math.Inf(-1), nil, true, &absList{}, &absList{}, nil, false, cbi)
	if res.box == nil {
		c.finishBFC(nil)
		return b
	}
	c.finishBFC(res.box)
	nb := res.box
	if !math.IsNaN(h) {
		nb.H = h
	}
	return nb
}

// mainAutoMargins reports whether the margins of b on the main axis of a
// row (or column) flex container are auto: start and end.
func mainAutoMargins(b *Box, column bool) (bool, bool) {
	if b.Style == nil {
		return false, false
	}
	if column {
		return b.Style.IsAuto(css.PMarginTop), b.Style.IsAuto(css.PMarginBottom)
	}
	return b.Style.IsAuto(css.PMarginLeft), b.Style.IsAuto(css.PMarginRight)
}

// growMargins adds d to the start and/or end margins of a laid out box
// on an axis, moving its content with its start margin.
func growMargins(b *Box, column, start, end bool, d float64) {
	if column {
		if start {
			b.MT += d
			for _, ch := range b.Children {
				ch.Translate(0, d)
			}
		}
		if end {
			b.MB += d
		}
		return
	}
	if start {
		b.ML += d
		for _, ch := range b.Children {
			ch.Translate(d, 0)
		}
	}
	if end {
		b.MR += d
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

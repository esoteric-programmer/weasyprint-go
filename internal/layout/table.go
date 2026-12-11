package layout

import (
	"math"
	"sort"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
)

type tableInfo struct {
	ncols        int
	colWidths    []float64
	spacingH     float64
	spacingV     float64
	contentWidth float64 // table content width
	minWidth     float64
	maxWidth     float64
	collapse     *collapsedBorders
	widthCB      float64
}

func tableBox(wrapper *Box) *Box {
	for _, ch := range wrapper.Children {
		if ch.Kind == KTable {
			return ch
		}
	}
	return nil
}

func isCollapsed(t *Box) bool { return t.Style.Kw(css.PBorderCollapse) == "collapse" }

// assignGrid computes GridX for cells and returns the number of columns.
func assignGrid(table *Box) int {
	ncols := 0
	for _, g := range table.Children {
		if g.Kind == KColGroup {
			n := 0
			g.GridX = ncols
			for _, col := range g.Children {
				span := col.Span
				if span < 1 {
					span = 1
				}
				col.GridX = ncols + n
				n += span
			}
			g.Span = n
			ncols += n
		}
	}
	colsFromCols := ncols
	ncols = 0
	for _, g := range table.Children {
		if g.Kind != KRowGroup {
			continue
		}
		occupied := map[[2]int]bool{}
		nrows := len(g.Children)
		for ri, row := range g.Children {
			x := 0
			for _, cell := range row.Children {
				for occupied[[2]int{ri, x}] {
					x++
				}
				cell.GridX = x
				rs := cell.Rowspan
				if rs == 0 {
					rs = nrows - ri
				}
				if rs < 1 {
					rs = 1
				}
				if ri+rs > nrows {
					rs = nrows - ri
				}
				cell.Rowspan = rs
				cs := cell.Colspan
				if cs < 1 {
					cs = 1
				}
				for dy := 0; dy < rs; dy++ {
					for dx := 0; dx < cs; dx++ {
						occupied[[2]int{ri + dy, x + dx}] = true
					}
				}
				x += cs
				if x > ncols {
					ncols = x
				}
			}
		}
	}
	if colsFromCols > ncols {
		ncols = colsFromCols
	}
	return ncols
}

func colElements(table *Box) []*Box {
	var cols []*Box
	for _, g := range table.Children {
		if g.Kind != KColGroup {
			continue
		}
		for _, col := range g.Children {
			span := col.Span
			if span < 1 {
				span = 1
			}
			for i := 0; i < span; i++ {
				cols = append(cols, col)
			}
		}
	}
	return cols
}

func (c *Context) tableInfoFor(table *Box) *tableInfo {
	orig := table.Original()
	if ti, ok := c.tableCache[orig]; ok {
		return ti
	}
	ti := &tableInfo{}
	ti.ncols = assignGrid(table)
	if isCollapsed(table) {
		ti.collapse = computeCollapsedBorders(table, ti.ncols)
		markCollapse(table, ti.collapse)
	} else if sp, ok := table.Style.Get(css.PBorderSpacing).([2]css.Length); ok {
		ti.spacingH, ti.spacingV = sp[0].V, sp[1].V
	}
	c.tableCache[orig] = ti
	return ti
}

func markCollapse(table *Box, cb *collapsedBorders) {
	table.Collapse = cb
	for _, g := range table.Children {
		for _, row := range g.Children {
			if g.Kind != KRowGroup {
				continue
			}
			for _, cell := range row.Children {
				cell.Collapse = cb
			}
		}
	}
}

// columnPreferred returns min and max widths per column.
func (c *Context) columnPreferred(table *Box, ti *tableInfo) ([]float64, []float64, []float64) {
	n := ti.ncols
	mins := make([]float64, n)
	maxs := make([]float64, n)
	pcts := make([]float64, n)
	// Column and column group widths, with their min and max widths (like
	// WeasyPrint's column_group_content_width).
	contribute := func(i int, st *css.Style) {
		w := 0.0
		if l, ok := st.Get(css.PWidth).(css.Length); ok {
			if l.Unit == "%" {
				pcts[i] = math.Max(pcts[i], l.V)
			} else {
				w = l.V
			}
		}
		if l, ok := st.Get(css.PMaxWidth).(css.Length); ok && l.Unit != "%" {
			w = math.Min(w, l.V)
		}
		if l, ok := st.Get(css.PMinWidth).(css.Length); ok && l.Unit != "%" {
			w = math.Max(w, l.V)
		}
		mins[i] = math.Max(mins[i], w)
		maxs[i] = math.Max(maxs[i], w)
	}
	for _, g := range table.Children {
		if g.Kind != KColGroup {
			continue
		}
		for _, col := range g.Children {
			for i := col.GridX; i < col.GridX+max(col.Span, 1) && i < n; i++ {
				contribute(i, g.Style)
				if !col.Anonymous {
					contribute(i, col.Style)
				}
			}
		}
	}
	type spanCell struct {
		cell     *Box
		min, max float64
	}
	var spans []spanCell
	for _, g := range table.Children {
		if g.Kind != KRowGroup {
			continue
		}
		for _, row := range g.Children {
			for _, cell := range row.Children {
				mn := c.minContent(cell, true)
				mx := c.maxContent(cell, true)
				if l, ok := cell.Style.Get(css.PWidth).(css.Length); ok && !l.IsPercent() {
					w := marginWidthOf(cell, l.V-boxSizingWidthStyle(cell.Style), true, true)
					mx = math.Max(mn, w)
					mn = math.Max(mn, 0)
				}
				if mx < mn {
					mx = mn
				}
				if cell.Colspan <= 1 {
					x := cell.GridX
					if x < n {
						mins[x] = math.Max(mins[x], mn)
						maxs[x] = math.Max(maxs[x], mx)
						if l, ok := cell.Style.Get(css.PWidth).(css.Length); ok && l.Unit == "%" {
							pcts[x] = math.Max(pcts[x], l.V)
						}
					}
				} else {
					spans = append(spans, spanCell{cell, mn, mx})
				}
			}
		}
	}
	// Distribute spanning cells.
	for _, sc := range spans {
		x0 := sc.cell.GridX
		x1 := x0 + sc.cell.Colspan
		if x1 > n {
			x1 = n
		}
		spacing := float64(x1-x0-1) * ti.spacingH
		curMin, curMax := 0.0, 0.0
		for i := x0; i < x1; i++ {
			curMin += mins[i]
			curMax += maxs[i]
		}
		if extra := sc.min - spacing - curMin; extra > 0 {
			for i := x0; i < x1; i++ {
				share := extra / float64(x1-x0)
				if curMax > 0 {
					share = extra * maxs[i] / curMax
				}
				mins[i] += share
			}
		}
		if extra := sc.max - spacing - curMax; extra > 0 {
			for i := x0; i < x1; i++ {
				share := extra / float64(x1-x0)
				if curMax > 0 {
					share = extra * maxs[i] / curMax
				}
				maxs[i] += share
			}
		}
	}
	for i := range maxs {
		if maxs[i] < mins[i] {
			maxs[i] = mins[i]
		}
	}
	return mins, maxs, pcts
}

func tableEdges(table *Box, cbW float64) float64 {
	s := table.Style
	w := s.Px(css.PPaddingLeft, cbW) + s.Px(css.PPaddingRight, cbW)
	if table.Collapse != nil {
		_, r, _, l := table.Collapse.tableBorders()
		return w + r + l
	}
	return w + s.BorderWidth(1) + s.BorderWidth(3)
}

// tablePreferredWidths returns the min- and max-content widths of a table
// wrapper.
func (c *Context) tablePreferredWidths(wrapper *Box, outer bool) (float64, float64) {
	table := tableBox(wrapper)
	if table == nil {
		return 0, 0
	}
	ti := c.tableInfoFor(table)
	mins, maxs, _ := c.columnPreferred(table, ti)
	spacing := float64(ti.ncols+1) * ti.spacingH
	if ti.ncols == 0 {
		spacing = 0
	}
	mn, mx := spacing, spacing
	for i := range mins {
		mn += mins[i]
		mx += maxs[i]
	}
	edges := tableEdges(table, 0)
	mn += edges
	mx += edges
	if l, ok := table.Style.Get(css.PWidth).(css.Length); ok && !l.IsPercent() {
		w := l.V
		if table.Style.Kw(css.PBoxSizing) != "border-box" {
			w += edges
		}
		mn = math.Max(mn, w)
		mx = math.Max(mn, w)
	}
	for _, ch := range wrapper.Children {
		if ch.Kind == KCaption {
			mn = math.Max(mn, c.minContent(ch, true))
		}
	}
	if outer {
		mn = marginWidthOf(wrapper, mn, true, true)
		mx = marginWidthOf(wrapper, mx, true, true)
	}
	return mn, mx
}

// tableWrapperWidth sets the wrapper width from the table width.
func (c *Context) tableWrapperWidth(wrapper *Box, cbi cbInfo) {
	table := tableBox(wrapper)
	if table == nil {
		return
	}
	ti := c.tableInfoFor(table)
	resolvePercentages(table, cbi.W)
	edges := table.PL + table.PR + table.BL + table.BR
	mins, maxs, pcts := c.columnPreferred(table, ti)
	n := ti.ncols
	spacing := 0.0
	if n > 0 {
		spacing = float64(n+1) * ti.spacingH
	}
	sumMin, sumMax := 0.0, 0.0
	for i := range mins {
		sumMin += mins[i]
		sumMax += maxs[i]
	}
	tableMin := sumMin + spacing
	tableMax := sumMax + spacing
	ml := nanTo0(wrapper.ML)
	mr := nanTo0(wrapper.MR)
	if wrapper.Style != nil {
		if v, ok := lengthOrAuto(wrapper.Style, css.PMarginLeft, cbi.W); ok {
			ml = v
		} else {
			ml = 0
		}
		if v, ok := lengthOrAuto(wrapper.Style, css.PMarginRight, cbi.W); ok {
			mr = v
		} else {
			mr = 0
		}
	}
	avail := cbi.W - ml - mr - edges
	var width float64
	specified, isSpecified := lengthOrAuto(table.Style, css.PWidth, cbi.W)
	if isSpecified && table.Style.Kw(css.PBoxSizing) == "border-box" {
		specified -= edges
	}
	fixedLayout := table.Style.Kw(css.PTableLayout) == "fixed" && isSpecified
	if fixedLayout {
		width = math.Max(specified, 0)
		ti.colWidths = c.fixedColumns(table, ti, width-spacing)
		sum := 0.0
		for _, w := range ti.colWidths {
			sum += w
		}
		width = math.Max(width, sum+spacing)
	} else {
		if isSpecified {
			width = math.Max(specified, tableMin)
		} else {
			width = math.Max(tableMin, math.Min(avail, tableMax))
			// Percentage columns may require a larger table.
			totalPct := 0.0
			for _, p := range pcts {
				totalPct += p
			}
			if totalPct > 0 && totalPct < 100 {
				nonPct := 0.0
				for i := range maxs {
					if pcts[i] == 0 {
						nonPct += maxs[i]
					}
				}
				need := nonPct / (1 - totalPct/100)
				for i := range maxs {
					if pcts[i] > 0 {
						need = math.Max(need, maxs[i]*100/pcts[i])
					}
				}
				width = math.Max(width, math.Min(avail, need+spacing))
			}
		}
		ti.colWidths = distributeColumns(width-spacing, mins, maxs, pcts)
	}
	ti.contentWidth = width
	ti.widthCB = cbi.W
	ti.minWidth, ti.maxWidth = tableMin, tableMax
	wrapper.W = width + edges
}

func (c *Context) fixedColumns(table *Box, ti *tableInfo, avail float64) []float64 {
	n := ti.ncols
	widths := make([]float64, n)
	set := make([]bool, n)
	for i, col := range colElements(table) {
		if i >= n {
			break
		}
		if v, ok := lengthOrAuto(col.Style, css.PWidth, avail); ok {
			widths[i] = v
			set[i] = true
		}
	}
	// First row cells.
	for _, g := range table.Children {
		if g.Kind != KRowGroup || len(g.Children) == 0 {
			continue
		}
		for _, cell := range g.Children[0].Children {
			if v, ok := lengthOrAuto(cell.Style, css.PWidth, avail); ok {
				w := marginWidthOf(cell, v-boxSizingWidthStyle(cell.Style), true, true)
				cs := cell.Colspan
				if cs < 1 {
					cs = 1
				}
				for i := cell.GridX; i < cell.GridX+cs && i < n; i++ {
					if !set[i] {
						widths[i] = w / float64(cs)
						set[i] = true
					}
				}
			}
		}
		break
	}
	used := 0.0
	unset := 0
	for i := range widths {
		if set[i] {
			used += widths[i]
		} else {
			unset++
		}
	}
	if unset > 0 {
		each := math.Max(0, avail-used) / float64(unset)
		for i := range widths {
			if !set[i] {
				widths[i] = each
			}
		}
	} else if used < avail && used > 0 {
		for i := range widths {
			widths[i] += (avail - used) * widths[i] / used
		}
	}
	return widths
}

// distributeColumns distributes width among columns.
func distributeColumns(width float64, mins, maxs, pcts []float64) []float64 {
	n := len(mins)
	out := make([]float64, n)
	if n == 0 {
		return out
	}
	sumMin, sumMax := 0.0, 0.0
	for i := range mins {
		sumMin += mins[i]
		sumMax += maxs[i]
	}
	// Percentage columns first.
	pctUsed := 0.0
	hasPct := false
	for i := range pcts {
		if pcts[i] > 0 {
			hasPct = true
		}
	}
	if hasPct {
		rest := width
		for i := range out {
			if pcts[i] > 0 {
				out[i] = math.Max(mins[i], pcts[i]*width/100)
				pctUsed += out[i]
			}
		}
		rest = width - pctUsed
		var amins, amaxs []float64
		var idx []int
		for i := range out {
			if pcts[i] == 0 {
				amins = append(amins, mins[i])
				amaxs = append(amaxs, maxs[i])
				idx = append(idx, i)
			}
		}
		if len(idx) == 0 {
			// Scale percentage columns to fill the width.
			if pctUsed > 0 && pctUsed != width {
				for i := range out {
					out[i] = out[i] * width / pctUsed
				}
			}
			return out
		}
		sub := distributeColumns(math.Max(rest, 0), amins, amaxs, make([]float64, len(idx)))
		for j, i := range idx {
			out[i] = sub[j]
		}
		return out
	}
	switch {
	case width >= sumMax:
		extra := width - sumMax
		if sumMax > 0 {
			for i := range out {
				out[i] = maxs[i] + extra*maxs[i]/sumMax
			}
		} else {
			for i := range out {
				out[i] = width / float64(n)
			}
		}
	case width <= sumMin:
		copy(out, mins)
	default:
		d := sumMax - sumMin
		for i := range out {
			if d > 0 {
				out[i] = mins[i] + (width-sumMin)*(maxs[i]-mins[i])/d
			} else {
				out[i] = mins[i]
			}
		}
	}
	return out
}

// tableLayout lays out a table box (inside its wrapper).
func (c *Context) tableLayout(table *Box, bottomSpace float64, skip Skip, wrapper *Box, cbi cbInfo, pageIsEmpty bool, abs, fixed *absList) blockResult {
	ti := c.tableInfoFor(table)
	resolvePercentages(table, cbi.W)
	table.ML, table.MR, table.MT, table.MB = 0, 0, 0, 0
	if ti.colWidths == nil {
		c.tableWrapperWidth(wrapper, cbi)
	}
	table.W = ti.contentWidth
	table.ColumnWidths = ti.colWidths
	// Column positions.
	positions := make([]float64, ti.ncols)
	x := table.ContentX() + ti.spacingH
	rtl := table.Style.Kw(css.PDirection) == "rtl"
	if rtl {
		x = table.ContentX() + table.W - ti.spacingH
		for i, w := range ti.colWidths {
			x -= w
			positions[i] = x
			x -= ti.spacingH
		}
	} else {
		for i, w := range ti.colWidths {
			positions[i] = x
			x += w + ti.spacingH
		}
	}
	table.ColumnPositions = positions
	isStart := skip == nil
	// Like WeasyPrint, tables with a repeated header or footer keep their
	// top or bottom decoration when they are split.
	hasHeader, hasFooter := false, false
	for _, g := range table.Children {
		if g.Kind == KRowGroup && g.IsHeader {
			hasHeader = true
		}
		if g.Kind == KRowGroup && g.IsFooter {
			hasFooter = true
		}
	}
	if !isStart && !hasHeader {
		table.BT, table.PT = 0, 0
	}
	startGroup, groupSkip := 0, Skip(nil)
	if !isStart {
		startGroup, groupSkip = skipFirst(skip)
	}
	if !isStart && ti.collapse != nil && !hasHeader && startGroup < len(table.Children) {
		// Like WeasyPrint: with collapsed borders, a continued table
		// without header and split cells starts with half the border
		// above its first row.
		rowIdx, cellSkip := skipFirst(groupSkip)
		if g := table.Children[startGroup]; cellSkip == nil && rowIdx < len(g.Children) {
			row := g.Children[rowIdx]
			r, ok := ti.collapse.rowIndex[row.Original()]
			if !ok {
				r, ok = ti.collapse.rowIndex[row]
			}
			if ok && r < len(ti.collapse.horizontal) {
				w := 0.0
				for _, b := range ti.collapse.horizontal[r] {
					w = math.Max(w, ti.collapse.width(b))
				}
				table.BT = w / 2
			}
		}
	}
	posY := table.ContentY()
	// The spacing before the first row is not repeated on continuation
	// fragments (WeasyPrint slices it with the top border).
	if ti.spacingV > 0 && isStart {
		posY += ti.spacingV
	}
	var header, footer *Box
	for _, g := range table.Children {
		if g.Kind == KRowGroup && g.IsHeader {
			header = g
		}
		if g.Kind == KRowGroup && g.IsFooter {
			footer = g
		}
	}
	var newChildren []*Box
	// Column groups are kept for backgrounds.
	var colGroups []*Box
	for _, g := range table.Children {
		if g.Kind == KColGroup {
			cols := make([]*Box, len(g.Children))
			for i, col := range g.Children {
				cols[i] = col.CopyWith(nil)
			}
			ng := g.CopyWith(cols)
			newChildren = append(newChildren, ng)
			colGroups = append(colGroups, ng)
		}
	}
	initialPosY := posY
	// Repeated header.
	if header != nil && !isStart && table.Children[startGroup] != header {
		hg, h := c.layoutRowGroup(header, table, ti, posY, nil, math.Inf(-1), true, abs, fixed)
		if hg != nil {
			newChildren = append(newChildren, hg)
			posY += h
		}
	}
	// Footer height to reserve.
	footerH := 0.0
	var footerBox *Box
	if footer != nil {
		fb, h := c.layoutRowGroup(footer, table, ti, 0, nil, math.Inf(-1), true, abs, fixed)
		footerBox = fb
		footerH = h
		if fb != nil {
			c.removePlaceholders([]*Box{fb}, abs, fixed)
		}
	}
	var resume Skip
	rowsOnPage := 0
	for gi := startGroup; gi < len(table.Children); gi++ {
		g := table.Children[gi]
		if g.Kind != KRowGroup || g == footer {
			continue
		}
		var gs Skip
		if gi == startGroup {
			gs = groupSkip
		}
		// The bottom border-spacing, padding and border of the table are
		// not reserved: they are sliced off when the table breaks, as in
		// WeasyPrint (rows check their own spacing below).
		bs := bottomSpace
		if g != footer && footerH > 0 {
			bs += footerH
		}
		ng, h, rs, nrows := c.layoutRowGroupPaged(g, table, ti, posY, gs, bs, pageIsEmpty && rowsOnPage == 0, abs, fixed)
		if ng != nil {
			newChildren = append(newChildren, ng)
			posY += h
			rowsOnPage += nrows
		}
		if rs != nil || ng == nil {
			if ng == nil && rowsOnPage == 0 && !pageIsEmpty {
				// Nothing fits: move the whole table.
				c.removePlaceholders(newChildren, abs, fixed)
				return blockResult{next: nextPage{Break: "any"}}
			}
			if rs != nil {
				resume = Skip{gi: rs}
			} else {
				resume = Skip{gi: nil}
			}
			break
		}
	}
	if footerBox != nil {
		fb, h := c.layoutRowGroup(footer, table, ti, posY, nil, math.Inf(-1), true, abs, fixed)
		if fb != nil {
			newChildren = append(newChildren, fb)
			posY += h
		}
	}
	// Columns and column groups span the rows of this fragment (their
	// backgrounds are painted under the cells originating in them).
	colsH := posY - initialPosY
	if len(newChildren) > len(colGroups) {
		colsH -= ti.spacingV
	}
	placeColumns(colGroups, positions, ti.colWidths, initialPosY, math.Max(0, colsH))
	nt := table.CopyWith(newChildren)
	nt.NoStartDecor = (!isStart && !hasHeader) || table.NoStartDecor
	nt.Collapse = ti.collapse
	if resume != nil && !hasFooter {
		nt.NoEndDecor = true
		nt.PB, nt.BB = 0, 0
	}
	contentH := posY - nt.ContentY()
	if h, ok := lengthOrAuto(table.Style, css.PHeight, cbi.H); ok && !(cbi.HAuto && isPercentStyle(table.Style, css.PHeight)) {
		h -= boxSizingHeight(nt)
		contentH = math.Max(contentH, h)
	}
	nt.H = contentH
	np := nextPage{Break: "any"}
	_, np.Page = pageValues(nt)
	np.set = true
	return blockResult{box: nt, resume: resume, next: np}
}

// placeColumns sets the geometry of column groups and columns: each covers
// the grid columns it spans (GridX and Span are set by assignGrid).
func placeColumns(groups []*Box, positions, widths []float64, y, h float64) {
	place := func(b *Box, gx, span int) {
		b.MT, b.MR, b.MB, b.ML = 0, 0, 0, 0
		b.PT, b.PR, b.PB, b.PL = 0, 0, 0, 0
		b.BT, b.BR, b.BB, b.BL = 0, 0, 0, 0
		b.Y, b.H = y, h
		x0, x1 := math.Inf(1), math.Inf(-1)
		for i := gx; i < gx+span && i < len(positions); i++ {
			x0 = math.Min(x0, positions[i])
			x1 = math.Max(x1, positions[i]+widths[i])
		}
		if x1 < x0 {
			// Extra columns without cells.
			b.X, b.Y, b.W, b.H = 0, 0, 0, 0
			return
		}
		b.X, b.W = x0, x1-x0
	}
	for _, g := range groups {
		for _, col := range g.Children {
			place(col, col.GridX, max(col.Span, 1))
		}
		place(g, g.GridX, g.Span)
	}
}

func isPercentStyle(s *css.Style, id css.PropID) bool {
	l, ok := s.Get(id).(css.Length)
	return ok && l.IsPercent()
}

// layoutRowGroup lays out a whole row group without page breaks.
func (c *Context) layoutRowGroup(g, table *Box, ti *tableInfo, y float64, skip Skip, bottomSpace float64, empty bool, abs, fixed *absList) (*Box, float64) {
	saved := c.saveBottom()
	c.PageBottom = math.Inf(1)
	ng, h, _, _ := c.layoutRowGroupPaged(g, table, ti, y, skip, math.Inf(-1), true, abs, fixed)
	c.restoreBottom(saved)
	return ng, h
}

// layoutRowGroupPaged lays out rows of a group until the page is full.
// It returns the new group, its height (including vertical spacing after
// each row), the resume skip and the number of rows laid out.
func (c *Context) layoutRowGroupPaged(g, table *Box, ti *tableInfo, y float64, skip Skip, bottomSpace float64, pageIsEmpty bool, abs, fixed *absList) (*Box, float64, Skip, int) {
	ng := g.CopyWith(nil)
	resolvePercentages(ng, table.W)
	ng.MT, ng.MB, ng.ML, ng.MR = 0, 0, 0, 0
	// Groups and rows span the columns, without the outer border spacing
	// (like WeasyPrint): their backgrounds are positioned in this area.
	ng.X = table.ContentX() + ti.spacingH
	ng.Y = y
	ng.W = math.Max(0, table.W-2*ti.spacingH)
	start := 0
	var rowSkip Skip
	if skip != nil {
		start, rowSkip = skipFirst(skip)
		ng.NoStartDecor = true
	}
	rows := g.Children
	n := len(rows)
	heights := make([]float64, n)
	type laid struct {
		row   *Box
		cells []*Box
	}
	var out []laid
	posY := y
	var resume Skip
	// Avoid breaking inside groups with break-inside: avoid.
	for ri := start; ri < n; ri++ {
		row := rows[ri]
		nr := row.CopyWith(nil)
		resolvePercentages(nr, table.W)
		nr.MT, nr.MB, nr.ML, nr.MR = 0, 0, 0, 0
		nr.X = ng.X
		nr.Y = posY
		nr.W = ng.W
		var cells []*Box
		rowH := 0.0
		if v, ok := lengthOrAuto(row.Style, css.PHeight, 0); ok && !isPercentStyle(row.Style, css.PHeight) {
			rowH = v
		}
		continuing := ri == start && rowSkip != nil
		// Like WeasyPrint, split cells continued below a repeated header
		// start after the collapsed bottom border of the header.
		cellY := posY
		if continuing && ti.collapse != nil {
			cellY += collapsedHeaderBottom(table, ti.collapse)
		}
		for ci, cell := range row.Children {
			var nc *Box
			if continuing {
				cs, has := rowSkip[ci]
				nc, _ = c.layoutCellPagedInf(cell, table, ti, cellY, cs, !has, abs, fixed)
			} else {
				nc = c.layoutCell(cell, table, ti, posY, abs, fixed)
			}
			cells = append(cells, nc)
			if cell.Rowspan <= 1 {
				rowH = math.Max(rowH, nc.Y-posY+nc.BorderHeight())
			}
		}
		if continuing {
			nr.NoStartDecor = true
		}
		heights[ri] = rowH
		// Rowspan cells ending in this row.
		for _, l := range out {
			for _, cl := range l.cells {
				startRow := indexOfRow(rows, l.row.Original())
				if startRow+cl.Rowspan-1 == ri {
					sum := 0.0
					for k := startRow; k <= ri; k++ {
						if k == ri {
							sum += rowH
						} else {
							sum += heights[k] + ti.spacingV
						}
					}
					if cl.BorderHeight() > sum {
						heights[ri] += cl.BorderHeight() - sum
					}
				}
			}
		}
		for _, cl := range cells {
			if cl.Rowspan > 1 && cl.Rowspan == 1+0 {
			}
		}
		rowH = heights[ri]
		// Page break check.
		if c.overflowsPage(bottomSpace, posY+rowH+ti.spacingV) {
			canMove := len(out) > 0 || !pageIsEmpty
			avoid := row.Style.Kw(css.PBreakInside) != "auto"
			for _, cell := range row.Children {
				if cell.Style.Kw(css.PBreakInside) != "auto" {
					avoid = true
				}
			}
			// Like WeasyPrint, rows that overflow are split, unless they
			// avoid breaks inside them.
			if canMove && avoid {
				c.removePlaceholders(cells, abs, fixed)
				if len(out) == 0 {
					return nil, 0, nil, 0
				}
				if continuing {
					resume = Skip{ri: rowSkip}
				} else {
					resume = Skip{ri: nil}
				}
				break
			}
			if !math.IsInf(c.PageBottom, 1) {
				// Split the row: fragment each cell at the page bottom.
				cellSkips := Skip{}
				c.removePlaceholders(cells, abs, fixed)
				cells = cells[:0]
				for ci, cell := range row.Children {
					var cs Skip
					has := true
					if continuing {
						cs, has = rowSkip[ci]
					}
					c.cellPageNotEmpty = len(out) > 0
					nc, rs := c.layoutCellPaged(cell, table, ti, cellY, cs, true, !has, bottomSpace, abs, fixed)
					c.cellPageNotEmpty = false
					cells = append(cells, nc)
					if rs != nil {
						cellSkips[ci] = rs
						// A broken cell fills the page: no vertical
						// alignment.
						nc.CellBroken = true
					}
				}
				unbroken := 0.0
				for _, nc := range cells {
					unbroken = math.Max(unbroken, nc.BorderHeight())
				}
				// (Moving helps when rows precede, or when the row fits on
				// a fresh page; repeated headers stay above it anyway.)
				helps := len(out) > 0 || rowH <= c.PageBottom-c.PageTop-bottomSpace
				if canMove && helps && (allCellsEmpty(cells) || (len(cellSkips) == 0 && c.overflowsPage(bottomSpace, posY+unbroken+ti.spacingV))) {
					// No cell content fits: move the row.
					c.removePlaceholders(cells, abs, fixed)
					if len(out) == 0 {
						return nil, 0, nil, 0
					}
					if continuing {
						resume = Skip{ri: rowSkip}
					} else {
						resume = Skip{ri: nil}
					}
					break
				}
				if len(cellSkips) > 0 {
					// Like WeasyPrint, all the cells of a split row lose
					// their bottom decoration.
					for _, nc := range cells {
						if !nc.NoEndDecor {
							nc.NoEndDecor = true
							nc.BB, nc.PB = 0, 0
						}
					}
					rowH = math.Max(0, c.PageBottom-bottomSpace-posY)
					heights[ri] = rowH
					nr.H = rowH
					nr.NoEndDecor = true
					out = append(out, laid{nr, cells})
					// No spacing after a broken row.
					posY += rowH
					resume = Skip{ri: cellSkips}
					break
				}
				rowH = 0
				for _, nc := range cells {
					rowH = math.Max(rowH, nc.BorderHeight())
				}
				heights[ri] = rowH
			}
		}
		nr.H = rowH
		out = append(out, laid{nr, cells})
		posY += rowH + ti.spacingV
		if ri+1 < n && c.forceBreak(blockLevelPageBreak(row, rows[ri+1])) {
			resume = Skip{ri + 1: nil}
			break
		}
	}
	// Baseline alignment of cells in each row (with the cell heights
	// before they are stretched to the row height, like WeasyPrint).
	for _, l := range out {
		alignBaselines(l.cells)
	}
	// Final heights and vertical alignment of cells.
	for li, l := range out {
		ri := indexOfRow(rows, l.row.Original())
		l.row.H = heights[ri]
		for _, cl := range l.cells {
			span := cl.Rowspan
			if span < 1 {
				span = 1
			}
			h := 0.0
			for k := 0; k < span && li+k < len(out); k++ {
				rk := indexOfRow(rows, out[li+k].row.Original())
				h += heights[rk]
				if k > 0 {
					h += ti.spacingV
				}
			}
			c.finishCell(cl, h, l.cells)
		}
		l.row.Children = l.cells
		ng.Children = append(ng.Children, l.row)
	}
	total := posY - y
	ng.H = math.Max(0, total-ti.spacingV)
	if resume != nil {
		ng.NoEndDecor = true
	}
	return ng, total, resume, len(out)
}

func indexOfRow(rows []*Box, r *Box) int {
	for i, x := range rows {
		if x == r || x.Original() == r {
			return i
		}
	}
	return 0
}

func (c *Context) layoutCell(cell, table *Box, ti *tableInfo, y float64, abs, fixed *absList) *Box {
	nc, _ := c.layoutCellPaged(cell, table, ti, y, nil, false, false, 0, abs, fixed)
	return nc
}

// layoutCellPaged lays out a cell. If constrained, the cell content is
// fragmented at the page bottom and the resume skip is returned. If empty,
// the cell is a continuation whose content is already finished. The
// absolutely positioned descendants whose containing block is outside the
// table go to abs and fixed.
func (c *Context) layoutCellPaged(cell, table *Box, ti *tableInfo, y float64, skip Skip, constrained, empty bool, bottomSpace float64, abs, fixed *absList) (*Box, Skip) {
	nc := cell.Copy()
	resolvePercentages(nc, table.W)
	nc.MT, nc.MB, nc.ML, nc.MR = 0, 0, 0, 0
	x0 := cell.GridX
	cs := cell.Colspan
	if cs < 1 {
		cs = 1
	}
	w := 0.0
	for i := x0; i < x0+cs && i < len(ti.colWidths); i++ {
		w += ti.colWidths[i]
	}
	w += float64(cs-1) * ti.spacingH
	x := table.ContentX()
	if x0 < len(table.ColumnPositions) {
		x = table.ColumnPositions[x0]
		if table.Style.Kw(css.PDirection) == "rtl" {
			last := x0 + cs - 1
			if last < len(table.ColumnPositions) {
				x = table.ColumnPositions[last]
			}
		}
	}
	nc.X, nc.Y = x, y
	// Columns narrower than the padding of their cells (fixed layout) give
	// cells with the column width: the padding shrinks.
	if excess := nc.PL + nc.PR + nc.BL + nc.BR - w; excess > 0 && w >= nc.BL+nc.BR {
		d := math.Min(excess, nc.PR)
		nc.PR -= d
		nc.PL -= excess - d
	}
	nc.W = math.Max(0, w-nc.PL-nc.PR-nc.BL-nc.BR)
	nc.H = math.NaN()
	if empty {
		nc.Children = nil
		nc.NoStartDecor = true
		nc.BT, nc.PT = 0, 0
		nc.H = 0
		nc.CellEmpty = true
		return nc, nil
	}
	saved := c.saveBottom()
	bs := math.Inf(-1)
	if constrained {
		// The bottom decoration of a cell is sliced off at a break.
		bs = bottomSpace
	} else {
		c.PageBottom = math.Inf(1)
	}
	c.createBFC()
	// (Like WeasyPrint, the content of cells split below other rows is
	// not forced on the page: the cell is empty when nothing fits.)
	res := c.blockContainerLayout(nc, bs, skip, !(constrained && c.cellPageNotEmpty), abs, fixed, nil, false, cbInfo{W: table.W, HAuto: true, Style: table.Style})
	c.finishBFC(res.box)
	c.restoreBottom(saved)
	out := res.box
	resume := res.resume
	if out == nil {
		out = nc
		out.Children = nil
		out.H = 0
		resume = skip
		if resume == nil {
			resume = Skip{0: nil}
		}
	}
	if skip != nil {
		out.NoStartDecor = true
	}
	if !constrained || resume == nil {
		if v, ok := lengthOrAuto(cell.Style, css.PHeight, 0); ok && !isPercentStyle(cell.Style, css.PHeight) {
			v -= boxSizingHeight(out)
			if v > out.H {
				out.H = v
			}
		}
	}
	if resume != nil {
		out.NoEndDecor = true
	}
	out.CellEmpty = cellIsEmpty(out)
	return out, resume
}

func cellIsEmpty(b *Box) bool {
	for _, ch := range b.Children {
		if ch.IsAbsPlaceholder {
			continue
		}
		if ch.Kind == KLine {
			if !isPhantomLine(ch) {
				return false
			}
			continue
		}
		return false
	}
	return true
}

// finishCell sets the cell height to fill its rows and applies
// vertical-align.
func (c *Context) finishCell(cell *Box, rowsHeight float64, siblings []*Box) {
	contentH := 0.0
	for _, ch := range cell.Children {
		if ch.IsAbsPlaceholder || ch.IsFloated() {
			continue
		}
		if b := ch.Y + ch.MarginHeight() - cell.ContentY(); b > contentH {
			contentH = b
		}
	}
	newH := rowsHeight - cell.PT - cell.PB - cell.BT - cell.BB
	extra := newH - contentH
	cell.H = math.Max(newH, cell.H)
	if extra <= 0 || cell.CellBroken {
		return
	}
	var dy float64
	switch cell.Style.Kw(css.PVerticalAlign) {
	case "middle":
		dy = extra / 2
	case "bottom":
		dy = extra
	default:
		return
	}
	for _, ch := range cell.Children {
		ch.Translate(0, dy)
	}
}

func alignBaselines(cells []*Box) {
	var baseline float64
	var aligned []*Box
	var bls []float64
	for _, cl := range cells {
		va := cl.Style.Kw(css.PVerticalAlign)
		if va != "baseline" && va != "" && va != "sub" && va != "super" && va != "text-top" && va != "text-bottom" {
			if _, isLen := cl.Style.Get(css.PVerticalAlign).(css.Length); !isLen {
				continue
			}
		}
		if cl.Rowspan > 1 {
			continue
		}
		bl, ok := firstBaseline(cl)
		if !ok {
			bl = cl.ContentY() + cl.H
		}
		aligned = append(aligned, cl)
		bls = append(bls, bl)
		if bl > baseline {
			baseline = bl
		}
	}
	for i, cl := range aligned {
		dy := baseline - bls[i]
		if dy <= 0 {
			continue
		}
		for _, ch := range cl.Children {
			ch.Translate(0, dy)
		}
		// Grow the cell content if needed (the row height already covers it
		// in common cases).
		bottom := 0.0
		for _, ch := range cl.Children {
			if b := ch.Y + ch.MarginHeight(); b > bottom {
				bottom = b
			}
		}
		if bottom > cl.ContentY()+cl.H {
			cl.H = bottom - cl.ContentY()
		}
	}
}

// ---------------------------------------------------------------- collapsed borders

type borderSpec struct {
	width float64
	style string
	color css.Color
	prio  int // source priority: cell 5, row 4, row group 3, column 2, column group 1, table 0
}

var styleScore = map[string]int{
	"hidden": 10, "double": 9, "solid": 8, "dashed": 7, "dotted": 6,
	"ridge": 5, "outset": 4, "groove": 3, "inset": 2, "none": 0,
}

func better(a, b borderSpec) bool {
	if b.style == "hidden" {
		return false
	}
	if a.style == "hidden" {
		return true
	}
	if a.style == "none" {
		return false
	}
	if b.style == "none" {
		return true
	}
	if a.width != b.width {
		return a.width > b.width
	}
	if styleScore[a.style] != styleScore[b.style] {
		return styleScore[a.style] > styleScore[b.style]
	}
	return a.prio > b.prio
}

type collapsedBorders struct {
	nrows, ncols int
	// horizontal[r][c]: border above row r (r in 0..nrows) for column c.
	horizontal [][]borderSpec
	// vertical[r][c]: border left of column c (c in 0..ncols) for row r.
	vertical [][]borderSpec
	cellPos  map[*Box][2]int // cell → (global row, col)
	rowIndex map[*Box]int
	rtl      bool
}

func sideSpec(s *css.Style, side int, prio int) borderSpec {
	st := s.BorderStyle(side)
	w := s.BorderWidth(side)
	if st == "none" || st == "hidden" {
		w = 0
	}
	return borderSpec{width: w, style: st, color: s.BorderColor(side), prio: prio}
}

func computeCollapsedBorders(table *Box, ncols int) *collapsedBorders {
	cb := &collapsedBorders{ncols: ncols, cellPos: map[*Box][2]int{}, rowIndex: map[*Box]int{}}
	// The grid is in logical order: in right-to-left tables, the start
	// of the rows is their right side.
	cb.rtl = table.Style.Kw(css.PDirection) == "rtl"
	startSide, endSide := 3, 1
	if cb.rtl {
		startSide, endSide = 1, 3
	}
	type rowInfo struct {
		row   *Box
		group *Box
	}
	var rows []rowInfo
	for _, g := range table.Children {
		if g.Kind != KRowGroup {
			continue
		}
		for _, r := range g.Children {
			rows = append(rows, rowInfo{r, g})
		}
	}
	nr := len(rows)
	cb.nrows = nr
	cb.horizontal = make([][]borderSpec, nr+1)
	for i := range cb.horizontal {
		cb.horizontal[i] = make([]borderSpec, ncols)
	}
	cb.vertical = make([][]borderSpec, nr)
	for i := range cb.vertical {
		cb.vertical[i] = make([]borderSpec, ncols+1)
	}
	set := func(cur *borderSpec, b borderSpec) {
		if better(b, *cur) || (cur.style == "" && b.style != "") {
			*cur = b
		}
	}
	// Table borders on the outside.
	ts := table.Style
	for c := 0; c < ncols; c++ {
		set(&cb.horizontal[0][c], sideSpec(ts, 0, 0))
		set(&cb.horizontal[nr][c], sideSpec(ts, 2, 0))
	}
	for r := 0; r < nr; r++ {
		set(&cb.vertical[r][0], sideSpec(ts, startSide, 0))
		set(&cb.vertical[r][ncols], sideSpec(ts, endSide, 0))
	}
	// Column groups, then columns (GridX and Span set by assignGrid).
	edges := func(st *css.Style, gx, span, prio int) {
		if gx >= ncols || span < 1 {
			return
		}
		end := min(gx+span, ncols)
		for r := 0; r < nr; r++ {
			set(&cb.vertical[r][gx], sideSpec(st, startSide, prio))
			set(&cb.vertical[r][end], sideSpec(st, endSide, prio))
		}
		for c := gx; c < end; c++ {
			set(&cb.horizontal[0][c], sideSpec(st, 0, prio))
			set(&cb.horizontal[nr][c], sideSpec(st, 2, prio))
		}
	}
	for _, g := range table.Children {
		if g.Kind == KColGroup {
			edges(g.Style, g.GridX, g.Span, 1)
		}
	}
	for _, g := range table.Children {
		if g.Kind != KColGroup {
			continue
		}
		for _, col := range g.Children {
			if !col.Anonymous {
				edges(col.Style, col.GridX, max(col.Span, 1), 2)
			}
		}
	}
	// Row groups and rows.
	ri := 0
	for _, g := range table.Children {
		if g.Kind != KRowGroup || len(g.Children) == 0 {
			continue
		}
		first, last := ri, ri+len(g.Children)-1
		for c := 0; c < ncols; c++ {
			set(&cb.horizontal[first][c], sideSpec(g.Style, 0, 3))
			set(&cb.horizontal[last+1][c], sideSpec(g.Style, 2, 3))
		}
		for r := first; r <= last; r++ {
			set(&cb.vertical[r][0], sideSpec(g.Style, startSide, 3))
			set(&cb.vertical[r][ncols], sideSpec(g.Style, endSide, 3))
		}
		for _, row := range g.Children {
			cb.rowIndex[row] = ri
			for c := 0; c < ncols; c++ {
				set(&cb.horizontal[ri][c], sideSpec(row.Style, 0, 4))
				set(&cb.horizontal[ri+1][c], sideSpec(row.Style, 2, 4))
			}
			set(&cb.vertical[ri][0], sideSpec(row.Style, startSide, 4))
			set(&cb.vertical[ri][ncols], sideSpec(row.Style, endSide, 4))
			ri++
		}
	}
	// Cells.
	for r, info := range rows {
		for _, cell := range info.row.Children {
			cb.cellPos[cell] = [2]int{r, cell.GridX}
			cs, rs := cell.Colspan, cell.Rowspan
			if cs < 1 {
				cs = 1
			}
			if rs < 1 {
				rs = 1
			}
			for c := cell.GridX; c < cell.GridX+cs && c < ncols; c++ {
				set(&cb.horizontal[r][c], sideSpec(cell.Style, 0, 5))
				if r+rs <= nr {
					set(&cb.horizontal[r+rs][c], sideSpec(cell.Style, 2, 5))
				}
			}
			for rr := r; rr < r+rs && rr < nr; rr++ {
				if cell.GridX < ncols+1 {
					set(&cb.vertical[rr][cell.GridX], sideSpec(cell.Style, startSide, 5))
				}
				if cell.GridX+cs <= ncols {
					set(&cb.vertical[rr][cell.GridX+cs], sideSpec(cell.Style, endSide, 5))
				}
			}
		}
	}
	return cb
}

func (cb *collapsedBorders) width(b borderSpec) float64 {
	if b.style == "none" || b.style == "hidden" {
		return 0
	}
	return b.width
}

func (cb *collapsedBorders) tableBorders() (float64, float64, float64, float64) {
	var t, r, b, l float64
	for c := 0; c < cb.ncols; c++ {
		t = math.Max(t, cb.width(cb.horizontal[0][c]))
		b = math.Max(b, cb.width(cb.horizontal[cb.nrows][c]))
	}
	if cb.nrows > 0 {
		l = cb.width(cb.vertical[0][0])
		r = cb.width(cb.vertical[0][cb.ncols])
	}
	if cb.rtl {
		l, r = r, l
	}
	return t / 2, r / 2, b / 2, l / 2
}

func (cb *collapsedBorders) cellBorders(cell *Box) (float64, float64, float64, float64) {
	pos, ok := cb.cellPos[cell.Original()]
	if !ok {
		pos, ok = cb.cellPos[cell]
		if !ok {
			return 0, 0, 0, 0
		}
	}
	r, c := pos[0], pos[1]
	cs, rs := cell.Colspan, cell.Rowspan
	if cs < 1 {
		cs = 1
	}
	if rs < 1 {
		rs = 1
	}
	var t, rt, b, l float64
	for x := c; x < c+cs && x < cb.ncols; x++ {
		t = math.Max(t, cb.width(cb.horizontal[r][x]))
		if r+rs <= cb.nrows {
			b = math.Max(b, cb.width(cb.horizontal[r+rs][x]))
		}
	}
	for y := r; y < r+rs && y < cb.nrows; y++ {
		l = math.Max(l, cb.width(cb.vertical[y][c]))
		if c+cs <= cb.ncols {
			rt = math.Max(rt, cb.width(cb.vertical[y][c+cs]))
		}
	}
	if cb.rtl {
		l, rt = rt, l
	}
	return t / 2, rt / 2, b / 2, l / 2
}

// CollapsedEdges returns, for drawing, the borders around a cell:
// top, right, bottom, left specs (each possibly spanning several grid
// segments, approximated by the first one).
func (cb *collapsedBorders) CellEdges(cell *Box) [4]BorderEdge {
	var out [4]BorderEdge
	pos, ok := cb.cellPos[cell.Original()]
	if !ok {
		return out
	}
	r, c := pos[0], pos[1]
	cs, rs := cell.Colspan, cell.Rowspan
	if cs < 1 {
		cs = 1
	}
	if rs < 1 {
		rs = 1
	}
	conv := func(b borderSpec) BorderEdge {
		return BorderEdge{Width: cb.width(b), Style: b.style, Color: b.color}
	}
	if c < cb.ncols {
		out[0] = conv(cb.horizontal[r][c])
		if r+rs <= cb.nrows {
			out[2] = conv(cb.horizontal[r+rs][c])
		}
	}
	if r < cb.nrows {
		out[3] = conv(cb.vertical[r][c])
		if c+cs <= cb.ncols {
			out[1] = conv(cb.vertical[r][c+cs])
		}
	}
	if cb.rtl {
		out[1], out[3] = out[3], out[1]
	}
	return out
}

// BorderEdge is a resolved border edge for drawing.
type BorderEdge struct {
	Width float64
	Style string
	Color css.Color
}

// layoutCellPagedInf lays out a continued cell without page constraint.
func (c *Context) layoutCellPagedInf(cell, table *Box, ti *tableInfo, y float64, skip Skip, empty bool, abs, fixed *absList) (*Box, Skip) {
	return c.layoutCellPaged(cell, table, ti, y, skip, false, empty, 0, abs, fixed)
}

// CollapsedSegment is a collapsed border to draw: a line of Width from
// (X1, Y1) to (X2, Y2), vertical or horizontal.
type CollapsedSegment struct {
	X1, Y1, X2, Y2 float64
	Width          float64
	Style          string
	Color          css.Color
	Vertical       bool
	score          [3]int
}

// mergeable reports whether b continues a on the same line with the same
// border and score.
func (a CollapsedSegment) mergeable(b CollapsedSegment) bool {
	if a.Vertical != b.Vertical || a.Width != b.Width || a.Style != b.Style || a.Color != b.Color || a.score != b.score {
		return false
	}
	if a.Vertical {
		return a.X1 == b.X1 && b.Y1 <= a.Y2+1e-9 && b.Y2 >= a.Y1-1e-9
	}
	return a.Y1 == b.Y1 && b.X1 <= a.X2+1e-9 && b.X2 >= a.X1-1e-9
}

// CollapsedSegments returns the collapsed borders of a laid-out table
// fragment, as segments along its grid lines, the stronger borders last
// (WeasyPrint's draw_collapsed_borders).
func (cb *collapsedBorders) CollapsedSegments(t *Box) []CollapsedSegment {
	type fragRow struct {
		y, h           float64
		g              int // row index in the whole table
		header, footer bool
		broken         bool // continued from the previous page
		cutEnd         bool // continued on the next page
	}
	var rows []fragRow
	for _, grp := range t.Children {
		if grp.Kind != KRowGroup {
			continue
		}
		for _, row := range grp.Children {
			g, ok := cb.rowIndex[row.Original()]
			if !ok {
				continue
			}
			rows = append(rows, fragRow{row.Y, row.H, g, grp.IsHeader, grp.IsFooter, row.NoStartDecor, row.NoEndDecor})
		}
	}
	ncols := min(cb.ncols, len(t.ColumnPositions), len(t.ColumnWidths))
	if len(rows) == 0 || ncols == 0 {
		return nil
	}
	colPos := append(append([]float64{}, t.ColumnPositions[:ncols]...), t.ColumnPositions[ncols-1]+t.ColumnWidths[ncols-1])
	if t.Style.Kw(css.PDirection) == "rtl" {
		// Columns run from the right: their left edges are the positions.
		colPos = make([]float64, ncols+1)
		for i := 0; i < ncols; i++ {
			colPos[i] = t.ColumnPositions[i] + t.ColumnWidths[i]
		}
		colPos[ncols] = t.ColumnPositions[ncols-1]
	}
	n := len(rows)
	rowPos := make([]float64, n+1)
	for i, r := range rows {
		rowPos[i] = r.y
	}
	rowPos[n] = rows[n-1].y + rows[n-1].h
	// Horizontal line above fragment row y (y == n: below the last row).
	line := func(y int) int {
		switch {
		case y == n:
			return rows[n-1].g + 1
		case y > 0 && rows[y-1].header && !rows[y].header:
			return rows[y-1].g + 1
		}
		return rows[y].g
	}
	hasHeader := rows[0].header
	hasFooter := rows[n-1].footer
	skipTop := !hasHeader && rows[0].broken
	skipBottom := !hasFooter && rows[n-1].cutEnd
	spec := func(b borderSpec) (float64, [3]int) {
		w := cb.width(b)
		hidden := 0
		if b.style == "hidden" {
			hidden = 1
		}
		return w, [3]int{hidden, int(math.Round(w * 1000)), styleScore[b.style]}
	}
	hWidth := func(y, x int) float64 {
		if x < 0 || x >= ncols {
			return 0
		}
		return cb.width(cb.horizontal[line(y)][x])
	}
	vWidth := func(y, x int) float64 {
		if y < 0 || y >= n {
			return 0
		}
		return cb.width(cb.vertical[rows[y].g][x])
	}
	var segs []CollapsedSegment
	addVertical := func(x, y int) {
		b := cb.vertical[rows[y].g][x]
		w, score := spec(b)
		if w == 0 || b.color.IsTransparent() {
			return
		}
		y1, y2 := rowPos[y], rowPos[y+1]
		if y != 0 || !skipTop {
			y1 -= math.Max(hWidth(y, x-1), hWidth(y, x)) / 2
		}
		if y != n-1 || !skipBottom {
			y2 += math.Max(hWidth(y+1, x-1), hWidth(y+1, x)) / 2
		}
		segs = append(segs, CollapsedSegment{colPos[x], y1, colPos[x], y2, w, b.style, b.color, true, score})
	}
	addHorizontal := func(x, y int) {
		if (y == 0 && skipTop) || (y == n && skipBottom) {
			return
		}
		b := cb.horizontal[line(y)][x]
		w, score := spec(b)
		if w == 0 || b.color.IsTransparent() {
			return
		}
		before := math.Max(vWidth(y-1, x), vWidth(y, x)) / 2
		after := math.Max(vWidth(y-1, x+1), vWidth(y, x+1)) / 2
		x1, x2 := colPos[x]-before, colPos[x+1]+after
		if x2 < x1 {
			x1, x2 = colPos[x+1]-after, colPos[x]+before
		}
		segs = append(segs, CollapsedSegment{x1, rowPos[y], x2, rowPos[y], w, b.style, b.color, false, score})
	}
	for x := 0; x < ncols; x++ {
		addHorizontal(x, 0)
	}
	for y := 0; y < n; y++ {
		addVertical(0, y)
		for x := 0; x < ncols; x++ {
			addVertical(x+1, y)
			addHorizontal(x, y+1)
		}
	}
	sort.SliceStable(segs, func(i, j int) bool {
		a, b := segs[i].score, segs[j].score
		for k := range a {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return false
	})
	// Segments of a border running over several rows or columns are
	// drawn as one line (the same shape, without seams).
	var out []CollapsedSegment
	for _, sg := range segs {
		merged := false
		for i := len(out) - 1; i >= 0 && out[i].score == sg.score; i-- {
			if o := &out[i]; o.mergeable(sg) {
				o.X1, o.Y1 = math.Min(o.X1, sg.X1), math.Min(o.Y1, sg.Y1)
				o.X2, o.Y2 = math.Max(o.X2, sg.X2), math.Max(o.Y2, sg.Y2)
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, sg)
		}
	}
	return out
}

// allCellsEmpty reports whether no cell has floated or in-flow content.
func allCellsEmpty(cells []*Box) bool {
	for _, cl := range cells {
		for _, ch := range cl.Children {
			if (ch.IsInNormalFlow() || ch.IsFloated()) && !ch.IsAbsPlaceholder {
				return false
			}
		}
	}
	return true
}

// collapsedHeaderBottom returns the width of the collapsed border below
// the header of a table that is inside the header (0 without header).
func collapsedHeaderBottom(table *Box, cb *collapsedBorders) float64 {
	for _, g := range table.Children {
		if g.Kind != KRowGroup || !g.IsHeader || len(g.Children) == 0 {
			continue
		}
		w := 0.0
		for _, cell := range g.Children[len(g.Children)-1].Children {
			_, _, b, _ := cb.cellBorders(cell)
			w = math.Max(w, b)
		}
		return w
	}
	return 0
}

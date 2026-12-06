package comic

import (
	"cmp"
	"image"
	"math"
	"slices"
)

// Values accepted by MangaState.PageComposition.
const (
	// PageCompositionModel composes a page by asking the image model to redraw its panels
	// into one page with balloons and lettering (PagePrompt). The empty string means the
	// same, since every state written before the field existed was composed this way.
	PageCompositionModel = "model"
	// PageCompositionLayout lays a page out in code: the generated panels are cropped into
	// the exact rectangles of the page's PageLayout, framed, and lettered by a
	// ports.Letterer. No image model is called, so recomposing a page costs nothing.
	PageCompositionLayout = "layout"
)

// PageCompositions returns the accepted MangaState.PageComposition values, default first.
func PageCompositions() []string { return []string{PageCompositionModel, PageCompositionLayout} }

// IsPageComposition reports whether value is an accepted PageComposition. The empty string
// is accepted and means PageCompositionModel.
func IsPageComposition(value string) bool {
	return value == "" || slices.Contains(PageCompositions(), value)
}

// Values accepted by MangaState.ScriptSource.
const (
	// ScriptSourceProvided marks a script the caller wrote and imported as is
	// (ports.ScriptImporter). Nothing in it was generated, so chapter script generation
	// refuses such a state: a generated chapter would replace the caller's panels and pages.
	// The empty string is a script written by the outline and chapter operations.
	ScriptSourceProvided = "provided"
)

// The limits of one page layout. A provided script is checked against them; a planned
// layout (PlanPageLayout) stays inside them for pages of up to DefaultMaxPanelsPerPage
// panels.
const (
	// MaxLayoutTiers is the most tiers one page may have. More turns the page into a stack
	// of thin strips with no room for the art or the balloons.
	MaxLayoutTiers = 5
	// MaxLayoutTierPanels is the most panels one tier may hold side by side.
	MaxLayoutTierPanels = 3
	// MaxLayoutPanels is the most panels one page may hold.
	MaxLayoutPanels = 8
	// MinLayoutWeight and MaxLayoutWeight bound a relative width or height weight. Zero is
	// also accepted and means 1 (an even share).
	MinLayoutWeight = 1
	MaxLayoutWeight = 100
	// MaxLayoutWeightRatio is how many times the largest weight in one tier (widths) or on
	// one page (tier heights) may be the smallest. Beyond it the small slot becomes a sliver
	// a panel cannot be drawn into.
	MaxLayoutWeightRatio = 4
)

// The page geometry, in the proportions of a Japanese manga page: a thin outer margin,
// narrow gutters between the panels of a tier and a wider gap between tiers, so a tier reads
// as one row and the eye drops to the next only at the wide gap. They are fractions rather
// than pixels so the slots keep their shape at any page resolution: the ratio a panel is
// drawn at (SlotAspect) and the rectangle it is cropped into (Rects) always agree.
//
// Through v1.14.0 the margin was 4% and every gutter 2% of the page width. The wide white
// frame made the art small, and with gutters across and down the same width the tiers did
// not read as rows. A slot of a work laid out then changes shape by at most about 8% (a short
// tier on a 9:16 page, whose tier gaps grew), so composing it again crops its panel a little
// differently from the center and nothing has to be drawn again
// (TestEarlierGeometryStillFitsItsPanels).
//
// The values were picked by eye on a real 3:4 six-panel page, against wider (2.5% / 1.2% /
// 2.2%) and tighter (1.2% / 0.8% / 1.2%) variants: these keep the tier gap clearly wider
// than the gutter, so the rows still read, while the white frame no longer draws the eye.
const (
	// PageMarginRatio is the white margin on all four sides of the page, as a fraction of
	// the page width.
	PageMarginRatio = 0.018
	// PageGutterRatio is the white space between two panels side by side in a tier, as a
	// fraction of the page width.
	PageGutterRatio = 0.010
	// PageTierGapRatio is the white space between two tiers, as a fraction of the page
	// height.
	PageTierGapRatio = 0.016
)

// PageLayout is the arrangement of one page: tiers from top to bottom, each holding its
// panels in reading order. A page read right to left (Japanese) puts a tier's first panel
// on the right; read left to right, on the left (see Rects).
type PageLayout struct {
	Page  int          `json:"page"`
	Tiers []LayoutTier `json:"tiers"`
}

// LayoutTier is one horizontal tier of a page.
type LayoutTier struct {
	// Height is the tier's relative height among the page's tiers. Zero means 1.
	Height float64 `json:"height,omitempty"`
	// Slots are the tier's panels in reading order.
	Slots []LayoutSlot `json:"slots"`
}

// LayoutSlot is one panel's place in a tier.
type LayoutSlot struct {
	PanelID string `json:"panel_id"`
	// Width is the panel's relative width among the tier's panels. Zero means 1.
	Width float64 `json:"width,omitempty"`
}

// PanelIDs returns the IDs of the page's panels in reading order (tier by tier).
func (l PageLayout) PanelIDs() []string {
	var ids []string
	for _, tier := range l.Tiers {
		for _, slot := range tier.Slots {
			ids = append(ids, slot.PanelID)
		}
	}
	return ids
}

// SlotRect is the rectangle one panel occupies on a page canvas.
type SlotRect struct {
	PanelID string
	Rect    image.Rectangle
}

// Rects places the layout on a page canvas of the given size and returns every panel's
// rectangle in reading order. rightToLeft puts each tier's first panel on the right.
// The margin is PageMarginRatio and the gutters within a tier PageGutterRatio of the page
// width, the gaps between tiers PageTierGapRatio of its height, and the rectangles tile the
// area between them exactly (no rounding gap is left over).
func (l PageLayout) Rects(size image.Point, rightToLeft bool) []SlotRect {
	if len(l.Tiers) == 0 || size.X <= 0 || size.Y <= 0 {
		return nil
	}
	margin := float64(size.X) * PageMarginRatio
	gutter := float64(size.X) * PageGutterRatio
	tierGap := float64(size.Y) * PageTierGapRatio
	contentW := float64(size.X) - 2*margin
	contentH := float64(size.Y) - 2*margin

	heights := make([]float64, len(l.Tiers))
	for i, tier := range l.Tiers {
		heights[i] = weightOrOne(tier.Height)
	}
	rows := splitSpan(margin, contentH, tierGap, heights)

	var rects []SlotRect
	for i, tier := range l.Tiers {
		widths := make([]float64, len(tier.Slots))
		for j, slot := range tier.Slots {
			widths[j] = weightOrOne(slot.Width)
		}
		cols := splitSpan(margin, contentW, gutter, widths)
		for j, slot := range tier.Slots {
			col := cols[j]
			if rightToLeft {
				// Mirror within the content box: the first slot takes the right edge.
				col = [2]int{size.X - cols[j][1], size.X - cols[j][0]}
			}
			rects = append(rects, SlotRect{
				PanelID: slot.PanelID,
				Rect:    image.Rect(col[0], rows[i][0], col[1], rows[i][1]),
			})
		}
	}
	return rects
}

// SlotAspect returns the width-to-height ratio of a panel's slot on a page of the given
// width-to-height ratio, and false when the panel is not on this layout. The direction of
// reading does not change a slot's shape.
func (l PageLayout) SlotAspect(panelID string, pageAspect float64) (float64, bool) {
	if pageAspect <= 0 {
		return 0, false
	}
	// A large reference canvas keeps the rounding to whole pixels negligible.
	const reference = 4096
	size := image.Pt(reference, int(math.Round(reference/pageAspect)))
	for _, r := range l.Rects(size, false) {
		if r.PanelID == panelID && r.Rect.Dy() > 0 {
			return float64(r.Rect.Dx()) / float64(r.Rect.Dy()), true
		}
	}
	return 0, false
}

// weightOrOne reads a relative weight, where zero means an even share.
func weightOrOne(w float64) float64 {
	if w <= 0 {
		return 1
	}
	return w
}

// splitSpan divides [start, start+length) into len(weights) spans separated by gutter, in
// proportion to weights. Boundaries are rounded from the running total, so the spans and
// gutters always add up to the whole length.
func splitSpan(start, length, gutter float64, weights []float64) [][2]int {
	n := len(weights)
	usable := length - gutter*float64(n-1)
	total := 0.0
	for _, w := range weights {
		total += w
	}
	spans := make([][2]int, n)
	pos := start
	for i, w := range weights {
		end := pos + usable*w/total
		spans[i] = [2]int{int(math.Round(pos)), int(math.Round(end))}
		pos = end + gutter
	}
	return spans
}

// The rules of PlanPageLayout. A panel with no staging weighs 1.0; the caller's weigher
// (ports.PanelWeigher) moves it up or down.
const (
	// fullWidthWeight is the minimum weight for a full-width feature panel.
	fullWidthWeight = 1.5
	// widthTiltWeight is the weight difference that tilts a two-panel tier to 60:40. Below
	// it, the split is even.
	widthTiltWeight = 0.5
	// minTierShare / maxTierShare bound how far a tier's height may swing from the even
	// share. An extreme strip leaves no room for the art.
	minTierShare = 0.7
	maxTierShare = 1.7
	// companionShare is how much the partner panel in a tier adds to the tier's height.
	// Deciding by the taller one alone squashes a two-panel tier to a one-panel tier's height.
	companionShare = 0.3
)

// PlanPageLayout decides a page's tiers from its panels' weights (the area each panel
// wants, 1.0 for a panel with no staging), in panel order. The heaviest panels become
// full-width feature panels, the rest go into tiers of two, a two-panel tier tilts to
// 60:40 when their weights differ, and tier heights follow the weights within bounds.
// Widths and heights are stated in whole percent and each set totals 100.
//
// A uniform two-column grid squashes the wide panel that opens a scene to half width and
// gives a silent pause the same size as the key panel; this is what it replaces.
func PlanPageLayout(page int, panelIDs []string, weights []float64) PageLayout {
	n := len(panelIDs)
	layout := PageLayout{Page: page}
	switch n {
	case 0:
		return layout
	case 1:
		layout.Tiers = []LayoutTier{{Height: 100, Slots: []LayoutSlot{{PanelID: panelIDs[0], Width: 100}}}}
		return layout
	}
	w := make([]float64, n)
	for i := range w {
		w[i] = 1
		if i < len(weights) && weights[i] > 0 {
			w[i] = weights[i]
		}
	}

	tiers := packTiers(chooseFullWidth(w))
	heights := tierHeights(tiers, w)
	for t, tier := range tiers {
		widths := tierWidths(tier, w)
		lt := LayoutTier{Height: float64(heights[t])}
		for pos, idx := range tier {
			lt.Slots = append(lt.Slots, LayoutSlot{PanelID: panelIDs[idx], Width: float64(widths[pos])})
		}
		layout.Tiers = append(layout.Tiers, lt)
	}
	return layout
}

// chooseFullWidth picks the full-width panels in order of weight.
func chooseFullWidth(weights []float64) []bool {
	n := len(weights)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(weights[b], weights[a]) })

	limit := 2
	if n == 3 {
		limit = 1 // more full-width panels turn a short page into a stack of strips
	}
	count := 0
	for _, i := range order {
		if count >= limit || weights[i] < fullWidthWeight {
			break
		}
		count++
	}
	// With an odd number of half-width panels, the leftover one's tier ends up full width
	// anyway and only adds a tier. Keep the count even.
	if (n-count)%2 == 1 {
		if count < limit {
			count++
		} else {
			count--
		}
	}

	full := make([]bool, n)
	for _, i := range order[:count] {
		full[i] = true
	}
	return full
}

// packTiers packs the panels into tiers, keeping their order. A full-width panel gets a
// tier of its own, and so does a half-width panel left without a partner.
func packTiers(full []bool) [][]int {
	var tiers [][]int
	for i := 0; i < len(full); {
		if !full[i] && i+1 < len(full) && !full[i+1] {
			tiers = append(tiers, []int{i, i + 1})
			i += 2
			continue
		}
		tiers = append(tiers, []int{i})
		i++
	}
	return tiers
}

// tierWidths returns the widths (%) within a tier, tilting to 60:40 only when the weights differ.
func tierWidths(tier []int, weights []float64) []int {
	if len(tier) == 1 {
		return []int{100}
	}
	switch diff := weights[tier[0]] - weights[tier[1]]; {
	case diff >= widthTiltWeight:
		return []int{60, 40}
	case -diff >= widthTiltWeight:
		return []int{40, 60}
	default:
		return []int{50, 50}
	}
}

// tierHeights distributes the tiers' heights (%) by weight. The total is always 100.
func tierHeights(tiers [][]int, weights []float64) []int {
	count := len(tiers)
	if count == 1 {
		return []int{100}
	}
	shares := make([]float64, count)
	total := 0.0
	for i, tier := range tiers {
		sum, top := 0.0, 0.0
		for _, idx := range tier {
			sum += weights[idx]
			top = math.Max(top, weights[idx])
		}
		shares[i] = top + companionShare*(sum-top)
		total += shares[i]
	}
	even := 1.0 / float64(count)
	sum := 0.0
	for i := range shares {
		shares[i] = math.Min(math.Max(shares[i]/total, even*minTierShare), even*maxTierShare)
		sum += shares[i]
	}
	return distributePercent(shares, sum, count)
}

// distributePercent rounds the shares to percentages in steps of 5 (1 beyond 20 tiers).
// The remainder goes to the largest fractional parts, so the total is always 100.
func distributePercent(shares []float64, sum float64, count int) []int {
	step := 5
	if count > 20 {
		step = 1
	}
	units := 100 / step

	pct := make([]int, count)
	frac := make([]float64, count)
	assigned := 0
	for i, share := range shares {
		exact := share / sum * float64(units)
		pct[i] = int(exact)
		frac[i] = exact - float64(pct[i])
		assigned += pct[i]
	}
	order := make([]int, count)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(frac[b], frac[a]) })
	for i := 0; assigned < units; i++ {
		pct[order[i%count]]++
		assigned++
	}
	for i := range pct {
		pct[i] *= step
	}
	return pct
}

// PageLayoutFor returns the recorded layout of the given page, or nil when there is none.
func (s *MangaState) PageLayoutFor(page int) *PageLayout {
	if s == nil {
		return nil
	}
	for i := range s.PageLayouts {
		if s.PageLayouts[i].Page == page {
			return &s.PageLayouts[i]
		}
	}
	return nil
}

// SetPageLayout adds or replaces (upserts) the layout of its page.
func (s *MangaState) SetPageLayout(layout PageLayout) {
	for i := range s.PageLayouts {
		if s.PageLayouts[i].Page == layout.Page {
			s.PageLayouts[i] = layout
			return
		}
	}
	s.PageLayouts = append(s.PageLayouts, layout)
	slices.SortFunc(s.PageLayouts, func(a, b PageLayout) int { return cmp.Compare(a.Page, b.Page) })
}

// IsProvidedScript reports whether the state's script was written by the caller
// (ScriptSourceProvided) rather than generated.
func (s *MangaState) IsProvidedScript() bool {
	return s != nil && s.ScriptSource == ScriptSourceProvided
}

// LaysOutPages reports whether the state's pages are composed in code
// (PageCompositionLayout) rather than by the image model.
func (s *MangaState) LaysOutPages() bool {
	return s != nil && s.PageComposition == PageCompositionLayout
}

// pruneStalePageLayouts removes the layouts that no longer list exactly the panels of
// their page, in order. A layout naming panels that moved would place them wrongly and
// draw them at the wrong shape, so it is dropped and planned again.
func (s *MangaState) pruneStalePageLayouts(current map[int][]string) {
	if len(s.PageLayouts) == 0 {
		return
	}
	s.PageLayouts = slices.DeleteFunc(s.PageLayouts, func(layout PageLayout) bool {
		return !slices.Equal(layout.PanelIDs(), current[layout.Page])
	})
}

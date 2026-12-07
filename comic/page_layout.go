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

// The slot shapes a planned layout keeps to: the widest and the narrowest ratio a panel can be
// drawn at (21:9 and 9:16). A slot outside them crops away what was drawn.
const (
	MaxSlotAspect = 21.0 / 9
	MinSlotAspect = 9.0 / 16
	// DefaultPageAspect is the page shape PlanPageLayout assumes: 3:4, the default ratio.
	DefaultPageAspect = 3.0 / 4
)

// The rules of PlanPageLayout. A panel with no staging weighs 1.0; the caller's weigher
// (ports.PanelWeigher) moves it up or down.
const (
	// fullWidthWeight is the minimum weight for a panel to become the page's feature panel
	// (its 大ゴマ) when no panel is marked Feature.
	fullWidthWeight = 1.5
	// widthTiltWeight is the weight difference that tilts a two-panel tier to 60:40. Below
	// it, the split is even.
	widthTiltWeight = 0.5
	// minTierShare / maxTierShare bound how far a tier's height may swing from the even
	// share. An extreme strip leaves no room for the art.
	minTierShare = 0.7
	maxTierShare = 1.7
	// featureHeightBoost makes the feature panel's tier taller than its weight alone would:
	// a 大ゴマ is the page's largest panel, not one tier among equals.
	featureHeightBoost = 1.5
	// fitMaxSlotAspect / fitMinSlotAspect are the slot shapes fitTierHeights aims for,
	// inside MaxSlotAspect / MinSlotAspect so the gutters and the rounding to 5% do not
	// push a slot past them.
	fitMaxSlotAspect = 2.1
	fitMinSlotAspect = 0.62
	// companionShare is how much the partner panel in a tier adds to the tier's height.
	// Deciding by the taller one alone squashes a two-panel tier to a one-panel tier's height.
	companionShare = 0.3
)

// LayoutPanel is one panel as page planning sees it.
type LayoutPanel struct {
	ID string
	// Weight is the area the panel wants: 1.0 for a panel with no staging (zero or less
	// means 1.0).
	Weight float64
	// Feature asks for the panel to be the page's feature panel (大ゴマ), a full-width tier
	// of its own (Panel.Feature).
	Feature bool
}

// PlanPageLayout is PlanPageLayoutFor on a 3:4 page (DefaultPageAspect) with no panel
// marked as the feature panel.
func PlanPageLayout(page int, panelIDs []string, weights []float64) PageLayout {
	panels := make([]LayoutPanel, len(panelIDs))
	for i, id := range panelIDs {
		panels[i] = LayoutPanel{ID: id}
		if i < len(weights) {
			panels[i].Weight = weights[i]
		}
	}
	return PlanPageLayoutFor(page, panels, DefaultPageAspect)
}

// PlanPageLayoutFor decides a page's tiers on a page of the given width-to-height ratio
// (zero or less means DefaultPageAspect), keeping the panels' order. It is laid out the way
// a Japanese manga page is: one feature panel (大ゴマ) gets a full-width tier of its own,
// and the other panels share tiers of two or three, which sets the pace before and after
// it. The feature panel is the one marked Feature; with none marked, the heaviest panel
// when it weighs fullWidthWeight or more (the later one on a tie, nearer the climax); with
// no such panel, the page has none. A two-panel tier tilts to 60:40 when the weights
// differ, and tier heights follow the weights, the feature tier boosted. Widths and heights
// are stated in whole percent and each set totals 100.
//
// Every slot must also keep a shape a panel can be drawn at, between MinSlotAspect and
// MaxSlotAspect: a panel is drawn at the accepted ratio nearest its slot and cropped into
// it, so a slot wider than 21:9 cuts off the top and bottom of whatever was drawn (a six-
// panel 3:4 page once came out as five tiers with two 5:1 strips, and the figures in them
// lost their heads). A full-width tier on a 3:4 page must be about a third of the page
// tall, so such a page has room for one feature panel: a second one marked Feature shares
// a tier (SqueezedFeatures reports it).
//
// Every order-keeping arrangement of tiers of one to MaxLayoutTierPanels panels (at most
// MaxLayoutTiers) is scored: slots that fit first, then the arrangement (featureCost), then
// fewer tiers.
func PlanPageLayoutFor(page int, panels []LayoutPanel, pageAspect float64) PageLayout {
	if pageAspect <= 0 {
		pageAspect = DefaultPageAspect
	}
	n := len(panels)
	layout := PageLayout{Page: page}
	switch n {
	case 0:
		return layout
	case 1:
		layout.Tiers = []LayoutTier{{Height: 100, Slots: []LayoutSlot{{PanelID: panels[0].ID, Width: 100}}}}
		return layout
	}
	ids := make([]string, n)
	w := make([]float64, n)
	for i, p := range panels {
		ids[i] = p.ID
		w[i] = 1
		if p.Weight > 0 {
			w[i] = p.Weight
		}
	}
	if marked := markedFeatures(panels); marked != nil {
		planned, _ := planTiers(page, ids, w, marked, pageAspect)
		return planned
	}
	// Nothing marked: the heaviest panel becomes the 大ゴマ, the later one of a tie (nearer
	// the climax), unless it cannot have a full-width tier with every slot drawable (the last
	// panel after a 大ゴマ would need one too); then the next candidate is tried.
	for _, candidate := range featureCandidates(w) {
		feature := make([]bool, n)
		feature[candidate] = true
		planned, score := planTiers(page, ids, w, feature, pageAspect)
		if score.misfit == 0 && score.cost < 10 {
			return planned
		}
	}
	planned, _ := planTiers(page, ids, w, make([]bool, n), pageAspect)
	return planned
}

// planTiers scores every order-keeping arrangement of the panels for the given feature
// panels and returns the best with its score.
func planTiers(page int, ids []string, w []float64, feature []bool, pageAspect float64) (PageLayout, layoutScore) {
	var best PageLayout
	var bestScore layoutScore
	found := false
	for _, tiers := range orderedTierings(len(ids), MaxLayoutTierPanels) {
		if len(tiers) > MaxLayoutTiers {
			continue
		}
		candidate := buildLayout(page, ids, w, feature, tiers, pageAspect)
		score := layoutScore{
			misfit: slotMisfit(candidate, pageAspect),
			cost:   featureCost(tiers, w, feature),
			tiers:  len(tiers),
		}
		if !found || score.less(bestScore) {
			best, bestScore, found = candidate, score, true
		}
	}
	return best, bestScore
}

// markedFeatures returns the panels marked Feature, or nil when none is.
func markedFeatures(panels []LayoutPanel) []bool {
	var feature []bool
	for i, p := range panels {
		if p.Feature {
			if feature == nil {
				feature = make([]bool, len(panels))
			}
			feature[i] = true
		}
	}
	return feature
}

// featureCandidates returns the panels that weigh fullWidthWeight or more, heaviest first and
// the later one first on a tie.
func featureCandidates(w []float64) []int {
	var out []int
	for i := range w {
		if w[i] >= fullWidthWeight {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int {
		if c := cmp.Compare(w[b], w[a]); c != 0 {
			return c
		}
		return cmp.Compare(b, a)
	})
	return out
}

// buildLayout turns tiers of panel indices into a layout: widths by tierWidths, heights by
// fitTierHeights.
func buildLayout(page int, panelIDs []string, w []float64, feature []bool, tiers [][]int, pageAspect float64) PageLayout {
	layout := PageLayout{Page: page}
	widths := make([][]int, len(tiers))
	for t, tier := range tiers {
		widths[t] = tierWidths(tier, w)
	}
	heights := fitTierHeights(tiers, widths, w, feature, pageAspect)
	for t, tier := range tiers {
		lt := LayoutTier{Height: float64(heights[t])}
		for pos, idx := range tier {
			lt.Slots = append(lt.Slots, LayoutSlot{PanelID: panelIDs[idx], Width: float64(widths[t][pos])})
		}
		layout.Tiers = append(layout.Tiers, lt)
	}
	return layout
}

// tierWidths returns the widths (%) within a tier: a two-panel tier tilts to 60:40 only when
// the weights differ, a three-panel tier is even.
func tierWidths(tier []int, weights []float64) []int {
	switch len(tier) {
	case 1:
		return []int{100}
	case 2:
		switch diff := weights[tier[0]] - weights[tier[1]]; {
		case diff >= widthTiltWeight:
			return []int{60, 40}
		case -diff >= widthTiltWeight:
			return []int{40, 60}
		default:
			return []int{50, 50}
		}
	default:
		even := make([]float64, len(tier))
		for i := range even {
			even[i] = 1
		}
		return distributePercent(even, float64(len(tier)), len(tier))
	}
}

// tierShares returns the tiers' heights as fractions totalling 1, by weight: a tier is as
// tall as its heaviest panel plus companionShare of the rest, a feature panel's tier
// featureHeightBoost taller, within minTierShare and maxTierShare of the even share.
func tierShares(tiers [][]int, weights []float64, feature []bool) []float64 {
	count := len(tiers)
	shares := make([]float64, count)
	if count == 1 {
		shares[0] = 1
		return shares
	}
	total := 0.0
	for i, tier := range tiers {
		sum, top := 0.0, 0.0
		for _, idx := range tier {
			sum += weights[idx]
			top = math.Max(top, weights[idx])
		}
		shares[i] = top + companionShare*(sum-top)
		if len(tier) == 1 && feature[tier[0]] {
			shares[i] *= featureHeightBoost
		}
		total += shares[i]
	}
	even := 1.0 / float64(count)
	sum := 0.0
	for i := range shares {
		shares[i] = math.Min(math.Max(shares[i]/total, even*minTierShare), even*maxTierShare)
		sum += shares[i]
	}
	for i := range shares {
		shares[i] /= sum
	}
	return shares
}

// fitTierHeights distributes the tiers' heights (%) by weight (tierShares), then moves them
// so every slot keeps a drawable shape: a tier is raised until its widest slot is no wider
// than fitMaxSlotAspect and lowered until its narrowest is no narrower than
// fitMinSlotAspect, and the other tiers give or take the difference in proportion. The
// targets sit inside MinSlotAspect / MaxSlotAspect to leave room for the gutters and the
// rounding to 5%. The total is always 100.
func fitTierHeights(tiers [][]int, widths [][]int, weights []float64, feature []bool, pageAspect float64) []int {
	count := len(tiers)
	if count == 1 {
		return []int{100}
	}
	h := tierShares(tiers, weights, feature)
	lower := make([]float64, count)
	upper := make([]float64, count)
	for t := range tiers {
		widest, narrowest := 0, 100
		for _, wd := range widths[t] {
			widest, narrowest = max(widest, wd), min(narrowest, wd)
		}
		lower[t] = float64(widest) / 100 * pageAspect / fitMaxSlotAspect
		upper[t] = float64(narrowest) / 100 * pageAspect / fitMinSlotAspect
	}
	fixed := make([]bool, count)
	for range count {
		changed := false
		for t := range h {
			if fixed[t] {
				continue
			}
			if h[t] < lower[t] {
				h[t], fixed[t], changed = lower[t], true, true
			} else if h[t] > upper[t] {
				h[t], fixed[t], changed = upper[t], true, true
			}
		}
		if !changed {
			break
		}
		used, free := 0.0, 0.0
		for t := range h {
			if fixed[t] {
				used += h[t]
			} else {
				free += h[t]
			}
		}
		if free <= 0 || used >= 1 {
			break
		}
		for t := range h {
			if !fixed[t] {
				h[t] *= (1 - used) / free
			}
		}
	}
	sum := 0.0
	for _, v := range h {
		sum += v
	}
	return distributePercent(h, sum, count)
}

// slotMisfit says how far a layout's slots fall outside MinSlotAspect..MaxSlotAspect on a
// page of the given ratio: the sum of each misfit on the logarithm, zero when all fit.
// Tier heights more uneven than MaxLayoutWeightRatio count as a misfit too, since a
// provided script with such heights is refused.
func slotMisfit(layout PageLayout, pageAspect float64) float64 {
	misfit := 0.0
	for _, id := range layout.PanelIDs() {
		aspect, ok := layout.SlotAspect(id, pageAspect)
		if !ok {
			continue
		}
		if aspect > MaxSlotAspect {
			misfit += math.Log(aspect / MaxSlotAspect)
		} else if aspect < MinSlotAspect {
			misfit += math.Log(MinSlotAspect / aspect)
		}
	}
	lo, hi := math.Inf(1), 0.0
	for _, tier := range layout.Tiers {
		lo, hi = math.Min(lo, weightOrOne(tier.Height)), math.Max(hi, weightOrOne(tier.Height))
	}
	if hi > lo*MaxLayoutWeightRatio {
		misfit += math.Log(hi / (lo * MaxLayoutWeightRatio))
	}
	return misfit
}

// featureCost says how far an arrangement strays from a manga page: a feature panel that
// shares its tier costs 10 (it is not a 大ゴマ then), any other panel alone in a tier costs 2
// (a full-width strip that is not the feature), a tier of three costs 0.5 (its slots are
// narrow), and a heavy panel squeezed beside others costs a tenth of its weight per
// neighbour, so between equal arrangements the heavier panels get the wider slots.
func featureCost(tiers [][]int, weights []float64, feature []bool) float64 {
	cost := 0.0
	for _, tier := range tiers {
		if len(tier) >= 3 {
			cost += 0.5
		}
		for _, idx := range tier {
			switch {
			case feature[idx] && len(tier) > 1:
				cost += 10
			case !feature[idx] && len(tier) == 1:
				cost += 2
			case len(tier) > 1 && weights[idx] >= fullWidthWeight:
				cost += 0.1 * weights[idx] * float64(len(tier)-1)
			}
		}
	}
	return cost
}

// layoutScore ranks candidate layouts: fitting slots first, then the arrangement, then fewer
// tiers.
type layoutScore struct {
	misfit float64
	cost   float64
	tiers  int
}

func (s layoutScore) less(o layoutScore) bool {
	const epsilon = 1e-9
	if math.Abs(s.misfit-o.misfit) > epsilon {
		return s.misfit < o.misfit
	}
	if math.Abs(s.cost-o.cost) > epsilon {
		return s.cost < o.cost
	}
	return s.tiers < o.tiers
}

// orderedTierings returns every way to cut n panels, in order, into tiers of 1 to maxPer
// panels, as tiers of panel indices.
func orderedTierings(n, maxPer int) [][][]int {
	if n == 0 {
		return [][][]int{nil}
	}
	var out [][][]int
	for size := 1; size <= maxPer && size <= n; size++ {
		first := make([]int, size)
		for i := range first {
			first[i] = i
		}
		for _, rest := range orderedTierings(n-size, maxPer) {
			tiering := [][]int{first}
			for _, tier := range rest {
				shifted := make([]int, len(tier))
				for i, idx := range tier {
					shifted[i] = idx + size
				}
				tiering = append(tiering, shifted)
			}
			out = append(out, tiering)
		}
	}
	return out
}

// SqueezedFeatures returns the IDs of the panels marked Feature that do not have a tier of
// their own in their page's recorded layout: the page had no room for another full-width
// tier (see PlanPageLayoutFor), or the layout was provided or planned before the mark.
func (s *MangaState) SqueezedFeatures() []string {
	if s == nil {
		return nil
	}
	var out []string
	for i := range s.Panels {
		p := &s.Panels[i]
		if !p.Feature {
			continue
		}
		layout := s.PageLayoutFor(p.Page)
		if layout == nil {
			continue
		}
		for _, tier := range layout.Tiers {
			for _, slot := range tier.Slots {
				if slot.PanelID == p.ID && len(tier.Slots) > 1 {
					out = append(out, p.ID)
				}
			}
		}
	}
	return out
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

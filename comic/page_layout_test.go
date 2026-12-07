package comic

import (
	"image"
	"math"
	"slices"
	"testing"
)

func TestPlanPageLayoutTotalsAHundredPercent(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 10; n++ {
		ids := make([]string, n)
		weights := make([]float64, n)
		for i := range ids {
			ids[i] = string(rune('a' + i))
			weights[i] = 1 + float64(i%3)*0.4
		}
		layout := PlanPageLayout(1, ids, weights)
		if got := layout.PanelIDs(); !slices.Equal(got, ids) {
			t.Fatalf("n=%d: PanelIDs = %v, want %v (panel order must be kept)", n, got, ids)
		}
		height := 0.0
		for _, tier := range layout.Tiers {
			height += tier.Height
			width := 0.0
			for _, slot := range tier.Slots {
				width += slot.Width
			}
			if width != 100 {
				t.Errorf("n=%d: tier widths total %v, want 100", n, width)
			}
		}
		if height != 100 {
			t.Errorf("n=%d: tier heights total %v, want 100", n, height)
		}
	}
}

// The heavy panel gets a full-width tier and the two light ones share a tier; a weight
// difference tilts the shared tier.
func TestPlanPageLayoutFollowsWeights(t *testing.T) {
	t.Parallel()
	layout := PlanPageLayout(1, []string{"wide", "talk", "pause"}, []float64{2.2, 1.6, 0.6})
	if len(layout.Tiers) != 2 {
		t.Fatalf("tiers = %+v, want 2", layout.Tiers)
	}
	if first := layout.Tiers[0]; len(first.Slots) != 1 || first.Slots[0].PanelID != "wide" {
		t.Errorf("first tier = %+v, want the wide panel alone", first)
	}
	second := layout.Tiers[1]
	if len(second.Slots) != 2 || second.Slots[0].Width != 60 || second.Slots[1].Width != 40 {
		t.Errorf("second tier = %+v, want 60:40", second)
	}
	if layout.Tiers[0].Height <= layout.Tiers[1].Height {
		t.Errorf("heights = %v / %v, want the feature tier taller", layout.Tiers[0].Height, layout.Tiers[1].Height)
	}
}

func TestRectsTileThePageInsideTheMargins(t *testing.T) {
	t.Parallel()
	layout := PageLayout{Page: 1, Tiers: []LayoutTier{
		{Height: 2, Slots: []LayoutSlot{{PanelID: "a"}}},
		{Height: 1, Slots: []LayoutSlot{{PanelID: "b", Width: 6}, {PanelID: "c", Width: 4}}},
		{Slots: []LayoutSlot{{PanelID: "d"}, {PanelID: "e"}, {PanelID: "f"}}},
	}}
	size := image.Pt(1536, 2048)
	margin := int(math.Round(1536 * PageMarginRatio))
	gutter := int(math.Round(1536 * PageGutterRatio))
	rects := layout.Rects(size, true)
	if len(rects) != 6 {
		t.Fatalf("rects = %d, want 6", len(rects))
	}
	content := image.Rect(margin, margin, size.X-margin, size.Y-margin)
	for i, r := range rects {
		if !r.Rect.In(content) {
			t.Errorf("%s = %v, want inside %v", r.PanelID, r.Rect, content)
		}
		for _, other := range rects[i+1:] {
			if r.Rect.Overlaps(other.Rect) {
				t.Errorf("%s %v overlaps %s %v", r.PanelID, r.Rect, other.PanelID, other.Rect)
			}
		}
	}
	// Right to left: b (the first of its tier) is on the right, and the tier spans the content width.
	b, c := rects[1].Rect, rects[2].Rect
	if b.Min.X <= c.Min.X {
		t.Errorf("b %v is left of c %v, want right to left", b, c)
	}
	if b.Max.X != content.Max.X || c.Min.X != content.Min.X {
		t.Errorf("tier spans %d..%d, want %d..%d", c.Min.X, b.Max.X, content.Min.X, content.Max.X)
	}
	if got := b.Min.X - c.Max.X; abs(got-gutter) > 1 {
		t.Errorf("gutter = %d, want %d", got, gutter)
	}
	tierGap := int(math.Round(2048 * PageTierGapRatio))
	if got := rects[1].Rect.Min.Y - rects[0].Rect.Max.Y; abs(got-tierGap) > 1 {
		t.Errorf("tier gap = %d, want %d", got, tierGap)
	}
	if tierGap <= gutter {
		t.Errorf("tier gap %d is not wider than the gutter %d; tiers would not read as rows", tierGap, gutter)
	}
	if ratio := float64(b.Dx()) / float64(c.Dx()); math.Abs(ratio-1.5) > 0.01 {
		t.Errorf("b:c width = %.3f, want 1.5 (6:4)", ratio)
	}
	if rects[0].Rect.Dy() < 2*rects[1].Rect.Dy()-2 {
		t.Errorf("tier 1 height %d, want twice tier 2's %d", rects[0].Rect.Dy(), rects[1].Rect.Dy())
	}
	if last := rects[5].Rect; last.Max.Y != content.Max.Y {
		t.Errorf("last tier ends at %d, want %d", last.Max.Y, content.Max.Y)
	}

	// Left to right mirrors the tier.
	ltr := layout.Rects(size, false)
	if ltr[1].Rect.Min.X >= ltr[2].Rect.Min.X {
		t.Errorf("left to right: b %v is not left of c %v", ltr[1].Rect, ltr[2].Rect)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestSlotAspect(t *testing.T) {
	t.Parallel()
	layout := PageLayout{Page: 1, Tiers: []LayoutTier{
		{Slots: []LayoutSlot{{PanelID: "full"}}},
		{Slots: []LayoutSlot{{PanelID: "half"}, {PanelID: "other"}}},
	}}
	full, ok := layout.SlotAspect("full", 0.75)
	if !ok {
		t.Fatal("SlotAspect(full) not found")
	}
	half, _ := layout.SlotAspect("half", 0.75)
	if full <= 1 || half >= full {
		t.Errorf("full = %.3f, half = %.3f; want a wide full-width slot and a narrower half", full, half)
	}
	if _, ok := layout.SlotAspect("missing", 0.75); ok {
		t.Error("SlotAspect(missing) = ok, want false")
	}
}

// Repaginate drops a layout whose page no longer holds the same panels, like a page artifact.
func TestRepaginateDropsStaleLayouts(t *testing.T) {
	t.Parallel()
	state := &MangaState{
		Chapters: []Chapter{{ID: "ch01"}},
		Panels: []Panel{
			{ID: "ch01-p01", ChapterID: "ch01"}, {ID: "ch01-p02", ChapterID: "ch01"}, {ID: "ch01-p03", ChapterID: "ch01"},
		},
	}
	state.Repaginate(2)
	state.SetPageLayout(PlanPageLayout(2, []string{"ch01-p03"}, nil))
	state.SetPageLayout(PlanPageLayout(1, []string{"ch01-p01", "ch01-p02"}, nil))
	if state.PageLayouts[0].Page != 1 {
		t.Errorf("PageLayouts not ordered by page: %+v", state.PageLayouts)
	}

	state.Repaginate(2) // unchanged pagination keeps both
	if len(state.PageLayouts) != 2 {
		t.Fatalf("layouts = %+v, want both kept", state.PageLayouts)
	}
	state.Repaginate(3) // every panel moves to page 1
	if len(state.PageLayouts) != 0 {
		t.Errorf("layouts = %+v, want both dropped", state.PageLayouts)
	}
}

func TestReplaceChapterPanelsDropsTheChapterLayouts(t *testing.T) {
	t.Parallel()
	state := &MangaState{
		Chapters: []Chapter{{ID: "ch01"}, {ID: "ch02"}},
		Panels:   []Panel{{ID: "ch01-p01", ChapterID: "ch01", Page: 1}, {ID: "ch02-p01", ChapterID: "ch02", Page: 2}},
	}
	state.SetPageLayout(PlanPageLayout(1, []string{"ch01-p01"}, nil))
	state.SetPageLayout(PlanPageLayout(2, []string{"ch02-p01"}, nil))

	state.ReplaceChapterPanels("ch01", []Panel{{ID: "ch01-p01", ChapterID: "ch01"}})
	if state.PageLayoutFor(1) != nil {
		t.Error("the replaced chapter's layout survived; the same IDs would keep a layout planned for other panels")
	}
	if state.PageLayoutFor(2) == nil {
		t.Error("the other chapter's layout was dropped")
	}
}

func TestPageCompositionVocabulary(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"", PageCompositionModel, PageCompositionLayout} {
		if !IsPageComposition(v) {
			t.Errorf("IsPageComposition(%q) = false", v)
		}
	}
	if IsPageComposition("hybrid") {
		t.Error(`IsPageComposition("hybrid") = true`)
	}
	if !IsDialogueKind("") || !IsDialogueKind(DialogueKindLyric) || IsDialogueKind("whisper") {
		t.Error("IsDialogueKind does not match DialogueKinds")
	}
}

// rectsBefore is Rects with the geometry of v1.14.0 and earlier (margin 4%, every gutter 2%
// of the page width), for checking that works laid out then still compose.
func rectsBefore(l PageLayout, size image.Point) []SlotRect {
	margin := float64(size.X) * 0.04
	gutter := float64(size.X) * 0.02
	heights := make([]float64, len(l.Tiers))
	for i, tier := range l.Tiers {
		heights[i] = weightOrOne(tier.Height)
	}
	rows := splitSpan(margin, float64(size.Y)-2*margin, gutter, heights)
	var rects []SlotRect
	for i, tier := range l.Tiers {
		widths := make([]float64, len(tier.Slots))
		for j, slot := range tier.Slots {
			widths[j] = weightOrOne(slot.Width)
		}
		cols := splitSpan(margin, float64(size.X)-2*margin, gutter, widths)
		for j, slot := range tier.Slots {
			rects = append(rects, SlotRect{PanelID: slot.PanelID, Rect: image.Rect(cols[j][0], rows[i][0], cols[j][1], rows[i][1])})
		}
	}
	return rects
}

// A work laid out with the earlier geometry composes again with the current one: its panels
// were drawn for the earlier slots, and every slot changed shape by only a few percent, so
// re-lettering a stored page crops a thin strip more or less and never needs a redraw.
func TestEarlierGeometryStillFitsItsPanels(t *testing.T) {
	t.Parallel()
	worst := 0.0
	for _, page := range []image.Point{{1536, 2048}, {1152, 2048}, {2048, 2048}} {
		for n := 1; n <= MaxLayoutPanels; n++ {
			for _, weights := range [][]float64{evenWeights(n), featureWeights(n)} {
				ids := make([]string, n)
				for i := range ids {
					ids[i] = string(rune('a' + i))
				}
				layout := PlanPageLayout(1, ids, weights)
				before, after := rectsBefore(layout, page), layout.Rects(page, false)
				for i := range after {
					old := float64(before[i].Rect.Dx()) / float64(before[i].Rect.Dy())
					cur := float64(after[i].Rect.Dx()) / float64(after[i].Rect.Dy())
					worst = math.Max(worst, math.Abs(math.Log(cur/old)))
				}
			}
		}
	}
	t.Logf("largest slot shape change: %.1f%%", (math.Exp(worst)-1)*100)
	if limit := math.Log(1.08); worst > limit {
		t.Errorf("a slot changed shape by %.1f%%, want at most 8%%", (math.Exp(worst)-1)*100)
	}
}

func evenWeights(n int) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 1
	}
	return w
}

func featureWeights(n int) []float64 {
	w := evenWeights(n)
	w[0] = 2.5
	if n > 2 {
		w[n-1] = 0.6
	}
	return w
}

// Every planned slot keeps a shape a panel can be drawn at (MinSlotAspect..MaxSlotAspect),
// on each page shape and for even, feature-heavy and mixed weights. A slot outside it crops
// away what was drawn: six panels once became five tiers on a 3:4 page, two of them 5:1
// strips, and the figures in them lost their heads.
func TestPlannedSlotsKeepADrawableShape(t *testing.T) {
	t.Parallel()
	mixed := func(n int) []float64 {
		w := make([]float64, n)
		for i := range w {
			w[i] = []float64{2.2, 1, 1.4, 2.6, 2.6, 1.9, 0.6, 1.6}[i%8]
		}
		return w
	}
	for _, page := range []struct {
		name   string
		aspect float64
	}{{"3:4", 3.0 / 4}, {"9:16", 9.0 / 16}, {"1:1", 1}} {
		for n := 2; n <= MaxLayoutPanels; n++ {
			for _, weights := range [][]float64{evenWeights(n), featureWeights(n), mixed(n)} {
				ids := make([]string, n)
				for i := range ids {
					ids[i] = string(rune('a' + i))
				}
				layout := PlanPageLayoutFor(1, ids, weights, page.aspect)
				if got := layout.PanelIDs(); !slices.Equal(got, ids) {
					t.Fatalf("%s n=%d: PanelIDs = %v, want %v", page.name, n, got, ids)
				}
				if len(layout.Tiers) > MaxLayoutTiers {
					t.Errorf("%s n=%d %v: %d tiers, want at most %d", page.name, n, weights, len(layout.Tiers), MaxLayoutTiers)
				}
				for _, id := range ids {
					aspect, _ := layout.SlotAspect(id, page.aspect)
					if aspect > MaxSlotAspect+1e-9 || aspect < MinSlotAspect-1e-9 {
						t.Errorf("%s n=%d %v: slot %s is %.2f:1, want %.2f..%.2f", page.name, n, weights, id, aspect, MinSlotAspect, MaxSlotAspect)
					}
				}
			}
		}
	}
}

// The six-panel song page that came out as five tiers: two feature panels in the middle
// left panels 3 and 6 without a partner. Now it is three tiers of two, each tilted toward
// its heavier panel.
func TestSixPanelPageNoLongerStacksStrips(t *testing.T) {
	t.Parallel()
	ids := []string{"p1", "p2", "p3", "p4", "p5", "p6"}
	layout := PlanPageLayoutFor(1, ids, []float64{2.2, 1, 1.4, 2.6, 2.6, 1.9}, 3.0/4)
	if len(layout.Tiers) != 3 {
		t.Fatalf("tiers = %+v, want 3", layout.Tiers)
	}
	for _, tier := range layout.Tiers {
		if len(tier.Slots) != 2 {
			t.Errorf("tier %+v, want two panels", tier)
		}
	}
	if p4 := layout.Tiers[1].Slots[1]; p4.PanelID != "p4" || p4.Width != 60 {
		t.Errorf("second tier = %+v, want the climax p4 at 60%%", layout.Tiers[1].Slots)
	}
}

// A layout that already fits is the one the weight rules give, so pages that were fine keep
// their arrangement.
func TestFittingLayoutKeepsTheWeightRules(t *testing.T) {
	t.Parallel()
	ids := []string{"wide", "talk", "pause"}
	weights := []float64{2.2, 1.6, 0.6}
	got := PlanPageLayoutFor(1, ids, weights, 3.0/4)
	want := buildLayout(1, ids, weights, packTiers(chooseFullWidth(weights)), 3.0/4)
	if !slices.EqualFunc(got.Tiers, want.Tiers, func(a, b LayoutTier) bool {
		return a.Height == b.Height && slices.Equal(a.Slots, b.Slots)
	}) {
		t.Errorf("layout = %+v, want the weight rules' %+v", got.Tiers, want.Tiers)
	}
}

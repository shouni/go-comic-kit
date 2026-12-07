package operations

import (
	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/internal/layout"
	"github.com/shouni/go-comic-kit/ports"
)

// planPageLayout plans the tier layout of one page from its panels, weighing each with the
// caller's weigher (1.0 each without one) and keeping the script's feature panel (大ゴマ)
// mark, on the work's page shape (pageAspect). The geometry is comic.PlanPageLayout's; what a
// shot is called, and so how much area it wants, is the caller's vocabulary.
func planPageLayout(state *comic.MangaState, weigher ports.PanelWeigher, page int, panels []comic.Panel) comic.PageLayout {
	planned := make([]comic.LayoutPanel, len(panels))
	for i := range panels {
		planned[i] = comic.LayoutPanel{ID: panels[i].ID, Weight: 1, Feature: panels[i].Feature}
		if weigher != nil {
			var previous *comic.Panel
			if i > 0 {
				previous = &panels[i-1]
			}
			planned[i].Weight = weigher.PanelWeight(&panels[i], previous, i == len(panels)-1)
		}
	}
	return comic.PlanPageLayoutFor(page, planned, pageAspect(state))
}

// pageAspect returns the width-to-height ratio of the work's pages: its recorded ratio, or
// the default for a work made before the ratio was recorded.
func pageAspect(state *comic.MangaState) float64 {
	if state != nil {
		if r, ok := layout.Ratio(state.AspectRatio); ok {
			return r
		}
	}
	r, _ := layout.Ratio(layout.DefaultAspectRatio)
	return r
}

// layoutForPage returns the page's recorded layout, or one planned now when there is none
// (a work made before layouts were recorded). The planned one is not recorded.
func layoutForPage(state *comic.MangaState, weigher ports.PanelWeigher, page int, panels []comic.Panel) comic.PageLayout {
	if recorded := state.PageLayoutFor(page); recorded != nil {
		return *recorded
	}
	return planPageLayout(state, weigher, page, panels)
}

// planMissingLayouts records a planned layout for each of the given pages that has none.
func planMissingLayouts(state *comic.MangaState, weigher ports.PanelWeigher, pages []int) {
	for _, page := range pages {
		if page <= 0 || state.PageLayoutFor(page) != nil {
			continue
		}
		panels := state.PanelsForPage(page)
		if len(panels) == 0 {
			continue
		}
		state.SetPageLayout(planPageLayout(state, weigher, page, panels))
	}
}

// panelAspectRatio returns the ratio a panel is drawn at: the accepted ratio nearest its
// slot when its page has a recorded layout, otherwise the page ratio itself. A keyframe has
// no page, so it is always drawn at the ratio it was asked for.
func panelAspectRatio(state *comic.MangaState, panelID, pageAspectRatio string) string {
	if ratio, ok := ports.SlotAspectRatio(state, panelID, pageAspectRatio); ok {
		return ratio
	}
	return pageAspectRatio
}

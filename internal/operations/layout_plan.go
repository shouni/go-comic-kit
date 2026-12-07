package operations

import (
	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// planPageLayout plans the tier layout of one page from its current panels
// (ports.PlanPageLayout, which apps call too when they move a feature mark).
func planPageLayout(state *comic.MangaState, weigher ports.PanelWeigher, page int) comic.PageLayout {
	planned, _ := ports.PlanPageLayout(state, weigher, page)
	return planned
}

// layoutForPage returns the page's recorded layout, or one planned now when there is none
// (a work made before layouts were recorded). The planned one is not recorded.
func layoutForPage(state *comic.MangaState, weigher ports.PanelWeigher, page int) comic.PageLayout {
	if recorded := state.PageLayoutFor(page); recorded != nil {
		return *recorded
	}
	return planPageLayout(state, weigher, page)
}

// planMissingLayouts records a planned layout for each of the given pages that has none.
func planMissingLayouts(state *comic.MangaState, weigher ports.PanelWeigher, pages []int) {
	for _, page := range pages {
		if page <= 0 || state.PageLayoutFor(page) != nil {
			continue
		}
		if planned, ok := ports.PlanPageLayout(state, weigher, page); ok {
			state.SetPageLayout(planned)
		}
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

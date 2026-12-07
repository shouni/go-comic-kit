package ports

import (
	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/internal/layout"
)

// The vocabulary of image resolutions and aspect ratios. Both are passed as per-call
// values, so they are exported here to spare callers from writing magic strings (the
// underlying internal/layout is internal, so apps cannot reference it).

const (
	// ImageSize1K is the standard resolution setting (about 1024x1024).
	ImageSize1K = layout.ImageSize1K
	// ImageSize2K is the high resolution setting (about 2048x2048).
	ImageSize2K = layout.ImageSize2K

	// DefaultAspectRatio is the default ratio of panels, pages and design sheets.
	// It is portrait because panels are stacked onto portrait pages.
	DefaultAspectRatio = layout.DefaultAspectRatio
)

// AspectRatios returns the list of ratios accepted by the AspectRatio field of
// GenerateOptions / BatchOptions / DesignSheetRequest.
func AspectRatios() []string { return layout.AspectRatios() }

// IsAspectRatio reports whether value is an accepted ratio.
func IsAspectRatio(value string) bool { return layout.IsAspectRatio(value) }

// IsImageSize reports whether value is an accepted resolution.
func IsImageSize(value string) bool { return value == ImageSize1K || value == ImageSize2K }

// NearestAspectRatio returns the accepted ratio closest to a width-to-height ratio (for
// example a page slot's shape).
func NearestAspectRatio(aspect float64) string { return layout.NearestAspectRatio(aspect) }

// SlotAspectRatio returns the ratio a comic panel is drawn at: the accepted ratio nearest
// the shape of its slot in its page's recorded layout, on a page of pageAspectRatio. It
// returns false when the panel has no slot (no recorded layout for its page, a keyframe,
// an unknown panel or an unparsable page ratio); such a panel is drawn at the page ratio.
//
// Panel generation applies the same rule, so a caller reading the state can tell what a
// panel will be, or was, drawn at without generating anything.
func SlotAspectRatio(state *comic.MangaState, panelID, pageAspectRatio string) (string, bool) {
	if state == nil || state.IsKeyframes() {
		return "", false
	}
	panel := state.PanelByID(panelID)
	if panel == nil {
		return "", false
	}
	pageLayout := state.PageLayoutFor(panel.Page)
	if pageLayout == nil {
		return "", false
	}
	page, ok := layout.Ratio(pageAspectRatio)
	if !ok {
		return "", false
	}
	slot, ok := pageLayout.SlotAspect(panelID, page)
	if !ok {
		return "", false
	}
	return layout.NearestAspectRatio(slot), true
}

// PanelWeigher tells page layout planning how much area a panel wants: 1.0 for a panel with
// no staging, more for a wide shot, a shout or a scene change, less for a silent close-up.
// previous is the panel before it on the page (nil for the first); last says it closes the
// page. The kit ships no weighting of its own (what a shot is called is the script prompt's
// vocabulary), and without a weigher every panel weighs 1.0.
//
// Implementations must be safe for concurrent use.
type PanelWeigher interface {
	PanelWeight(panel, previous *comic.Panel, last bool) float64
}

// PlanPageLayout plans the tier layout of one page of state from its current panels, the
// way a chapter script does when it is written: each panel weighed by weigher (1.0 each
// with nil), the script's feature panel (大ゴマ) mark kept, on the work's page ratio
// (DefaultAspectRatio for a work that records none). It returns false for a page with no
// panels or a keyframe state.
//
// Recorded layouts are never replanned on their own, so a caller that moved a feature mark
// records the result with state.SetPageLayout. The panels already drawn for that page were
// drawn at their old slots; SlotAspectRatio tells which of them now want another ratio.
func PlanPageLayout(state *comic.MangaState, weigher PanelWeigher, page int) (comic.PageLayout, bool) {
	if state == nil || state.IsKeyframes() || page <= 0 {
		return comic.PageLayout{}, false
	}
	panels := state.PanelsForPage(page)
	if len(panels) == 0 {
		return comic.PageLayout{}, false
	}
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
	aspect, ok := layout.Ratio(state.AspectRatio)
	if !ok {
		aspect, _ = layout.Ratio(layout.DefaultAspectRatio)
	}
	return comic.PlanPageLayoutFor(page, planned, aspect), true
}

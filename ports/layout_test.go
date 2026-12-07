package ports_test

import (
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// Moving the feature mark and planning the page again gives the newly marked panel a tier of
// its own, and SlotAspectRatio then reports the new shape.
func TestPlanPageLayoutFollowsAMovedFeatureMark(t *testing.T) {
	t.Parallel()
	state := &comic.MangaState{AspectRatio: "3:4"}
	for _, id := range []string{"p1", "p2", "p3", "p4", "p5", "p6"} {
		state.Panels = append(state.Panels, comic.Panel{ID: id, Page: 1})
	}
	state.Panels[2].Feature = true
	planned, ok := ports.PlanPageLayout(state, nil, 1)
	if !ok {
		t.Fatal("PlanPageLayout refused a page with panels")
	}
	state.SetPageLayout(planned)
	if ratio, _ := ports.SlotAspectRatio(state, "p3", "3:4"); ratio != "16:9" && ratio != "21:9" {
		t.Errorf("p3 slot ratio = %s, want a full-width shape", ratio)
	}

	state.Panels[2].Feature, state.Panels[3].Feature = false, true
	replanned, _ := ports.PlanPageLayout(state, nil, 1)
	state.SetPageLayout(replanned)
	for _, tier := range replanned.Tiers {
		if len(tier.Slots) == 1 && tier.Slots[0].PanelID != "p4" {
			t.Errorf("tiers = %+v, want only p4 alone", replanned.Tiers)
		}
	}
	if _, ok := ports.PlanPageLayout(state, nil, 2); ok {
		t.Error("PlanPageLayout planned a page with no panels")
	}
}

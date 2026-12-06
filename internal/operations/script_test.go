package operations

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

func newScriptRunner(t *testing.T) *ScriptRunner {
	t.Helper()
	cm, err := characterkit.NewCharacters([]comic.Character{
		{ID: "zundamon", Name: "ずんだもん", ReferenceURL: "gs://b/zunda.png", VisualCues: []string{"cue"}, IsDefault: true},
		{ID: "metan", Name: "めたん", ReferenceURL: "gs://b/metan.png", VisualCues: []string{"cue"}},
	})
	if err != nil {
		t.Fatalf("NewCharacters failed: %v", err)
	}
	return NewScriptRunner(cm)
}

// twoChapterScript is two chapters: the first with two pages (a full-width panel over a 6:4
// tier; then one panel), the second with one page.
func twoChapterScript() ports.ScriptRequest {
	return ports.ScriptRequest{
		Title:           " Rooftop ",
		Description:     "two friends",
		CharacterIDs:    []string{"zundamon", "metan"},
		Lang:            "ja",
		AspectRatio:     "3:4",
		StyleMode:       "cel",
		PageComposition: comic.PageCompositionLayout,
		Chapters: []ports.ScriptChapter{
			{Title: "Meet", Pages: []ports.ScriptPage{
				{Tiers: []ports.ScriptTier{
					{Height: 3, Panels: []ports.ScriptPanel{{ID: "a1", Shot: "wide", VisualAnchor: "rooftop at dusk"}}},
					{Height: 2, Panels: []ports.ScriptPanel{
						{ID: "a2", Width: 6, VisualAnchor: "she waves",
							Characters: []comic.PanelCharacter{{CharacterID: "zundamon", Position: "right"}},
							Dialogues:  []comic.DialogueLine{{SpeakerID: "zundamon", Text: " やあ ", Kind: comic.DialogueKindSpeech}, {Text: "  "}}},
						{ID: "a3", Width: 4, VisualAnchor: "she turns",
							Characters: []comic.PanelCharacter{{CharacterID: "metan", Prominence: comic.ProminenceSecondary}}},
					}},
				}},
				{Tiers: []ports.ScriptTier{{Panels: []ports.ScriptPanel{{ID: "a4", VisualAnchor: "sky"}}}}},
			}},
			{Title: "Part", Pages: []ports.ScriptPage{
				{Tiers: []ports.ScriptTier{{Panels: []ports.ScriptPanel{{ID: "b1", VisualAnchor: "stairs",
					Dialogues: []comic.DialogueLine{{Text: "la la", Kind: comic.DialogueKindLyric}}}}}}},
			}},
		},
	}
}

func TestImportScriptKeepsTheCallersPagesAndLayouts(t *testing.T) {
	t.Parallel()
	state, err := newScriptRunner(t).ImportScript(context.Background(), twoChapterScript())
	if err != nil {
		t.Fatalf("ImportScript: %v", err)
	}
	if !state.IsProvidedScript() || !state.LaysOutPages() || state.Purpose != comic.PurposeComic {
		t.Errorf("source/composition/purpose = %q/%q/%q", state.ScriptSource, state.PageComposition, state.Purpose)
	}
	if state.Title != "Rooftop" || state.AspectRatio != "3:4" || state.Lang != "ja" || state.StyleMode != "cel" {
		t.Errorf("headline = %+v", state)
	}
	wantIDs := []string{"ch01-p01", "ch01-p02", "ch01-p03", "ch01-p04", "ch02-p01"}
	wantPages := []int{1, 1, 1, 2, 3}
	wantSources := []string{"a1", "a2", "a3", "a4", "b1"}
	if len(state.Panels) != len(wantIDs) {
		t.Fatalf("panels = %d, want %d", len(state.Panels), len(wantIDs))
	}
	for i, p := range state.Panels {
		if p.ID != wantIDs[i] || p.Page != wantPages[i] || p.SourceID != wantSources[i] {
			t.Errorf("panel %d = %s page %d source %s, want %s page %d source %s",
				i, p.ID, p.Page, p.SourceID, wantIDs[i], wantPages[i], wantSources[i])
		}
	}
	if got := state.Chapters[1].PanelIDs; !slices.Equal(got, []string{"ch02-p01"}) {
		t.Errorf("ch02 PanelIDs = %v", got)
	}

	first := state.PageLayoutFor(1)
	if first == nil || len(first.Tiers) != 2 || first.Tiers[0].Height != 3 || first.Tiers[1].Slots[0].Width != 6 {
		t.Fatalf("page 1 layout = %+v, want the script's tiers and weights", first)
	}
	if got := first.PanelIDs(); !slices.Equal(got, []string{"ch01-p01", "ch01-p02", "ch01-p03"}) {
		t.Errorf("page 1 layout panels = %v", got)
	}
	if len(state.PageLayouts) != 3 {
		t.Errorf("layouts = %d, want one per page", len(state.PageLayouts))
	}

	// The chapter script's cleanup: an empty prominence is primary, blank lines go, text is trimmed.
	p2 := state.PanelByID("ch01-p02")
	if p2.Characters[0].Prominence != comic.ProminencePrimary {
		t.Errorf("prominence = %q, want primary", p2.Characters[0].Prominence)
	}
	if len(p2.Dialogues) != 1 || p2.Dialogues[0].Text != "やあ" {
		t.Errorf("dialogues = %+v, want one trimmed line", p2.Dialogues)
	}
}

// A provided script's page breaks are the caller's: a later Repaginate-free path keeps them,
// and chapter script generation refuses the state rather than replacing them.
func TestChapterScriptRefusesAProvidedScript(t *testing.T) {
	t.Parallel()
	state, err := newScriptRunner(t).ImportScript(context.Background(), twoChapterScript())
	if err != nil {
		t.Fatalf("ImportScript: %v", err)
	}
	ai := &fakeContentGenerator{text: chapterJSON}
	r, _ := newChapterRunner(t, ai)
	if _, err := r.GenerateChapterScript(context.Background(), state, "ch01", ports.ChapterScriptOptions{Model: "m"}); !errors.Is(err, ports.ErrInvalidRequest) {
		t.Errorf("err = %v, want ErrInvalidRequest", err)
	}
	if ai.lastModel != "" {
		t.Error("the model was called for a provided script")
	}
}

func TestImportScriptDemotesUnknownCharactersLikeAChapterScript(t *testing.T) {
	t.Parallel()
	req := twoChapterScript()
	req.CharacterIDs = []string{"zundamon"}
	req.Chapters[0].Pages[0].Tiers[1].Panels[1].Dialogues = []comic.DialogueLine{{SpeakerID: "metan", Text: "hi"}}
	state, err := newScriptRunner(t).ImportScript(context.Background(), req)
	if err != nil {
		t.Fatalf("ImportScript: %v", err)
	}
	p3 := state.PanelByID("ch01-p03")
	if p3.Characters[0].Prominence != comic.ProminenceBackground {
		t.Errorf("off-cast prominence = %q, want background", p3.Characters[0].Prominence)
	}
	if line := p3.Dialogues[0]; line.SpeakerID != "" || line.Kind != comic.DialogueKindNarration {
		t.Errorf("off-cast speaker line = %+v, want narration", line)
	}
}

func TestImportScriptRejectsBadStructure(t *testing.T) {
	t.Parallel()
	anchor := "x"
	panel := func(id string) ports.ScriptPanel { return ports.ScriptPanel{ID: id, VisualAnchor: anchor} }
	page := func(tiers ...ports.ScriptTier) ports.ScriptRequest {
		return ports.ScriptRequest{Chapters: []ports.ScriptChapter{{Pages: []ports.ScriptPage{{Tiers: tiers}}}}}
	}
	tier := func(panels ...ports.ScriptPanel) ports.ScriptTier { return ports.ScriptTier{Panels: panels} }
	manyTiers := make([]ports.ScriptTier, comic.MaxLayoutTiers+1)
	for i := range manyTiers {
		manyTiers[i] = tier(panel(string(rune('a' + i))))
	}

	tests := map[string]ports.ScriptRequest{
		"no chapters":          {},
		"no pages":             {Chapters: []ports.ScriptChapter{{Title: "x"}}},
		"no tiers":             page(),
		"too many tiers":       page(manyTiers...),
		"empty tier":           page(tier()),
		"too many in a tier":   page(tier(panel("a"), panel("b"), panel("c"), panel("d"))),
		"too many on the page": page(tier(panel("a"), panel("b"), panel("c")), tier(panel("d"), panel("e"), panel("f")), tier(panel("g"), panel("h"), panel("i"))),
		"duplicate ID":         page(tier(panel("a"), panel("a"))),
		"blank ID":             page(tier(panel(" "))),
		"no visual anchor":     page(tier(ports.ScriptPanel{ID: "a"})),
		"weight out of range":  page(tier(ports.ScriptPanel{ID: "a", VisualAnchor: anchor, Width: 0.5})),
		"weights too uneven":   page(tier(ports.ScriptPanel{ID: "a", VisualAnchor: anchor, Width: 9}, ports.ScriptPanel{ID: "b", VisualAnchor: anchor, Width: 2})),
		"heights too uneven":   page(ports.ScriptTier{Height: 10, Panels: []ports.ScriptPanel{panel("a")}}, ports.ScriptTier{Height: 2, Panels: []ports.ScriptPanel{panel("b")}}),
		"unknown kind":         page(tier(ports.ScriptPanel{ID: "a", VisualAnchor: anchor, Dialogues: []comic.DialogueLine{{Text: "x", Kind: "whisper"}}})),
		"unknown prominence":   page(tier(ports.ScriptPanel{ID: "a", VisualAnchor: anchor, Characters: []comic.PanelCharacter{{CharacterID: "metan", Prominence: "star"}}})),
		"unknown composition":  {PageComposition: "hybrid", Chapters: page(tier(panel("a"))).Chapters},
		"unsupported ratio":    {AspectRatio: "7:5", Chapters: page(tier(panel("a"))).Chapters},
		"undefined cast":       {CharacterIDs: []string{"nobody"}, Chapters: page(tier(panel("a"))).Chapters},
	}
	for name, req := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := newScriptRunner(t).ImportScript(context.Background(), req)
			if !errors.Is(err, ports.ErrInvalidRequest) {
				t.Errorf("err = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// A panel whose page has a recorded layout is drawn at the accepted ratio nearest its slot,
// and the prompt is told that ratio; without a layout it is drawn at the page ratio.
func TestGeneratePanelDrawsAtTheShapeOfItsSlot(t *testing.T) {
	t.Parallel()
	state, err := newScriptRunner(t).ImportScript(context.Background(), twoChapterScript())
	if err != nil {
		t.Fatalf("ImportScript: %v", err)
	}
	prompt := &fakePanelPrompt{}
	r, gen, _ := newPanelRunner(t, prompt)

	for _, tc := range []struct {
		panel, want string
	}{
		{"ch01-p01", "5:4"}, // a full-width tier, 3/5 of a 3:4 page
		{"ch01-p02", "5:4"}, // 60% of the lower tier (about 1.12:1, just past the midpoint to 5:4)
		{"ch01-p04", "3:4"}, // a page of one panel is the page's own shape
	} {
		state, err = r.GeneratePanel(context.Background(), state, tc.panel, ports.GenerateOptions{Model: "m", AspectRatio: "3:4", OutputDir: "gs://b/out"})
		if err != nil {
			t.Fatalf("GeneratePanel(%s): %v", tc.panel, err)
		}
		slot, _ := ports.SlotAspectRatio(state, tc.panel, "3:4")
		if gen.lastReq.AspectRatio != tc.want || prompt.data.AspectRatio != tc.want || slot != tc.want {
			t.Errorf("%s: requested %q, prompt %q, SlotAspectRatio %q; want %q",
				tc.panel, gen.lastReq.AspectRatio, prompt.data.AspectRatio, slot, tc.want)
		}
		if rec := state.PanelByID(tc.panel).Generation; rec.AspectRatio != tc.want {
			t.Errorf("%s: recorded ratio %q, want %q", tc.panel, rec.AspectRatio, tc.want)
		}
	}

	if prompt.data.PageComposition != comic.PageCompositionLayout || prompt.data.Lang != "ja" {
		t.Errorf("prompt composition/lang = %q/%q, want the state's", prompt.data.PageComposition, prompt.data.Lang)
	}

	plain := panelTestState()
	if _, err := r.GeneratePanel(context.Background(), plain, "ch01-p01", ports.GenerateOptions{Model: "m", AspectRatio: "3:4"}); err != nil {
		t.Fatal(err)
	}
	if gen.lastReq.AspectRatio != "3:4" {
		t.Errorf("without a layout: ratio %q, want the page's 3:4", gen.lastReq.AspectRatio)
	}
}

// weighWide makes a "wide" shot heavy, the way an app's weigher reads its shot vocabulary.
type weighWide struct{}

func (weighWide) PanelWeight(panel, _ *comic.Panel, _ bool) float64 {
	if strings.Contains(panel.Shot, "wide") {
		return 2.2
	}
	return 1
}

// A generated chapter gets its pages' layouts when it is written, before any panel is drawn,
// weighed by the caller's weigher.
func TestGenerateChapterScriptPlansItsPageLayouts(t *testing.T) {
	t.Parallel()
	ai := &fakeContentGenerator{text: chapterJSON}
	cm, err := characterkit.NewCharacters([]comic.Character{{ID: "zundamon", Name: "z", VisualCues: []string{"c"}, IsDefault: true}, {ID: "metan", Name: "m", VisualCues: []string{"c"}}})
	if err != nil {
		t.Fatal(err)
	}
	r := NewChapterScriptRunner(&fakeScriptPrompt{}, ai, cm, 0, 0, weighWide{})
	state, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01", ports.ChapterScriptOptions{Model: "m"})
	if err != nil {
		t.Fatalf("GenerateChapterScript: %v", err)
	}
	layout := state.PageLayoutFor(1)
	if layout == nil {
		t.Fatal("page 1 has no layout")
	}
	if got := layout.PanelIDs(); !slices.Equal(got, []string{"ch01-p01", "ch01-p02"}) {
		t.Errorf("layout panels = %v", got)
	}
	// Two panels: the wide one (2.2 + nothing else) is heavier, so the tier tilts or splits.
	if len(layout.Tiers) == 1 && layout.Tiers[0].Slots[0].Width <= layout.Tiers[0].Slots[1].Width {
		t.Errorf("layout = %+v, want the wide panel to get more room", layout)
	}
}

// Page composition hands the prompt the page's layout: the recorded one, or a planned one
// for a page that has none.
func TestComposePageHandsThePromptItsLayout(t *testing.T) {
	t.Parallel()
	prompt := &fakePagePrompt{}
	r, _, _ := newPageRunner(t, prompt)
	state := pageTestState()
	if _, err := r.ComposePage(context.Background(), state, 1, ports.GenerateOptions{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if prompt.data.Layout == nil || !slices.Equal(prompt.data.Layout.PanelIDs(), []string{"ch01-p01", "ch01-p02"}) {
		t.Fatalf("planned layout = %+v, want the page's two panels", prompt.data.Layout)
	}
	if state.PageLayoutFor(1) != nil {
		t.Error("a layout planned for a model-composed page was recorded")
	}

	recorded := comic.PageLayout{Page: 1, Tiers: []comic.LayoutTier{
		{Slots: []comic.LayoutSlot{{PanelID: "ch01-p01"}}}, {Slots: []comic.LayoutSlot{{PanelID: "ch01-p02"}}},
	}}
	state.SetPageLayout(recorded)
	if _, err := r.ComposePage(context.Background(), state, 1, ports.GenerateOptions{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if len(prompt.data.Layout.Tiers) != 2 {
		t.Errorf("layout = %+v, want the recorded one", prompt.data.Layout)
	}
}

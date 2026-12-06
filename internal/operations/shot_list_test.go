package operations

import (
	"context"
	"errors"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

func newShotListRunner(t *testing.T) *ShotListRunner {
	t.Helper()
	cm, err := characterkit.NewCharacters([]comic.Character{
		{ID: "zundamon", Name: "ずんだもん", ReferenceURL: "gs://b/zunda.png", VisualCues: []string{"cue"}, IsDefault: true},
		{ID: "metan", Name: "めたん", ReferenceURL: "gs://b/metan.png", VisualCues: []string{"cue"}},
		{ID: "tsumugi", Name: "つむぎ", ReferenceURL: "gs://b/tsumugi.png", VisualCues: []string{"cue"}},
		{ID: "ritsu", Name: "りつ", ReferenceURL: "gs://b/ritsu.png", VisualCues: []string{"cue"}},
	})
	if err != nil {
		t.Fatalf("NewCharacters failed: %v", err)
	}
	return NewShotListRunner(cm)
}

func TestImportShotListBuildsOneKeyframeChapter(t *testing.T) {
	t.Parallel()
	r := newShotListRunner(t)

	state, err := r.ImportShotList(context.Background(), ports.ShotListRequest{
		Title:        "Night drive",
		CharacterIDs: []string{"zundamon"},
		AspectRatio:  "16:9",
		StyleMode:    "cel",
		Lang:         "en",
		Shots: []ports.Shot{
			{ID: "c01", Shot: "wide", Setting: "highway at night", VisualAnchor: "city lights streak past",
				Characters: []comic.PanelCharacter{{CharacterID: "zundamon"}}},
			{ID: " c02 ", Shot: "close-up", VisualAnchor: "hands on the wheel"},
		},
	})
	if err != nil {
		t.Fatalf("ImportShotList: %v", err)
	}

	if !state.IsKeyframes() || state.Purpose != comic.PurposeKeyframes {
		t.Errorf("Purpose = %q, want %q", state.Purpose, comic.PurposeKeyframes)
	}
	if state.Title != "Night drive" || state.AspectRatio != "16:9" || state.StyleMode != "cel" || state.Lang != "en" {
		t.Errorf("state headline = %+v, want the request's title, ratio, style and lang", state)
	}
	if len(state.Chapters) != 1 || state.Chapters[0].ID != "ch01" {
		t.Fatalf("Chapters = %+v, want one chapter ch01", state.Chapters)
	}
	if got := state.Chapters[0].PanelIDs; len(got) != 2 || got[0] != "ch01-p01" || got[1] != "ch01-p02" {
		t.Errorf("PanelIDs = %v, want [ch01-p01 ch01-p02]", got)
	}
	if len(state.Panels) != 2 {
		t.Fatalf("Panels = %d, want 2", len(state.Panels))
	}
	first, second := state.Panels[0], state.Panels[1]
	if first.SourceID != "c01" || second.SourceID != "c02" {
		t.Errorf("SourceIDs = %q, %q, want c01, c02 (trimmed)", first.SourceID, second.SourceID)
	}
	if first.Shot != "wide" || first.Setting != "highway at night" || first.VisualAnchor != "city lights streak past" {
		t.Errorf("first panel = %+v, want the cut's shot, setting and anchor", first)
	}
	// An empty prominence is the cut's subject.
	if first.Characters[0].Prominence != comic.ProminencePrimary {
		t.Errorf("Prominence = %q, want primary for an empty value", first.Characters[0].Prominence)
	}
	// A keyframe is not part of a page.
	if first.Page != 0 || len(state.Pages) != 0 {
		t.Errorf("Page = %d, Pages = %v, want no pagination", first.Page, state.Pages)
	}
	if first.Dialogues == nil || len(first.Dialogues) != 0 {
		t.Errorf("Dialogues = %#v, want an empty list", first.Dialogues)
	}
}

// TestImportShotListAppliesTheChapterScriptCleanup pins that a caller's cuts go through the
// same rules as AI-written panels: an ID outside the cast or the roster draws no reference,
// and the referenced characters are capped.
func TestImportShotListAppliesTheChapterScriptCleanup(t *testing.T) {
	t.Parallel()
	r := newShotListRunner(t)

	state, err := r.ImportShotList(context.Background(), ports.ShotListRequest{
		CharacterIDs: []string{"zundamon", "metan", "tsumugi", "ritsu"},
		Shots: []ports.Shot{{
			ID: "crowd", VisualAnchor: "everyone on stage",
			Characters: []comic.PanelCharacter{
				{CharacterID: "zundamon", Prominence: comic.ProminenceSecondary},
				{CharacterID: "metan", Prominence: comic.ProminenceSecondary},
				{CharacterID: "tsumugi", Prominence: comic.ProminenceSecondary},
				{CharacterID: "ritsu", Prominence: comic.ProminencePrimary},
				{CharacterID: "stranger", Prominence: comic.ProminencePrimary},
			},
		}},
	})
	if err != nil {
		t.Fatalf("ImportShotList: %v", err)
	}
	got := map[string]string{}
	for _, pc := range state.Panels[0].Characters {
		got[pc.CharacterID] = pc.Prominence
	}
	want := map[string]string{
		"ritsu":    comic.ProminencePrimary,    // primaries are kept first
		"zundamon": comic.ProminenceSecondary,  // then the earliest secondaries
		"metan":    comic.ProminenceSecondary,  //
		"tsumugi":  comic.ProminenceBackground, // over the cap of three
		"stranger": comic.ProminenceBackground, // not in the roster
	}
	for id, prominence := range want {
		if got[id] != prominence {
			t.Errorf("%s prominence = %q, want %q", id, got[id], prominence)
		}
	}

	// Outside the cast is unknown too, even when the roster defines her.
	state, err = r.ImportShotList(context.Background(), ports.ShotListRequest{
		CharacterIDs: []string{"zundamon"},
		Shots:        []ports.Shot{{ID: "c1", VisualAnchor: "a", Characters: []comic.PanelCharacter{{CharacterID: "metan"}}}},
	})
	if err != nil {
		t.Fatalf("ImportShotList: %v", err)
	}
	if p := state.Panels[0].Characters[0].Prominence; p != comic.ProminenceBackground {
		t.Errorf("off-cast character prominence = %q, want background", p)
	}
}

func TestImportShotListRejectsInvalidLists(t *testing.T) {
	t.Parallel()
	r := newShotListRunner(t)
	anchor := "something happens"

	cases := map[string]ports.ShotListRequest{
		"no shots":           {},
		"blank ID":           {Shots: []ports.Shot{{ID: " ", VisualAnchor: anchor}}},
		"duplicate ID":       {Shots: []ports.Shot{{ID: "a", VisualAnchor: anchor}, {ID: " a", VisualAnchor: anchor}}},
		"no visual anchor":   {Shots: []ports.Shot{{ID: "a"}}},
		"undefined cast":     {CharacterIDs: []string{"nobody"}, Shots: []ports.Shot{{ID: "a", VisualAnchor: anchor}}},
		"unsupported ratio":  {AspectRatio: "2:1", Shots: []ports.Shot{{ID: "a", VisualAnchor: anchor}}},
		"unknown prominence": {Shots: []ports.Shot{{ID: "a", VisualAnchor: anchor, Characters: []comic.PanelCharacter{{CharacterID: "zundamon", Prominence: "star"}}}}},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := r.ImportShotList(context.Background(), req); !errors.Is(err, ports.ErrInvalidRequest) {
				t.Errorf("err = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// TestKeyframeStatesRefuseScriptAndPages pins that a keyframe state's panels are the
// caller's: a chapter script would replace them, and they have no pages.
func TestKeyframeStatesRefuseScriptAndPages(t *testing.T) {
	t.Parallel()
	state, err := newShotListRunner(t).ImportShotList(context.Background(), ports.ShotListRequest{
		Shots: []ports.Shot{{ID: "a", VisualAnchor: "a still"}},
	})
	if err != nil {
		t.Fatalf("ImportShotList: %v", err)
	}

	chapterRunner, _ := newChapterRunner(t, &fakeContentGenerator{})
	if _, err := chapterRunner.GenerateChapterScript(context.Background(), state, "ch01", ports.ChapterScriptOptions{Model: "m"}); !errors.Is(err, ports.ErrInvalidRequest) {
		t.Errorf("GenerateChapterScript err = %v, want ErrInvalidRequest", err)
	}
	pageRunner, _, _ := newPageRunner(t, &fakePagePrompt{})
	if _, err := pageRunner.ComposePage(context.Background(), state, 1, ports.GenerateOptions{Model: "m"}); !errors.Is(err, ports.ErrInvalidRequest) {
		t.Errorf("ComposePage err = %v, want ErrInvalidRequest", err)
	}
	if _, err := pageRunner.ComposeAllPages(context.Background(), state, ports.BatchOptions{Model: "m"}); !errors.Is(err, ports.ErrInvalidRequest) {
		t.Errorf("ComposeAllPages err = %v, want ErrInvalidRequest", err)
	}
}

// TestKeyframePanelsReachThePromptWithPurposeAndRatio pins the two fields a prompt
// implementation needs to draw a full-frame still instead of a comic panel.
func TestKeyframePanelsReachThePromptWithPurposeAndRatio(t *testing.T) {
	t.Parallel()
	state, err := newShotListRunner(t).ImportShotList(context.Background(), ports.ShotListRequest{
		AspectRatio: "16:9",
		Shots:       []ports.Shot{{ID: "a", VisualAnchor: "a still", Characters: []comic.PanelCharacter{{CharacterID: "zundamon"}}}},
	})
	if err != nil {
		t.Fatalf("ImportShotList: %v", err)
	}
	prompt := &fakePanelPrompt{}
	r, _, _ := newPanelRunner(t, prompt)
	if _, err := r.GenerateAllPanels(context.Background(), state, ports.BatchOptions{
		Model: "m", AspectRatio: state.AspectRatio, OutputDir: "gs://bucket/out",
	}); err != nil {
		t.Fatalf("GenerateAllPanels: %v", err)
	}
	if prompt.data == nil {
		t.Fatal("PanelPrompt was not called")
	}
	if prompt.data.Purpose != comic.PurposeKeyframes || prompt.data.AspectRatio != "16:9" {
		t.Errorf("PanelPromptData Purpose / AspectRatio = %q / %q, want keyframes / 16:9",
			prompt.data.Purpose, prompt.data.AspectRatio)
	}
	if state.Panels[0].Generation == nil {
		t.Error("the keyframe panel was not generated")
	}
}

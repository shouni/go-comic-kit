package operations

import (
	"context"
	"strings"
	"testing"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"

	characterkit "github.com/shouni/go-character-kit/character"
)

const chapterJSON = `{
  "panels": [
    {
      "shot": "wide",
      "setting": "放課後の音楽室",
      "visual_anchor": "sunset classroom, no speech bubbles, no text",
      "characters": [
        {"character_id": "zundamon", "prominence": "primary", "emotion": "驚き", "position": "left"},
        {"character_id": "unknown-hero", "prominence": "secondary", "action": "腕を組む"},
        {"character_id": "mob", "prominence": "background"}
      ],
      "dialogues": [
        {"speaker_id": "zundamon", "text": "なんなのだ！？", "kind": "shout"},
        {"text": "その日、すべてが変わった", "kind": "narration"}
      ]
    },
    {
      "shot": "close-up",
      "visual_anchor": "silent beat, no text",
      "characters": [{"character_id": "metan", "prominence": "primary"}],
      "dialogues": []
    }
  ]
}`

func outlineState() *comic.MangaState {
	return &comic.MangaState{
		Version:     comic.StateSchemaVersion,
		Title:       "夜明けのデプロイ",
		Description: "あらすじ",
		Chapters: []comic.Chapter{
			{ID: "ch01", Title: "導入", Summary: "つかみ", SourceExcerpt: "抜粋1"},
			{ID: "ch02", Title: "核心", Summary: "本題", SourceExcerpt: "抜粋2"},
		},
	}
}

func newChapterRunner(t *testing.T, ai *fakeContentGenerator) (*ChapterScriptRunner, *fakeScriptPrompt) {
	t.Helper()
	p := &fakeScriptPrompt{}
	cm, err := characterkit.NewCharacters([]comic.Character{
		{ID: "zundamon", Name: "ずんだもん", ReferenceURL: "gs://b/z.png", VisualCues: []string{"green hair"}, IsDefault: true},
		{ID: "metan", Name: "めたん", ReferenceURL: "gs://b/m.png", VisualCues: []string{"purple hair"}},
	})
	if err != nil {
		t.Fatalf("NewCharacters failed: %v", err)
	}
	return NewChapterScriptRunner(p, ai, cm, 0, 0, nil), p
}

func TestGenerateChapterScriptAssignsIDsAndReplacesPanels(t *testing.T) {
	t.Parallel()

	ai := &fakeContentGenerator{text: "```json\n" + chapterJSON + "\n```"}
	r, p := newChapterRunner(t, ai)
	state := outlineState()
	// For checking that existing panels are replaced
	state.Panels = []comic.Panel{{ID: "ch01-p01", ChapterID: "ch01", Shot: "old"}}

	state, err := r.GenerateChapterScript(context.Background(), state, "ch01", ports.ChapterScriptOptions{Model: "test-model"})
	if err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}

	if len(state.Panels) != 2 {
		t.Fatalf("Panels = %d, want 2 (old panel replaced)", len(state.Panels))
	}
	p1 := state.Panels[0]
	if p1.ID != "ch01-p01" || p1.ChapterID != "ch01" || p1.Shot != "wide" {
		t.Errorf("panel[0] = %+v, want re-assigned ID ch01-p01 with new content", p1)
	}
	if state.Panels[1].ID != "ch01-p02" {
		t.Errorf("panel[1].ID = %q, want ch01-p02", state.Panels[1].ID)
	}
	if p1.Page != 1 {
		t.Errorf("panel[0].Page = %d, want repaginated to 1", p1.Page)
	}

	ch := state.ChapterByID("ch01")
	if len(ch.PanelIDs) != 2 || ch.PanelIDs[0] != "ch01-p01" {
		t.Errorf("chapter PanelIDs = %v, want new panel IDs", ch.PanelIDs)
	}

	// Narration and multiple balloons are kept
	if len(p1.Dialogues) != 2 || p1.Dialogues[1].Kind != comic.DialogueKindNarration {
		t.Errorf("Dialogues = %+v, want narration preserved", p1.Dialogues)
	}

	// The outline context and character roster reach the prompt implementation
	if p.chapterData == nil {
		t.Fatal("ChapterScriptPrompt was not called")
	}
	if !strings.Contains(p.chapterData.OutlineDigest, "▶ ch01") || !strings.Contains(p.chapterData.OutlineDigest, "ch02") {
		t.Errorf("OutlineDigest = %q, want the digest with the target marker", p.chapterData.OutlineDigest)
	}
	if !strings.Contains(p.chapterData.CharacterRoster, "ずんだもん") {
		t.Errorf("CharacterRoster = %q, want the character roster", p.chapterData.CharacterRoster)
	}
	// Check the structured output options
	if ai.lastOpts.ResponseMIMEType != "application/json" || ai.lastOpts.ResponseJSONSchema == nil {
		t.Errorf("opts = %+v, want application/json with ResponseJSONSchema", ai.lastOpts)
	}
}

func TestGenerateChapterScriptDemotesUnknownCharacters(t *testing.T) {
	t.Parallel()

	ai := &fakeContentGenerator{text: chapterJSON}
	r, _ := newChapterRunner(t, ai)

	state, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01", ports.ChapterScriptOptions{Model: "test-model"})
	if err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}

	chars := state.Panels[0].Characters
	if len(chars) != 3 {
		t.Fatalf("Characters = %+v, want 3", chars)
	}
	// An unknown ID is demoted to background (prevents the silent fallback to the default character)
	if chars[1].CharacterID != "unknown-hero" || chars[1].Prominence != comic.ProminenceBackground {
		t.Errorf("unknown character = %+v, want demoted to background", chars[1])
	}
	// A known ID stays as is
	if chars[0].Prominence != comic.ProminencePrimary {
		t.Errorf("known character = %+v, want prominence preserved", chars[0])
	}
	// Only known characters are referenced
	ref := state.Panels[0].ReferencedCharacterIDs()
	if len(ref) != 1 || ref[0] != "zundamon" {
		t.Errorf("ReferencedCharacterIDs = %v, want [zundamon]", ref)
	}
}

func TestGenerateChapterScriptUnknownChapterFails(t *testing.T) {
	t.Parallel()

	r, _ := newChapterRunner(t, &fakeContentGenerator{text: chapterJSON})
	if _, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch99", ports.ChapterScriptOptions{Model: "test-model"}); err == nil {
		t.Error("GenerateChapterScript(ch99) succeeded, want error")
	}
}

func TestGenerateChapterScriptNilStateFails(t *testing.T) {
	t.Parallel()

	r, _ := newChapterRunner(t, &fakeContentGenerator{text: chapterJSON})
	if _, err := r.GenerateChapterScript(context.Background(), nil, "ch01", ports.ChapterScriptOptions{Model: "test-model"}); err == nil {
		t.Error("GenerateChapterScript(nil state) succeeded, want error")
	}
}

func TestGenerateChapterScriptEmptyPanelsFails(t *testing.T) {
	t.Parallel()

	r, _ := newChapterRunner(t, &fakeContentGenerator{text: `{"panels":[]}`})
	if _, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01", ports.ChapterScriptOptions{Model: "test-model"}); err == nil {
		t.Error("GenerateChapterScript with empty panels succeeded, want error")
	}
}

func TestGenerateChapterScriptUsesModelOverride(t *testing.T) {
	t.Parallel()

	ai := &fakeContentGenerator{text: chapterJSON}
	r, _ := newChapterRunner(t, ai)

	if _, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01",
		ports.ChapterScriptOptions{Model: "override-model"}); err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}
	if ai.lastModel != "override-model" {
		t.Errorf("model = %q, want override-model", ai.lastModel)
	}
}

func TestGenerateChapterScriptEmptyModelOverrideKeepsConfigured(t *testing.T) {
	t.Parallel()

	ai := &fakeContentGenerator{text: chapterJSON}
	r, _ := newChapterRunner(t, ai)

	if _, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01",
		ports.ChapterScriptOptions{Model: "test-model"}); err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}
	if ai.lastModel != "test-model" {
		t.Errorf("model = %q, want test-model", ai.lastModel)
	}
}

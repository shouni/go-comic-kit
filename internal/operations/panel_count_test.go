package operations

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/shouni/genai-kit/gemini"
	"github.com/shouni/go-comic-kit/ports"
)

// seqGenerator answers each call with the next text, repeating the last one.
type seqGenerator struct {
	mu    sync.Mutex
	texts []string
	calls int
}

func (g *seqGenerator) Generate(_ context.Context, _ string, _ string, _ []gemini.Attachment, _ gemini.GenerateOptions) (*gemini.Response, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	text := g.texts[min(g.calls, len(g.texts)-1)]
	g.calls++
	return &gemini.Response{Text: text}, nil
}

// panelsJSON is a chapter script answer with n panels; the panel at feature (1-based, 0 for
// none) is marked as the page's feature panel.
func panelsJSON(n, feature int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"shot":"medium","visual_anchor":"panel %d","feature":%t,"characters":[],"dialogues":[]}`, i+1, i+1 == feature)
	}
	return `{"panels":[` + strings.Join(parts, ",") + `]}`
}

// An exact count reaches the prompt and is met in one call when the model complies; the
// feature mark the model wrote is kept on the panel.
func TestChapterScriptWritesTheAskedPanelCount(t *testing.T) {
	t.Parallel()
	ai := &seqGenerator{texts: []string{panelsJSON(6, 4)}}
	p := &fakeScriptPrompt{}
	r := NewChapterScriptRunner(p, ai, workCast(t), 8, 8, nil)

	state, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01",
		ports.ChapterScriptOptions{Model: "m", PanelCount: 6})
	if err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}
	if p.chapterData.PanelCount != 6 {
		t.Errorf("prompt PanelCount = %d, want 6", p.chapterData.PanelCount)
	}
	if len(state.Panels) != 6 || ai.calls != 1 {
		t.Fatalf("panels = %d after %d calls, want 6 after 1", len(state.Panels), ai.calls)
	}
	if !state.Panels[3].Feature || state.Panels[0].Feature {
		t.Errorf("feature marks = %v, want only panel 4", []bool{state.Panels[0].Feature, state.Panels[3].Feature})
	}
	layout := state.PageLayoutFor(1)
	if layout == nil {
		t.Fatal("page 1 has no planned layout")
	}
	for _, tier := range layout.Tiers {
		for _, slot := range tier.Slots {
			if slot.PanelID == state.Panels[3].ID && len(tier.Slots) != 1 {
				t.Errorf("tiers = %+v, want the marked panel in a tier of its own", layout.Tiers)
			}
		}
	}
}

// A wrong number is asked once more; a longer second answer is cut to the count and a
// shorter one fails, since a page planned for six would be another page with five.
func TestChapterScriptAsksAgainForAWrongPanelCount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		texts   []string
		want    int
		wantErr bool
	}{
		{"second answer right", []string{panelsJSON(5, 0), panelsJSON(6, 0)}, 6, false},
		{"still too many", []string{panelsJSON(7, 0), panelsJSON(8, 0)}, 6, false},
		{"still too few", []string{panelsJSON(5, 0), panelsJSON(4, 0)}, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ai := &seqGenerator{texts: tc.texts}
			r := NewChapterScriptRunner(&fakeScriptPrompt{}, ai, workCast(t), 8, 8, nil)
			state, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01",
				ports.ChapterScriptOptions{Model: "m", PanelCount: 6})
			if ai.calls != 2 {
				t.Errorf("calls = %d, want 2", ai.calls)
			}
			if tc.wantErr {
				if !errors.Is(err, ports.ErrGeneration) {
					t.Errorf("err = %v, want ErrGeneration", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("GenerateChapterScript failed: %v", err)
			}
			if len(state.Panels) != tc.want {
				t.Errorf("panels = %d, want %d", len(state.Panels), tc.want)
			}
		})
	}
}

// The count recorded on the work applies when the call names none, and a count over the
// chapter's limit is refused before the model is called.
func TestChapterScriptPanelCountComesFromTheWork(t *testing.T) {
	t.Parallel()
	ai := &seqGenerator{texts: []string{panelsJSON(4, 0)}}
	p := &fakeScriptPrompt{}
	r := NewChapterScriptRunner(p, ai, workCast(t), 8, 8, nil)
	state := outlineState()
	state.PanelCount = 4
	if _, err := r.GenerateChapterScript(context.Background(), state, "ch01", ports.ChapterScriptOptions{Model: "m"}); err != nil {
		t.Fatalf("GenerateChapterScript failed: %v", err)
	}
	if p.chapterData.PanelCount != 4 {
		t.Errorf("prompt PanelCount = %d, want the work's 4", p.chapterData.PanelCount)
	}

	ai.calls = 0
	_, err := r.GenerateChapterScript(context.Background(), outlineState(), "ch01",
		ports.ChapterScriptOptions{Model: "m", MaxPanels: 5, PanelCount: 6})
	if !errors.Is(err, ports.ErrInvalidRequest) || ai.calls != 0 {
		t.Errorf("err = %v after %d calls, want ErrInvalidRequest before any call", err, ai.calls)
	}
}

func TestGenerateOutlineRecordsThePanelCount(t *testing.T) {
	t.Parallel()
	ai := &fakeContentGenerator{text: `{"title":"t","description":"d","chapters":[{"title":"c","summary":"s","source_excerpt":"e"}]}`}
	r := NewOutlineRunner(&fakeScriptPrompt{}, ai, nil, workCast(t), 0)
	state, err := r.GenerateOutline(context.Background(), ports.OutlineRequest{SourceText: "x", Model: "m", PanelCount: 6})
	if err != nil {
		t.Fatalf("GenerateOutline failed: %v", err)
	}
	if state.PanelCount != 6 {
		t.Errorf("PanelCount = %d, want 6", state.PanelCount)
	}
	if _, err := r.GenerateOutline(context.Background(), ports.OutlineRequest{SourceText: "x", Model: "m", PanelCount: -1}); !errors.Is(err, ports.ErrInvalidRequest) {
		t.Errorf("err = %v, want ErrInvalidRequest for a negative count", err)
	}
}

func TestChapterScriptSchemaAsksForTheFeatureMark(t *testing.T) {
	t.Parallel()
	panels := chapterScriptSchema()["properties"].(map[string]any)["panels"].(map[string]any)
	item := panels["items"].(map[string]any)["properties"].(map[string]any)
	if item["feature"].(map[string]any)["type"] != "boolean" {
		t.Errorf("feature = %v, want a boolean", item["feature"])
	}
}

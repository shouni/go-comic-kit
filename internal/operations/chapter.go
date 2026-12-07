package operations

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/go-comic-kit/ports"
)

// ChapterScriptRunner runs per-chapter script generation (the GenerateChapterScript operation).
type ChapterScriptRunner struct {
	prompt           ports.ChapterScriptPrompt
	aiClient         StructuredGenerator
	characters       *comic.Characters
	maxPanels        int
	maxPanelsPerPage int
	weigher          ports.PanelWeigher
}

var _ ports.ChapterScriptGenerator = (*ChapterScriptRunner)(nil)

// NewChapterScriptRunner initializes the runner with its dependencies injected. Values of
// 0 or less use ports.DefaultMaxPanelsPerChapter / comic.DefaultMaxPanelsPerPage. weigher
// plans the layouts of the chapter's pages; nil weighs every panel 1.0.
func NewChapterScriptRunner(
	prompt ports.ChapterScriptPrompt,
	aiClient StructuredGenerator,
	characters *comic.Characters,
	maxPanels int,
	maxPanelsPerPage int,
	weigher ports.PanelWeigher,
) *ChapterScriptRunner {
	if maxPanels <= 0 {
		maxPanels = ports.DefaultMaxPanelsPerChapter
	}
	if maxPanelsPerPage <= 0 {
		maxPanelsPerPage = comic.DefaultMaxPanelsPerPage
	}
	return &ChapterScriptRunner{
		prompt:           prompt,
		aiClient:         aiClient,
		characters:       characters,
		maxPanels:        maxPanels,
		maxPanelsPerPage: maxPanelsPerPage,
		weigher:          weigher,
	}
}

// chapterScriptResponse is the schema of the AI response for chapter script generation.
// A Panel's ID / ChapterID / Page are assigned by the system, so the AI does not output them.
type chapterScriptResponse struct {
	Panels []struct {
		Shot         string                 `json:"shot"`
		Setting      string                 `json:"setting"`
		VisualAnchor string                 `json:"visual_anchor"`
		Feature      bool                   `json:"feature"`
		Characters   []comic.PanelCharacter `json:"characters"`
		Dialogues    []comic.DialogueLine   `json:"dialogues"`
	} `json:"panels"`
}

// GenerateChapterScript generates the panels of the given chapter with the whole outline
// as context, replaces that chapter's existing panels and returns the state (idempotent).
func (r *ChapterScriptRunner) GenerateChapterScript(ctx context.Context, state *comic.MangaState, chapterID string, opts ports.ChapterScriptOptions) (*comic.MangaState, error) {
	if state == nil {
		return nil, fmt.Errorf("%w: state is nil (run GenerateOutline first)", ports.ErrInvalidRequest)
	}
	if state.IsKeyframes() {
		// Its panels are the caller's imported cuts; a generated script would replace them.
		return nil, fmt.Errorf("%w: a keyframe state has no chapter script to generate", ports.ErrInvalidRequest)
	}
	if state.IsProvidedScript() {
		// The caller wrote the script, page breaks and layouts; a generated chapter would replace them.
		return nil, fmt.Errorf("%w: a provided script has no chapter script to generate", ports.ErrInvalidRequest)
	}
	chapter := state.ChapterByID(chapterID)
	if chapter == nil {
		return nil, fmt.Errorf("%w: chapter %q", ports.ErrNotFound, chapterID)
	}

	maxPanels := r.maxPanels
	if opts.MaxPanels > 0 {
		maxPanels = opts.MaxPanels
	}
	panelCount := opts.PanelCount
	if panelCount == 0 {
		panelCount = state.PanelCount
	}
	if panelCount < 0 || panelCount > maxPanels {
		return nil, fmt.Errorf("%w: panel count %d is outside 1..%d (the chapter's limit)", ports.ErrInvalidRequest, panelCount, maxPanels)
	}

	data := &ports.ChapterPromptData{
		WorkTitle:       state.Title,
		WorkDescription: state.Description,
		OutlineDigest:   outlineDigest(state.Chapters, chapterID),
		Chapter:         *chapter,
		CharacterRoster: characterRoster(r.characters, state.Cast),
		MaxPanels:       maxPanels,
		PanelCount:      panelCount,
		Lang:            state.Lang,
	}
	finalPrompt, err := r.prompt.BuildChapterScript(state.ScriptMode, data)
	if err != nil {
		return nil, fmt.Errorf("%w: build chapter script prompt: %w", ports.ErrGeneration, err)
	}

	if err := requireModel(opts.Model, "chapter script"); err != nil {
		return nil, err
	}
	parsed, err := r.generatePanels(ctx, opts.Model, finalPrompt, chapterID, panelCount)
	if err != nil {
		return nil, err
	}
	if len(parsed.Panels) > maxPanels {
		slog.WarnContext(ctx, "truncating panels over the limit",
			"chapter", chapterID, "got", len(parsed.Panels), "max", maxPanels)
		parsed.Panels = parsed.Panels[:maxPanels]
	}

	panels := make([]comic.Panel, 0, len(parsed.Panels))
	for i, p := range parsed.Panels {
		panels = append(panels, comic.Panel{
			ID:           fmt.Sprintf("%s-p%02d", chapterID, i+1),
			ChapterID:    chapterID,
			Shot:         p.Shot,
			Setting:      p.Setting,
			VisualAnchor: p.VisualAnchor,
			Feature:      p.Feature,
			Characters:   normalizePanelCharacters(ctx, r.characters, state, chapterID, p.Characters),
			Dialogues:    normalizeDialogues(ctx, r.characters, state, chapterID, p.Dialogues),
		})
	}

	if !state.ReplaceChapterPanels(chapterID, panels) {
		return nil, fmt.Errorf("%w: chapter %q", ports.ErrNotFound, chapterID)
	}
	perPage := r.maxPanelsPerPage
	if opts.MaxPanelsPerPage > 0 {
		perPage = min(opts.MaxPanelsPerPage, comic.MaxLayoutPanels)
	}
	state.Repaginate(perPage)
	// The layout is decided now, before any panel is drawn, so each panel can be drawn at the
	// shape of its slot (see PanelImageRunner). Repaginate dropped the layouts it invalidated;
	// only those (this chapter's pages) are planned again.
	planMissingLayouts(state, r.weigher, state.PagesForChapter(chapterID))
	state.UpdatedAt = time.Now().UTC()

	slog.InfoContext(ctx, "ChapterScriptRunner: generated chapter script",
		"chapter", chapterID, "panels", len(panels))
	return state, nil
}

// generatePanels asks the model for the chapter's panels. With a panel count it asks once
// more when the answer has a different number, then cuts a longer answer to the count and
// fails on a shorter one: a page planned for six panels with five would be a different page.
func (r *ChapterScriptRunner) generatePanels(ctx context.Context, model, prompt, chapterID string, panelCount int) (*chapterScriptResponse, error) {
	attempts := 1
	if panelCount > 0 {
		attempts = 2
	}
	var parsed *chapterScriptResponse
	for attempt := 1; attempt <= attempts; attempt++ {
		slog.InfoContext(ctx, "ChapterScriptRunner: calling the Gemini API",
			"model", model, "chapter", chapterID, "attempt", attempt)
		resp, err := r.aiClient.Generate(ctx, model, prompt, nil, buildJSONGenerateOptions(chapterScriptSchema()))
		if err != nil {
			return nil, fmt.Errorf("%w: generate script for chapter %q: %w", ports.ErrGeneration, chapterID, err)
		}
		got, err := parseJSONResponse[chapterScriptResponse](resp.Text)
		if err != nil {
			return nil, err
		}
		parsed = &got
		if len(parsed.Panels) == 0 {
			return nil, fmt.Errorf("%w: chapter %q has no panels (the AI response has no panels)", ports.ErrGeneration, chapterID)
		}
		if panelCount == 0 || len(parsed.Panels) == panelCount {
			return parsed, nil
		}
		slog.WarnContext(ctx, "chapter script has a different number of panels than asked",
			"chapter", chapterID, "got", len(parsed.Panels), "want", panelCount, "attempt", attempt)
	}
	if len(parsed.Panels) < panelCount {
		return nil, fmt.Errorf("%w: chapter %q has %d panels, want %d", ports.ErrGeneration, chapterID, len(parsed.Panels), panelCount)
	}
	parsed.Panels = parsed.Panels[:panelCount]
	return parsed, nil
}

// outlineDigest builds the list of the whole outline (for context), marking the target chapter.
func outlineDigest(chapters []comic.Chapter, targetID string) string {
	var sb strings.Builder
	for _, ch := range chapters {
		marker := " "
		if ch.ID == targetID {
			marker = "▶"
		}
		fmt.Fprintf(&sb, "%s %s: %s — %s\n", marker, ch.ID, ch.Title, ch.Summary)
	}
	return strings.TrimRight(sb.String(), "\n")
}

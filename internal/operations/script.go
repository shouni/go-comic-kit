package operations

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/go-comic-kit/ports"
)

// ScriptRunner runs script import (the ImportScript operation).
type ScriptRunner struct {
	characters *comic.Characters
}

var _ ports.ScriptImporter = (*ScriptRunner)(nil)

// NewScriptRunner initializes the runner with the character roster the panels are checked against.
func NewScriptRunner(characters *comic.Characters) *ScriptRunner {
	return &ScriptRunner{characters: characters}
}

// ImportScript turns the caller's script into a new state: its chapters, panels, page
// breaks and page layouts as written. It calls no AI. Every panel's characters and dialogue
// go through the same functions as a generated chapter script's, so the two sources of
// panels are cleaned up by one rule; the page structure is checked against the comic
// layout limits.
func (r *ScriptRunner) ImportScript(ctx context.Context, req ports.ScriptRequest) (*comic.MangaState, error) {
	if err := validateScript(req); err != nil {
		return nil, err
	}
	cast, err := resolveCast(r.characters, req.CharacterIDs)
	if err != nil {
		return nil, err
	}
	aspectRatio, err := resolveAspectRatio(req.AspectRatio, "")
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	state := &comic.MangaState{
		Version:         comic.StateSchemaVersion,
		Title:           strings.TrimSpace(req.Title),
		Description:     strings.TrimSpace(req.Description),
		StyleMode:       req.StyleMode,
		Cast:            cast,
		Lang:            req.Lang,
		AspectRatio:     aspectRatio,
		Purpose:         comic.PurposeComic,
		ScriptSource:    comic.ScriptSourceProvided,
		PageComposition: req.PageComposition,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	for i, chapter := range req.Chapters {
		state.Chapters = append(state.Chapters, comic.Chapter{
			ID:      chapterID(i),
			Title:   strings.TrimSpace(chapter.Title),
			Summary: strings.TrimSpace(chapter.Summary),
		})
	}

	page := 0
	for i, chapter := range req.Chapters {
		id := chapterID(i)
		var panels []comic.Panel
		for _, scriptPage := range chapter.Pages {
			page++
			pageLayout := comic.PageLayout{Page: page}
			for _, tier := range scriptPage.Tiers {
				layoutTier := comic.LayoutTier{Height: tier.Height}
				for _, sp := range tier.Panels {
					characters, err := callerCharacters("panel "+strconv.Quote(sp.ID), sp.Characters)
					if err != nil {
						return nil, err
					}
					panel := comic.Panel{
						ID:           fmt.Sprintf("%s-p%02d", id, len(panels)+1),
						ChapterID:    id,
						SourceID:     strings.TrimSpace(sp.ID),
						Page:         page,
						Shot:         strings.TrimSpace(sp.Shot),
						Setting:      strings.TrimSpace(sp.Setting),
						VisualAnchor: strings.TrimSpace(sp.VisualAnchor),
						Characters:   normalizePanelCharacters(ctx, r.characters, state, id, characters),
						Dialogues:    normalizeDialogues(ctx, r.characters, state, id, sp.Dialogues),
					}
					panels = append(panels, panel)
					layoutTier.Slots = append(layoutTier.Slots, comic.LayoutSlot{PanelID: panel.ID, Width: sp.Width})
				}
				pageLayout.Tiers = append(pageLayout.Tiers, layoutTier)
			}
			state.PageLayouts = append(state.PageLayouts, pageLayout)
		}
		// Not Repaginate: the page breaks are the caller's and are already on the panels.
		if !state.ReplaceChapterPanels(id, panels) {
			return nil, fmt.Errorf("%w: chapter %q", ports.ErrNotFound, id)
		}
	}

	slog.InfoContext(ctx, "ScriptRunner: imported script",
		"chapters", len(state.Chapters), "pages", page, "panels", len(state.Panels))
	return state, nil
}

// chapterID returns the server-assigned ID of the i-th (0-based) chapter.
func chapterID(i int) string { return fmt.Sprintf("ch%02d", i+1) }

// validateScript checks the script's structure before anything is built: at least one
// chapter, page and panel where each is required, the layout limits, unique panel IDs and
// a visual anchor and a known dialogue kind on every panel. Every failure is
// ErrInvalidRequest and names the place, so a caller can fix the script it wrote.
func validateScript(req ports.ScriptRequest) error {
	if len(req.Chapters) == 0 {
		return fmt.Errorf("%w: the script has no chapters", ports.ErrInvalidRequest)
	}
	if !comic.IsPageComposition(req.PageComposition) {
		return fmt.Errorf("%w: PageComposition (%q) must be one of %s",
			ports.ErrInvalidRequest, req.PageComposition, strings.Join(comic.PageCompositions(), " / "))
	}
	seen := make(map[string]struct{})
	for c, chapter := range req.Chapters {
		if len(chapter.Pages) == 0 {
			return fmt.Errorf("%w: chapter %d has no pages", ports.ErrInvalidRequest, c+1)
		}
		for p, page := range chapter.Pages {
			where := fmt.Sprintf("chapter %d page %d", c+1, p+1)
			if err := validateScriptPage(where, page); err != nil {
				return err
			}
			for _, tier := range page.Tiers {
				for _, panel := range tier.Panels {
					if err := validateScriptPanel(where, panel, seen); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// validateScriptPage checks one page against the layout limits.
func validateScriptPage(where string, page ports.ScriptPage) error {
	if len(page.Tiers) == 0 || len(page.Tiers) > comic.MaxLayoutTiers {
		return fmt.Errorf("%w: %s has %d tiers (1 to %d)", ports.ErrInvalidRequest, where, len(page.Tiers), comic.MaxLayoutTiers)
	}
	panels := 0
	heights := make([]float64, len(page.Tiers))
	for t, tier := range page.Tiers {
		if len(tier.Panels) == 0 || len(tier.Panels) > comic.MaxLayoutTierPanels {
			return fmt.Errorf("%w: %s tier %d has %d panels (1 to %d)",
				ports.ErrInvalidRequest, where, t+1, len(tier.Panels), comic.MaxLayoutTierPanels)
		}
		panels += len(tier.Panels)
		heights[t] = tier.Height
		widths := make([]float64, len(tier.Panels))
		for i, panel := range tier.Panels {
			widths[i] = panel.Width
		}
		if err := validateWeights(fmt.Sprintf("%s tier %d widths", where, t+1), widths); err != nil {
			return err
		}
	}
	if panels > comic.MaxLayoutPanels {
		return fmt.Errorf("%w: %s has %d panels (at most %d)", ports.ErrInvalidRequest, where, panels, comic.MaxLayoutPanels)
	}
	return validateWeights(where+" tier heights", heights)
}

// validateWeights checks a set of relative weights: each zero (an even share) or within
// [comic.MinLayoutWeight, comic.MaxLayoutWeight], and the largest at most
// comic.MaxLayoutWeightRatio times the smallest.
func validateWeights(what string, weights []float64) error {
	lo, hi := 0.0, 0.0
	for _, w := range weights {
		if w != 0 && (w < comic.MinLayoutWeight || w > comic.MaxLayoutWeight) {
			return fmt.Errorf("%w: %s: weight %v must be 0 (even) or between %d and %d",
				ports.ErrInvalidRequest, what, w, comic.MinLayoutWeight, comic.MaxLayoutWeight)
		}
		w = weightOrOne(w)
		if lo == 0 || w < lo {
			lo = w
		}
		hi = max(hi, w)
	}
	if lo > 0 && hi/lo > comic.MaxLayoutWeightRatio {
		return fmt.Errorf("%w: %s: the largest weight is more than %d times the smallest",
			ports.ErrInvalidRequest, what, comic.MaxLayoutWeightRatio)
	}
	return nil
}

// weightOrOne reads a relative weight, where zero means an even share (as comic.PageLayout does).
func weightOrOne(w float64) float64 {
	if w == 0 {
		return 1
	}
	return w
}

// validateScriptPanel checks one panel: a unique ID, a visual anchor and known dialogue kinds.
func validateScriptPanel(where string, panel ports.ScriptPanel, seen map[string]struct{}) error {
	id := strings.TrimSpace(panel.ID)
	if id == "" {
		return fmt.Errorf("%w: a panel on %s has no ID", ports.ErrInvalidRequest, where)
	}
	if _, ok := seen[id]; ok {
		return fmt.Errorf("%w: panel ID %q appears more than once", ports.ErrInvalidRequest, id)
	}
	seen[id] = struct{}{}
	if strings.TrimSpace(panel.VisualAnchor) == "" {
		return fmt.Errorf("%w: panel %q has no visual anchor", ports.ErrInvalidRequest, id)
	}
	for i, line := range panel.Dialogues {
		if !comic.IsDialogueKind(line.Kind) {
			return fmt.Errorf("%w: panel %q line %d: kind %q is not a dialogue kind", ports.ErrInvalidRequest, id, i+1, line.Kind)
		}
	}
	return nil
}

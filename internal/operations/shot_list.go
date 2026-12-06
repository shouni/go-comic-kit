package operations

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/go-comic-kit/ports"
)

// keyframeChapterID is the ID of the one chapter a keyframe state holds. It follows the
// same server-assigned form as a comic's chapters, so panel IDs keep their shape.
const keyframeChapterID = "ch01"

// ShotListRunner runs shot list import (the ImportShotList operation).
type ShotListRunner struct {
	characters *comic.Characters
}

var _ ports.ShotListImporter = (*ShotListRunner)(nil)

// NewShotListRunner initializes the runner with the character roster the cuts are checked against.
func NewShotListRunner(characters *comic.Characters) *ShotListRunner {
	return &ShotListRunner{characters: characters}
}

// ImportShotList turns the caller's shot list into a new keyframe state: one chapter with
// one panel per cut, in order. It calls no AI; every rule a chapter script's panels go
// through (cast, unknown IDs, the reference cap) is applied by the same functions.
func (r *ShotListRunner) ImportShotList(ctx context.Context, req ports.ShotListRequest) (*comic.MangaState, error) {
	if len(req.Shots) == 0 {
		return nil, fmt.Errorf("%w: the shot list has no shots", ports.ErrInvalidRequest)
	}
	if err := validateShotIDs(req.Shots); err != nil {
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
		Version:     comic.StateSchemaVersion,
		Title:       strings.TrimSpace(req.Title),
		StyleMode:   req.StyleMode,
		Cast:        cast,
		Lang:        req.Lang,
		AspectRatio: aspectRatio,
		Purpose:     comic.PurposeKeyframes,
		Chapters:    []comic.Chapter{{ID: keyframeChapterID, Title: strings.TrimSpace(req.Title)}},
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	panels := make([]comic.Panel, 0, len(req.Shots))
	for i, shot := range req.Shots {
		characters, err := shotCharacters(shot)
		if err != nil {
			return nil, err
		}
		panels = append(panels, comic.Panel{
			ID:           fmt.Sprintf("%s-p%02d", keyframeChapterID, i+1),
			ChapterID:    keyframeChapterID,
			SourceID:     strings.TrimSpace(shot.ID),
			Shot:         strings.TrimSpace(shot.Shot),
			Setting:      strings.TrimSpace(shot.Setting),
			VisualAnchor: strings.TrimSpace(shot.VisualAnchor),
			// The cast is on the state already, so the same cleanup as a chapter script applies.
			Characters: normalizePanelCharacters(ctx, r.characters, state, keyframeChapterID, characters),
			Dialogues:  []comic.DialogueLine{},
		})
	}
	// The panels are never paginated: a keyframe is a still on its own, not part of a page.
	if !state.ReplaceChapterPanels(keyframeChapterID, panels) {
		return nil, fmt.Errorf("%w: chapter %q", ports.ErrNotFound, keyframeChapterID)
	}

	slog.InfoContext(ctx, "ShotListRunner: imported shot list", "shots", len(panels))
	return state, nil
}

// validateShotIDs checks that every cut has an ID and a description, and that no ID repeats.
// The ID is how the caller finds its cut again among the panels, so a blank or a duplicate
// would make that mapping ambiguous.
func validateShotIDs(shots []ports.Shot) error {
	seen := make(map[string]struct{}, len(shots))
	for i, shot := range shots {
		id := strings.TrimSpace(shot.ID)
		if id == "" {
			return fmt.Errorf("%w: shot %d has no ID", ports.ErrInvalidRequest, i+1)
		}
		if _, ok := seen[id]; ok {
			return fmt.Errorf("%w: shot ID %q appears more than once", ports.ErrInvalidRequest, id)
		}
		seen[id] = struct{}{}
		if strings.TrimSpace(shot.VisualAnchor) == "" {
			return fmt.Errorf("%w: shot %q has no visual anchor", ports.ErrInvalidRequest, id)
		}
	}
	return nil
}

// shotCharacters returns a copy of the cut's characters with the caller's prominence checked.
// An empty prominence means primary, since a character named in a cut is usually its subject;
// an unknown value is refused rather than guessed, because it decides whether her reference
// image is attached.
func shotCharacters(shot ports.Shot) ([]comic.PanelCharacter, error) {
	characters := slices.Clone(shot.Characters)
	for i := range characters {
		characters[i].CharacterID = strings.TrimSpace(characters[i].CharacterID)
		switch characters[i].Prominence {
		case "":
			characters[i].Prominence = comic.ProminencePrimary
		case comic.ProminencePrimary, comic.ProminenceSecondary, comic.ProminenceBackground:
		default:
			return nil, fmt.Errorf("%w: shot %q: prominence %q must be one of %s / %s / %s",
				ports.ErrInvalidRequest, shot.ID, characters[i].Prominence,
				comic.ProminencePrimary, comic.ProminenceSecondary, comic.ProminenceBackground)
		}
	}
	return characters, nil
}

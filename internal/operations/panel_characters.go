package operations

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/go-comic-kit/ports"
)

// This file holds the character rules shared by every operation that writes panels:
// chapter script generation (AI output) and shot list import (caller input). Each
// panel's characters go through normalizePanelCharacters, and a work's cast through
// resolveCast, so the two sources of panels cannot drift apart.

// resolveCast validates the requested cast and returns it without blanks or duplicates,
// in the order given. An undefined ID is ErrInvalidRequest rather than being dropped:
// a work written without the character it was made for looks like a success.
func resolveCast(characters *comic.Characters, ids []string) ([]string, error) {
	var cast []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(cast, id) {
			continue
		}
		if characters == nil || characters.GetCharacter(id) == nil {
			return nil, fmt.Errorf("%w: character %q in CharacterIDs is not defined", ports.ErrInvalidRequest, id)
		}
		cast = append(cast, id)
	}
	return cast, nil
}

// normalizePanelCharacters validates and normalizes the characters of one panel: the AI
// output of chapter script generation and a caller's imported shot list alike, so the two
// can never clean up differently.
// An ID missing from characters.json, or outside the work's cast, is demoted to
// background (a mob without a reference), to prevent reference resolution from silently falling back to the default
// character and drawing the wrong person. primary/secondary characters, which get
// reference images attached, are likewise demoted to background beyond
// MaxReferencedCharactersPerPanel.
func normalizePanelCharacters(ctx context.Context, characters *comic.Characters, state *comic.MangaState, chapterID string, chars []comic.PanelCharacter) []comic.PanelCharacter {
	result := make([]comic.PanelCharacter, 0, len(chars))
	for _, pc := range chars {
		if strings.TrimSpace(pc.CharacterID) == "" {
			continue
		}
		if pc.Prominence != comic.ProminenceBackground && !knownCharacter(characters, state, pc.CharacterID) {
			slog.WarnContext(ctx, "demoting unknown character ID to background",
				"chapter", chapterID, "character_id", pc.CharacterID)
			pc.Prominence = comic.ProminenceBackground
		}
		result = append(result, pc)
	}
	return capReferencedCharacters(ctx, chapterID, result)
}

// capReferencedCharacters narrows the characters that get reference images attached
// down to MaxReferencedCharactersPerPanel and demotes the overflow to background.
// primary is kept over secondary, and within the same prominence the order of
// appearance decides (deterministic). The slice's own order is unchanged, so the
// in-panel order the AI intended is preserved.
func capReferencedCharacters(ctx context.Context, chapterID string, chars []comic.PanelCharacter) []comic.PanelCharacter {
	referenced := make([]int, 0, len(chars))
	for i := range chars {
		if chars[i].Prominence != comic.ProminenceBackground {
			referenced = append(referenced, i)
		}
	}
	if len(referenced) <= comic.MaxReferencedCharactersPerPanel {
		return chars
	}

	slices.SortStableFunc(referenced, func(a, b int) int {
		return prominenceRank(chars[a].Prominence) - prominenceRank(chars[b].Prominence)
	})
	for _, i := range referenced[comic.MaxReferencedCharactersPerPanel:] {
		slog.WarnContext(ctx, "demoting referenced character over the limit to background",
			"chapter", chapterID,
			"character_id", chars[i].CharacterID,
			"max", comic.MaxReferencedCharactersPerPanel)
		chars[i].Prominence = comic.ProminenceBackground
	}
	return chars
}

// prominenceRank returns the demotion priority (lower is kept).
// Anything other than primary (secondary, unspecified) is put after it together.
func prominenceRank(prominence string) int {
	if prominence == comic.ProminencePrimary {
		return 0
	}
	return 1
}

// knownCharacter reports whether the ID names a character this work may use: defined,
// and in the work's cast when it has one.
func knownCharacter(characters *comic.Characters, state *comic.MangaState, id string) bool {
	if !state.InCast(id) {
		return false
	}
	if characters == nil {
		return true // skip validation when no character definitions are configured
	}
	return characters.GetCharacter(id) != nil
}

package operations

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shouni/go-comic-kit/comic"
)

// characterRoster builds the character list (bulleted) injected into the prompt.
// Its text is prompt data sent to the model, so it stays Japanese.
//
// A non-empty cast narrows the list to those characters. The model is shown only who
// the work may use: a roster that also lists everyone else leaves "use only these two"
// to a sentence in the prompt, which the model may not follow.
func characterRoster(characters *comic.Characters, cast []string) string {
	if characters.Len() == 0 {
		return "（キャラクター定義なし）"
	}
	var sb strings.Builder
	for _, char := range rosterCharacters(characters, cast) {
		fmt.Fprintf(&sb, "- id: %s / 名前: %s", char.ID, char.Name)
		if len(char.VisualCues) > 0 {
			fmt.Fprintf(&sb, " / 特徴: %s", strings.Join(char.VisualCues, ", "))
		}
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// rosterCharacters returns the characters of the cast, or everyone when the cast is empty, in
// definition order. Characters wearing a look ("id@look") are not in All, so they follow,
// in the order the cast names them.
func rosterCharacters(characters *comic.Characters, cast []string) []comic.Character {
	all := characters.All()
	if len(cast) == 0 {
		return all
	}
	listed := make([]comic.Character, 0, len(cast))
	for _, char := range all {
		if slices.Contains(cast, char.ID) {
			listed = append(listed, char)
		}
	}
	for _, id := range cast {
		if slices.ContainsFunc(all, func(c comic.Character) bool { return c.ID == id }) {
			continue
		}
		if char := characters.GetCharacter(id); char != nil {
			listed = append(listed, *char)
		}
	}
	return listed
}

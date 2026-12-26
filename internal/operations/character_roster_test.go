package operations

import (
	"strings"
	"testing"

	characterkit "github.com/shouni/go-character-kit/character"

	"github.com/shouni/go-comic-kit/comic"
)

// TestCharacterRosterListsTheCast pins that a cast naming a look lists the dressed character.
// All does not return looks, so filtering All alone left such a cast with an empty roster and
// the model with nobody to write about.
func TestCharacterRosterListsTheCast(t *testing.T) {
	t.Parallel()
	characters, err := characterkit.NewCharacters([]comic.Character{
		{ID: "a", Name: "A", VisualCues: []string{"red coat"}, Looks: map[string]characterkit.Look{
			"winter": {DropCues: []string{"red coat"}, AddCues: []string{"white coat"}},
		}},
		{ID: "b", Name: "B", VisualCues: []string{"glasses"}},
	})
	if err != nil {
		t.Fatalf("NewCharacters failed: %v", err)
	}

	const a, b, winter = "- id: a / 名前: A / 特徴: red coat", "- id: b / 名前: B / 特徴: glasses", "- id: a@winter / 名前: A / 特徴: white coat"
	for name, tt := range map[string]struct {
		cast []string
		want []string
	}{
		"no cast lists everyone once": {nil, []string{a, b}},
		"definition order is kept":    {[]string{"b", "a"}, []string{a, b}},
		"a look":                      {[]string{"a@winter"}, []string{winter}},
		"a look beside a character":   {[]string{"a@winter", "b"}, []string{b, winter}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, want := characterRoster(characters, tt.cast), strings.Join(tt.want, "\n"); got != want {
				t.Errorf("roster:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

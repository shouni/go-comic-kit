# 📐 Schema (MangaState)

[← README](../README.md)

`comic.MangaState` is the single source of truth for one work. The script is built in two stages, "outline (Chapters) → panel generation per chapter", and each panel (`Panel`) holds **the set of characters who appear** (`Characters []PanelCharacter`), independent of who speaks, plus `Dialogues []DialogueLine`, which supports multiple speech balloons.

## Data model

```go
type MangaState struct {
	Version      int              // state schema version (comic.StateSchemaVersion)
	ID           string           // work/job ID (the kit does not set it; the caller sets it after GenerateOutline)
	Title        string
	Description  string
	StyleMode    string           // image style identifier used by the app (only recorded; not used for generation inside the kit)
	ScriptMode   string           // selection of the script prompt template (persisted so regeneration uses the same mode)
	TextModel    string           // the model that wrote this work's script (record only; set and read by the caller)
	ImageModel   string           // the model that drew this work's images (record only; set and read by the caller)
	Cast         []string         // the character IDs this work may use (empty means every defined character)
	Lang         string           // language of the text drawn on the pages (handed to the prompts; read only for the reading direction of code-laid pages)
	AspectRatio  string           // ratio of this work's panels and pages (record only; the caller passes it back on each image call)
	Purpose      string           // "" / "comic" (a comic) or "keyframes" (standalone stills imported from a shot list)
	ScriptSource string           // "" (generated) or "provided" (the caller's script, ImportScript)
	PageComposition string        // "" / "model" (the image model composes pages) or "layout" (laid out in code)
	Chapters     []Chapter        // the outline (the output of GenerateOutline)
	DesignSheets []DesignSheetRef // record of the design sheets used
	Panels       []Panel
	Pages        []PageArtifact
	PageLayouts  []PageLayout     // each page's tiers and slots (see "Page layouts")
	CreatedAt, UpdatedAt time.Time
}

type PageLayout struct {
	Page  int
	Tiers []LayoutTier // top to bottom
}

type LayoutTier struct {
	Height float64      // relative height among the page's tiers (0 = 1)
	Slots  []LayoutSlot // the tier's panels in reading order
}

type LayoutSlot struct {
	PanelID string
	Width   float64 // relative width within the tier (0 = 1)
}

type Chapter struct {
	ID            string   // e.g. "ch01"
	Title         string
	Summary       string   // the points, aim and punchline this chapter covers
	SourceExcerpt string   // the matching part of the source text (quoted or summarised)
	PanelIDs      []string // linked after GenerateChapterScript runs
}

type Panel struct {
	ID           string            // stable ID for targeting regeneration (e.g. "ch01-p03")
	ChapterID    string
	SourceID     string            // the caller's cut ID, for a panel imported from a shot list (empty otherwise)
	Page         int               // 0 for a keyframe (never paginated)
	Shot         string            // "close-up" | "medium" | "wide" | "bird's-eye" etc.
	Setting      string            // place and time of day (e.g. "the music room after school, evening")
	VisualAnchor string            // free-form description of the panel's staging and composition
	Characters   []PanelCharacter  // characters who appear (independent of who speaks)
	Dialogues    []DialogueLine    // supports multiple balloons
	Generation   *GenerationRecord // record of the generation result (the basis of regeneration)
}

type PanelCharacter struct {
	CharacterID string
	Prominence  string // "primary" | "secondary" | "background"
	Emotion     string
	Action      string // relationships go here as free text (e.g. "grabs Metan by the shoulders and shakes her")
	Position    string
}

type DialogueLine struct {
	SpeakerID string // empty means narration/caption
	Text      string
	Kind      string // "speech" | "thought" | "shout" | "narration" | "sfx" | "lyric"
}

type GenerationRecord struct {
	ImageURL, Prompt, NegativePrompt, Model string
	AspectRatio, ImageSize string // as requested; empty when left to the model (records before v1.13 have neither)
	UsedSeed    int64
	GeneratedAt time.Time
}

type DesignSheetRef struct {
	CharacterID string // one per character (regenerating for the same ID overwrites it)
	ImageURL    string
	UsedSeed    int64
}

type PageArtifact struct {
	PageNumber int
	PanelIDs   []string          // the panels this page was built from (discarded when the composition changes)
	Generation *GenerationRecord
}
```

`Version` is `comic.StateSchemaVersion`. `store.Load` rejects a state with a newer schema (so an older kit does not break a newer state).

## Helpers for reading the state

| Method | Use |
| --- | --- |
| `PanelByID` / `ChapterByID` / `PageArtifactByNumber` | Lookup by ID or number |
| `PanelsForPage` / `PanelsForChapter` | Panels of the given page or chapter (in display order) |
| `PagesForChapter` | Page numbers carrying the given chapter's panels (the target of chapter-scoped batch composition) |
| `ReplaceChapterPanels` → `Repaginate` | Replace a chapter's panels and reassign pages (**call them in this order**) |
| `SetPageArtifact` / `SetDesignSheet` | Upsert for the same page number or the same character |
| `InCast` | Whether a character may be used in this work (always true with an empty `Cast`) |

## Pagination rules

`Repaginate(maxPerPage)` uses `MaxPanelsPerPage` as the cap and **always breaks the page at a chapter boundary** (so no page mixes the last panels of one chapter with the opening panels of the next).

A `PageArtifact` whose composition changed is discarded at the same time, so no stale page image that no longer matches remains in the state. Artifacts of pages whose composition is unchanged are kept, so regenerating one chapter does not trigger recomposition of unrelated pages.

## Character normalization rules

Relationships between characters (who is doing what to whom) are expressed as free text in `PanelCharacter.Action`. As a prompt for a generative AI, natural language is reflected more faithfully than structured edges.

Script generation normalization does not trust the IDs the AI produces and mechanically corrects two things:

* A `character_id` missing from `characters.json` is demoted to `background` (drawn as a mob without a reference image). This prevents reference resolution from silently falling back to the default character and drawing the wrong person.
* A `speaker_id` missing from `characters.json` is converted to narration. This prevents the raw ID from being drawn where the speaker's name belongs. A sung line (`kind: "lyric"`) only loses the speaker and keeps its kind: it needs no speaker, and a caption box would change how it is drawn.

## The work's cast

`MangaState.Cast` (from `OutlineRequest.CharacterIDs`) limits a work to some of the defined characters. Script generation shows the model **only** those characters, and normalization treats any other ID like an unknown one, even when `characters.json` defines it. A roster that lists everyone leaves "use only these two" to one sentence of the prompt.

An ID in `OutlineRequest.CharacterIDs` that is not defined is `ErrInvalidRequest`, before the AI call: a work written without the character it was made for looks like a success. An empty cast means every defined character, as before.

## Keyframes (`Purpose: "keyframes"`)

`ImportShotList` makes a state whose panels are **standalone stills**, one per cut of a shot list the caller wrote (for example the start frames of the clips of a video). It calls no AI: the cuts become one chapter (`ch01`) of panels `ch01-p01`, `ch01-p02` … in order, each keeping the caller's cut ID in `SourceID`. Their characters go through **the same normalization as a chapter script's** (the cast, unknown IDs, the per-panel reference cap), so a caller's cut and an AI-written panel are cleaned up by one rule.

Such a state is never paginated (`Page` stays 0, `Pages` stays empty). Panel generation and regeneration work unchanged and hand `Purpose` and the resolved `AspectRatio` to the prompt implementation (`PanelPromptData`), which is expected to word a full-frame still rather than a comic panel. Page composition and chapter script generation refuse a keyframe state with `ErrInvalidRequest`: it has no pages, and a generated script would replace the caller's cuts.

## Page layouts

A page's **tier layout** (`PageLayout`) is decided before its panels are drawn and recorded in `MangaState.PageLayouts`: tiers from top to bottom, each listing its panels in reading order with relative width weights, and each tier with a relative height. A page read right to left (Japanese) puts a tier's first panel on the right, one read left to right on the left; `PageLayout.Rects(size, rightToLeft)` turns a layout into exact rectangles on a page canvas, with the outer margin (`comic.PageMarginRatio`) and the gutters between the panels of a tier (`comic.PageGutterRatio`) as fractions of the page width and the gaps between tiers (`comic.PageTierGapRatio`) as a fraction of its height, so the shapes do not depend on the resolution. The proportions are a Japanese manga page's: a thin margin (1.8% of the width), narrow gutters within a tier (1.0% of the width) and wider gaps between tiers (1.6% of the height), so a tier reads as one row. Through v1.14.0 the margin was 4% and every gutter 2% of the width; a slot of a work laid out then changes shape by at most about 8%, so composing it again only crops its panel a little differently.

* **A provided script** (`ImportScript`) brings its own: the page breaks and the tiers are the caller's. Limits: at most `comic.MaxLayoutTiers` (5) tiers and `comic.MaxLayoutPanels` (8) panels per page, `comic.MaxLayoutTierPanels` (3) per tier, weights 0 (even) or `comic.MinLayoutWeight`–`comic.MaxLayoutWeight` (1–100), and the largest weight at most `comic.MaxLayoutWeightRatio` (4) times the smallest within a tier (widths) or a page (heights).
* **A generated script** gets planned layouts when its chapter is written (`comic.PlanPageLayoutFor` on the work's page ratio), laid out like a Japanese manga page: **one feature panel (大ゴマ) per page** gets a full-width tier of its own and the tallest height, and the other panels share tiers of two or three. The feature panel is the one marked `Panel.Feature` (the chapter script marks each page's climax, and the caller may move the mark); with none marked, the heaviest panel weighing 1.5 or more that can have a full-width tier (the later on a tie); with none, the page has no 大ゴマ. A two-panel tier tilts to 60:40 when the weights differ. Every slot keeps a shape a panel can be drawn at (`comic.MinSlotAspect`..`MaxSlotAspect`, 9:16 to 21:9), which on a 3:4 page leaves room for one full-width tier; a second mark shares a tier and `MangaState.SqueezedFeatures` reports it. Every order-keeping arrangement of tiers of one to three panels is scored: fitting slots first, then the 大ゴマ rule, then fewer tiers. An app that moves a feature mark plans the page again with `ports.PlanPageLayout(state, weigher, page)` and records it with `SetPageLayout`; the panels already drawn keep their old shape, and `ports.SlotAspectRatio` tells which now want another ratio. Recorded layouts are not replanned. How much a panel weighs comes from the app's `ports.PanelWeigher`.
* **Every panel on a page with a layout is drawn at the accepted ratio nearest its slot** (`ports.SlotAspectRatio`), and the page composition crops it to the slot from the center. A page without a recorded layout (a work made before layouts were recorded) gets one planned per composition, which is not recorded; its panels were drawn at the page ratio.
* Layouts follow pagination: `Repaginate` and `ReplaceChapterPanels` drop a layout whose panels changed, like a page artifact.

A provided script (`ScriptSource: "provided"`) is never paginated by the kit, and chapter script generation refuses it.

## Page composition

`MangaState.PageComposition` says how a page image is made:

* **`model`** (or empty, the default): the image model composes the page from its panel images, the layout map and the balloons the page prompt asks for. `EditPrompt` edits a composed page.
* **`layout`**: the kit composes the page in code, with no AI call. Every drawn panel is cropped from the center into the exact rectangle of its slot (`PageLayout.Rects`) on a white page, framed in black, and lettered by a `ports.Letterer`. The page is a PNG at `asset.PageImagePath`, and its `GenerationRecord` has the page ratio and size but no model. Composing it again after a script edit re-letters it without any image call. An `EditPrompt` is refused (there is no image to edit), as is a page with an undrawn panel or a missing Letterer (`ErrInvalidRequest`). A page without a recorded layout gets one planned and **recorded** before it is laid out, so the image and the state agree on where each panel went.

The reading direction comes from `MangaState.Lang` (`comic.ReadsRightToLeft`: empty and `ja` read right to left). It decides which end of a tier holds its first panel and which corner a panel's lettering starts from.

### Lettering (the default Letterer)

`workflow.Args.LetteringFont` hands the kit a font (the kit embeds none) and the kit builds its default Letterer from it; `Args.Letterer` replaces it. Text is set horizontally.

| `DialogueLine.Kind` | Drawn as |
| --- | --- |
| `speech` (and empty) | A rounded balloon with a tail toward the speaker's side |
| `shout` | The same with a heavy outline |
| `thought` | A rounded balloon trailing two small bubbles |
| `narration` | A rectangular box |
| `sfx` | Outlined letters with no frame |
| `lyric` | One compact caption for all the panel's sung lines: white letters on a translucent dark veil, as wide as its text, centered at the bottom of the panel, set smaller than dialogue |

A speaker's side comes from her `PanelCharacter.Position` when it names one (`left` / `right` / `center`, or 左 / 右 / 中央), otherwise speakers alternate sides starting where reading starts, and one speaker keeps one side within a panel. Frames are placed in dialogue order from the corner where reading starts (top right for Japanese, top left otherwise), never overlap and never leave the panel. Lines wrap at Latin word boundaries and between Japanese characters, with the basic kinsoku rules (no line starts with a closing mark, 、。, ー, ・, a small kana or !?, none ends with an opening bracket). Text starts at a size proportional to the page width and shrinks step by step until everything fits; text that does not fit even at the smallest size is `ErrInvalidRequest` naming the panel, never letters over a border. Characters the font has no glyph for are dropped rather than drawn as boxes.

## Sung lines

`DialogueKindLyric` (`"lyric"`) marks words that are sung rather than spoken, for a work drawn from a song. The kit only carries the kind (schema, normalization); how it is lettered belongs to the page prompt implementation.

## Limits on characters with attached reference images

The more reference images there are, the more character identities break down, and faces and outfits get swapped. So the count is capped in two stages.

| Limit | Constant | When it applies | What happens to the overflow |
| --- | --- | --- | --- |
| 3 primary + secondary per panel | `comic.MaxReferencedCharactersPerPanel` | Script generation normalization | Demoted to `background`. primary is kept first, and the order of appearance within the panel is preserved |
| 4 per page | `comic.MaxReferencedCharactersPerPage` | Page composition | No reference image (specified only in the prompt text). The characters appearing most on that page are kept, ties broken by first appearance |

Pages need a cap too because a page carries several panels, and composition also attaches each generated panel image as a layout guide. With only the per-panel cap, one composition would carry more than 10 references.

## Supplementary sheets on a panel

A character may have supplementary design sheets besides the master reference (go-character-kit's `Character.Sheets`). Panel generation attaches them **after** the subjects' references, at most `comic.MaxSupplementarySheetsPerPanel` (2):

* only for `primary` characters whose master reference is attached,
* one kind per character, chosen by the shot: a shot containing the word `close` takes `expressions`, any other shot takes `outfit`,
* never `parts` (props without a person).

A character without that kind gets nothing, so a roster with no `sheets` behaves exactly as before. The prompt implementation receives them as `PanelPromptData.Sheets`, each with the number of its attached image.

package ports

import (
	"context"

	"github.com/shouni/go-comic-kit/comic"
)

// This file defines the contracts of go-comic-kit's operation set (see the operations
// section of README.md). Every operation is idempotent: it takes a MangaState and
// returns the updated MangaState.

// OutlineRequest is the input to outline generation (GenerateOutline).
type OutlineRequest struct {
	// SourceURL is the URI the manuscript is read from (mutually exclusive with SourceText).
	SourceURL string
	// SourceText is the manuscript text itself (mutually exclusive with SourceURL).
	SourceText string
	// Mode is the outline prompt's mode (template selection). Empty means the default template.
	Mode string
	// StyleMode is the style selection for image generation, recorded on the generated MangaState.
	StyleMode string
	// MaxChapters is the chapter limit. 0 or less uses the default.
	MaxChapters int
	// CharacterIDs limits the work to these characters (recorded as MangaState.Cast and
	// applied to every chapter script). Empty means every defined character. An ID that
	// is not defined is ErrInvalidRequest: a misspelt cast would otherwise write the whole
	// work without the character it was made for.
	CharacterIDs []string
	// Lang is the language of the text drawn on the pages, recorded on the generated
	// MangaState and handed to the prompt implementations. The kit does not interpret it.
	Lang string
	// AspectRatio is the ratio the work's panels and pages will be generated at, recorded
	// on the generated MangaState. Empty records nothing; an unsupported value is
	// ErrInvalidRequest. The kit does not apply it by itself: pass the recorded value on
	// each image call.
	AspectRatio string
	// PanelCount is the exact number of panels each chapter is written with, recorded as
	// MangaState.PanelCount so a chapter regenerated later has as many. Zero leaves the
	// number to the script model; a negative value is ErrInvalidRequest. A count above a
	// chapter's limit is refused when that chapter is written.
	PanelCount int
	// Model is the text model that writes the outline (required).
	// A call with an empty string is ErrInvalidRequest, and the AI API is not called.
	Model string
}

// OutlineGenerator is the contract that generates, from a manuscript, a MangaState
// holding only the outline (Chapters). It is the first stage of script generation; each
// chapter's panels are generated per chapter by ChapterScriptGenerator.
type OutlineGenerator interface {
	GenerateOutline(ctx context.Context, req OutlineRequest) (*comic.MangaState, error)
}

// ChapterScriptOptions are the options of chapter script generation (GenerateChapterScript).
// The prompt mode is taken from state.ScriptMode (decided at outline time), so it is not here.
type ChapterScriptOptions struct {
	// Model is the text model that writes the chapter script (required).
	//
	// One work's script should be written by the same model for the outline and every
	// chapter, so pass the same value as OutlineRequest.Model.
	Model string
	// MaxPanels is the panel limit of this chapter. 0 or less uses Config.MaxPanelsPerChapter.
	// A short format (a four-panel strip, a one-page introduction) is a property of the
	// work, not of the deployment, so it rides on the call.
	MaxPanels int
	// MaxPanelsPerPage is the panel limit of one page when the chapter is paginated. 0 or
	// less uses Config.MaxPanelsPerPage, and a value above comic.MaxLayoutPanels is capped to
	// it, the most one planned layout holds. A format drawn as one page (a song told in four
	// to eight panels) sets it to its MaxPanels, or a deployment whose pages hold six would
	// break an eight-panel chapter onto two pages. Pagination covers the whole work, so like
	// MaxPanels it is the work's format: pass the same value for every chapter of a work.
	MaxPanelsPerPage int
	// PanelCount is the exact number of panels to write. 0 uses MangaState.PanelCount, and
	// when that is 0 too the script model chooses, within MaxPanels. A count above MaxPanels
	// is ErrInvalidRequest. The model is asked once more when it writes a different number;
	// a longer answer is then cut to the count and a shorter one is ErrGeneration.
	PanelCount int
}

// ChapterScriptGenerator is the contract that generates the panels (script) of the given
// chapter, using the whole outline as context, and replaces that chapter's existing
// panels (idempotent, supports per-chapter regeneration).
type ChapterScriptGenerator interface {
	GenerateChapterScript(ctx context.Context, state *comic.MangaState, chapterID string, opts ChapterScriptOptions) (*comic.MangaState, error)
}

// Shot is one cut of a shot list (ShotListRequest), imported as one panel.
type Shot struct {
	// ID is the caller's own ID of the cut (required, unique within the list). It is
	// recorded as Panel.SourceID; the panel itself gets a server-assigned ID as always.
	ID string
	// Shot is the framing ("close-up", "wide" …), as in Panel.Shot.
	Shot string
	// Setting is the place and time of day, as in Panel.Setting.
	Setting string
	// VisualAnchor describes what the still shows (required), as in Panel.VisualAnchor.
	VisualAnchor string
	// Characters are who appears in the cut. They go through the same cleanup as a chapter
	// script's: an ID outside the roster or the cast is demoted to background, and primary
	// plus secondary are capped at comic.MaxReferencedCharactersPerPanel. An empty
	// Prominence means primary; any other value outside the comic.Prominence* constants is
	// ErrInvalidRequest.
	Characters []comic.PanelCharacter
}

// ShotListRequest is the input to ImportShotList: a shot list the caller wrote, turned
// into a state of standalone stills (comic.PurposeKeyframes) without any text generation.
type ShotListRequest struct {
	// Title is recorded as MangaState.Title and as the title of the single chapter.
	Title string
	// Shots are the cuts, in order (at least one). The kit sets no upper limit: every cut
	// is one image generation, so the caller bounds the list by what one of its jobs can
	// afford.
	Shots []Shot
	// CharacterIDs is the cast (MangaState.Cast), treated as in OutlineRequest.CharacterIDs:
	// empty means every defined character, an undefined ID is ErrInvalidRequest.
	CharacterIDs []string
	// AspectRatio, StyleMode and Lang are recorded on the state as OutlineRequest records
	// them (an unsupported ratio is ErrInvalidRequest). Pass the recorded ratio and style on
	// each image call.
	AspectRatio string
	StyleMode   string
	Lang        string
}

// ShotListImporter is the contract that turns a caller's shot list into a new state of
// keyframes: one chapter ("ch01") holding one panel per cut, in order. Nothing is
// generated; the panels are then drawn with PanelImageGenerator like any other panel.
//
// A keyframe state is never paginated, so its panels have no page, and PageImageComposer
// and ChapterScriptGenerator refuse it with ErrInvalidRequest.
type ShotListImporter interface {
	ImportShotList(ctx context.Context, req ShotListRequest) (*comic.MangaState, error)
}

// ScriptRequest is the input to ImportScript: a whole comic script the caller wrote,
// imported as is with no text generation. Page breaks and the tier layout of every page are
// the caller's, so nothing is paginated or planned.
type ScriptRequest struct {
	// Title and Description are recorded on the state.
	Title       string
	Description string
	// Chapters are the script's chapters, in order (at least one). Each gets a
	// server-assigned ID (ch01 …) and its panels ch01-p01 … in reading order.
	Chapters []ScriptChapter
	// CharacterIDs is the cast (MangaState.Cast), treated as in OutlineRequest.CharacterIDs.
	CharacterIDs []string
	// Lang, AspectRatio and StyleMode are recorded on the state as OutlineRequest records
	// them (an unsupported ratio is ErrInvalidRequest).
	Lang        string
	AspectRatio string
	StyleMode   string
	// PageComposition is recorded as MangaState.PageComposition (one of
	// comic.PageCompositions, or empty for the model).
	PageComposition string
}

// ScriptChapter is one chapter of a provided script.
type ScriptChapter struct {
	Title   string
	Summary string
	// Pages are the chapter's pages, in order (at least one). A page never spans two
	// chapters, as in a generated script.
	Pages []ScriptPage
}

// ScriptPage is one page: its tiers from top to bottom (1 to comic.MaxLayoutTiers, with at
// most comic.MaxLayoutPanels panels in all).
type ScriptPage struct {
	Tiers []ScriptTier
}

// ScriptTier is one tier of a page: its panels in reading order (1 to
// comic.MaxLayoutTierPanels), side by side.
type ScriptTier struct {
	// Height is the tier's relative height (comic.LayoutTier.Height; 0 means 1).
	Height float64
	Panels []ScriptPanel
}

// ScriptPanel is one panel of a provided script.
type ScriptPanel struct {
	// ID is the caller's own ID of the panel (required, unique within the script), recorded as
	// Panel.SourceID. The panel itself gets a server-assigned ID as always.
	ID string
	// Width is the panel's relative width in its tier (comic.LayoutSlot.Width; 0 means 1).
	Width float64
	// Shot, Setting and VisualAnchor are as in comic.Panel. VisualAnchor is required.
	Shot         string
	Setting      string
	VisualAnchor string
	// Characters go through the same cleanup as a chapter script's (see Shot.Characters for
	// prominence).
	Characters []comic.PanelCharacter
	// Dialogues go through the same cleanup as a chapter script's: blank lines are dropped and
	// an unknown speaker becomes narration (a lyric keeps its kind). A kind outside the
	// comic.DialogueKind* constants is ErrInvalidRequest.
	Dialogues []comic.DialogueLine
}

// ScriptImporter is the contract that turns a caller's comic script into a new state: the
// chapters, panels, page breaks and page layouts exactly as written
// (MangaState.ScriptSource = comic.ScriptSourceProvided). Nothing is generated; panels and
// pages are then made with PanelImageGenerator and PageImageComposer like any other work's.
// ChapterScriptGenerator refuses such a state, since a generated chapter would replace the
// caller's.
type ScriptImporter interface {
	ImportScript(ctx context.Context, req ScriptRequest) (*comic.MangaState, error)
}

// DesignOverride is a one-off override that swaps a character's reference image and
// visual_cues for a single call. It does not change the character definition
// (characters.json) itself. When ReferenceURL / VisualCues is empty, that field alone
// uses the character definition's value. When CharacterIDs has several entries (a
// combined design sheet), the override is ignored, since which character it applies to
// is ambiguous.
type DesignOverride struct {
	ReferenceURL string
	VisualCues   []string
}

// DesignSheetRequest is the input to design sheet generation (GenerateDesignSheet).
type DesignSheetRequest struct {
	// CharacterIDs are the target characters. Several make one combined sheet.
	CharacterIDs []string
	// JobID uniquely identifies this generation call (minted by the caller).
	// It is used in the save path (character/{tag}/{JobID}.ext under OutputDir), so that
	// repeated generations for the same character are kept as history instead of
	// overwriting one another. An empty string is not allowed.
	JobID string
	// Seed is the generation seed. When nil, no seed is sent and the model picks its own
	// (DesignSheetRef.UsedSeed is then 0). Some models refuse seeds, so pass one only when
	// the model accepts it. It is the same representation as the Seed of GenerateOptions / BatchOptions.
	Seed *int64
	// OutputDir is the base directory (local or gs://) where sheet images are saved.
	// Characters are shared assets independent of any job (work), so it is usually the
	// bucket root (for example "gs://bucket"). The relative path is resolved against
	// OutputDir as "character/{tag}/{JobID}.ext".
	OutputDir string
	// AspectRatio is one of "1:1" / "3:4" / "9:16" / "16:9". Empty means the kit
	// default; an unsupported value is ErrInvalidRequest. Generate a sheet used as a
	// reference anchor for panels or pages at the same ratio as those panels and pages
	// (at a different ratio, the detail-drift suppression that comes from aspect-matched
	// reference images does not work).
	AspectRatio string
	// ImageSize is the resolution. Empty means the kit default (2K). The sheet is the
	// identity anchor of everything generated, so the default follows pages, not panels.
	ImageSize string
	// Layout set to DesignLayoutSingleView produces a single pose (for reference anchors);
	// an empty string produces a three-view turnaround.
	Layout string
	// Expressions describe the faces an expression sheet should show, one portrait each, in
	// order. Empty leaves the choice to the prompt implementation. The kit does not interpret
	// them and passes them through to DesignSheetPromptData.Expressions.
	Expressions []string
	// Override is a one-off override applied only when a single character is specified.
	Override DesignOverride
	// Model is the image generation model that draws the sheet (required).
	Model string
	// StyleMode is this sheet's art style mode (treated like GenerateOptions.StyleMode).
	// The kit does not interpret it and passes it through to DesignSheetPromptData.StyleMode.
	//
	// The sheet is the identity anchor of everything else generated, so an implementation
	// should not reuse the panel style as is, but resolve it to a sheet-specific direction
	// without lighting or staging.
	StyleMode string
}

// DesignLayoutSingleView is the DesignSheetRequest.Layout value for a single-pose layout.
const DesignLayoutSingleView = "single"

// DesignSheetGenerator is the contract that generates a design sheet serving as a
// character's identity anchor and records it on the MangaState. A nil state creates a
// new state.
type DesignSheetGenerator interface {
	GenerateDesignSheet(ctx context.Context, state *comic.MangaState, req DesignSheetRequest) (*comic.MangaState, error)
}

// GenerateOptions are the options shared by the panel and page generation operations.
type GenerateOptions struct {
	// Seed is the generation seed, sent only when specified (the value is recorded in
	// GenerationRecord.UsedSeed). When nil, no seed is sent and the model picks its own:
	// neither the previous UsedSeed nor the characters' registered Seed is sent for the
	// caller, because some models refuse seeds (gemini-nano-banana-3 answers 400).
	Seed *int64
	// PromptOverride replaces the automatically built prompt (empty means build it automatically).
	PromptOverride string
	// EditPrompt switches to an edit mode that takes the existing generated image
	// (GenerationRecord.ImageURL) as input instead of regenerating from scratch. Only the
	// instructed parts change, keeping the composition, pose and background (the same
	// approach as go-veo-orchestrator's EditCut). It is an error when the target panel has
	// no generated image.
	EditPrompt string
	// Model is the image generation model for this generation (required).
	// A call with an empty string is ErrInvalidRequest, and the image API is not called.
	Model string
	// AspectRatio / ImageSize are the ratio and resolution of the generated image.
	// Empty means the kit default (3:4, panels 1K, pages 2K). An unsupported value is
	// ErrInvalidRequest (silently falling back to the default leaves "not generated at
	// the ratio I asked for" going unnoticed).
	//
	// Use the same ratio for panels, pages and design sheets (see the Config description).
	AspectRatio string
	ImageSize   string
	// StyleMode is this generation's art style mode. An empty string means the prompt
	// implementation's default.
	//
	// The kit does not interpret it and passes it as is to the prompt implementation as
	// PanelPromptData.StyleMode / PagePromptData.StyleMode. Art style is per-work visual
	// direction, and the style direction and "what to avoid in that style" (the negative
	// prompt) are decided as a pair. The prompt implementation holds both, so the kit
	// carries the mode name rather than resolved text.
	StyleMode string
	// OutputDir is the base directory where generated images are saved.
	OutputDir string
}

// PanelImageGenerator is the contract that generates or regenerates panel images, one
// panel at a time or all at once, and records the result in the comic.MangaState's
// comic.GenerationRecord.
type PanelImageGenerator interface {
	GeneratePanel(ctx context.Context, state *comic.MangaState, panelID string, opts GenerateOptions) (*comic.MangaState, error)

	// GenerateAllPanels generates every panel in the state in one go.
	// Parallelism follows Config.MaxConcurrency (the default of 1 behaves like sequential
	// execution).
	//
	// Even when some fail, it returns both the state with the successes recorded and an
	// error joining the failures with errors.Join (the state is nil only when the state
	// itself was invalid). Image generation is expensive, so save the successes and
	// re-run only the rest with SkipGenerated.
	GenerateAllPanels(ctx context.Context, state *comic.MangaState, opts BatchOptions) (*comic.MangaState, error)
}

// PageImageComposer is the contract that composes panels into pages, one page at a time
// or all at once, and records the result in the comic.MangaState's comic.PageArtifact.
type PageImageComposer interface {
	ComposePage(ctx context.Context, state *comic.MangaState, page int, opts GenerateOptions) (*comic.MangaState, error)

	// ComposeAllPages composes every page in the state in one go.
	// Parallelism and the return values on error are the same as GenerateAllPanels.
	ComposeAllPages(ctx context.Context, state *comic.MangaState, opts BatchOptions) (*comic.MangaState, error)
}

// BatchOptions are the options of the batch operations (GenerateAllPanels /
// ComposeAllPages). It does not embed GenerateOptions because EditPrompt / PromptOverride,
// which target a single item, mean nothing in a batch (the same edit instruction applied
// to every target is pointless).
type BatchOptions struct {
	// Seed is the generation seed applied to every target. When nil, no seed is sent,
	// as with a nil GenerateOptions.Seed.
	Seed *int64
	// Model is the image generation model for this batch (required).
	Model string
	// AspectRatio / ImageSize are treated as in GenerateOptions.
	AspectRatio string
	ImageSize   string
	// StyleMode is this batch's art style mode (treated like GenerateOptions.StyleMode).
	StyleMode string
	// OutputDir is the base directory where generated images are saved.
	OutputDir string
	// SkipGenerated, when true, skips targets already generated (those with a
	// comic.GenerationRecord). Use it to redo only the missing part of a batch that
	// partly succeeded.
	SkipGenerated bool
	// ChapterID, when set, limits the targets to that chapter's panels and pages (empty
	// means everything).
	//
	// If the script can be built per chapter but images only all at once, "try one
	// chapter and check it" is impossible. Images are the most expensive part of the
	// process, so the unit of checking matches the script's. An unknown chapter ID is
	// ErrNotFound (a silent zero-item success would hide that nothing happened when
	// something was meant to).
	ChapterID string
	// OnRecorded, when set, is called after each success is recorded on the state, so the
	// caller can save its progress. Without it, a process that dies before the batch ends
	// loses every record, and the next run draws and pays for those images again.
	//
	// Calls come one at a time, on the goroutine that called the batch, and never hold up
	// the images being generated. The state is the one passed to the batch: read it (save
	// it), but do not change it, as other targets are still being drawn from it. A failed
	// save is the caller's to log: the batch goes on, and the next call carries everything
	// recorded so far. ctx is the batch's, so it may already be cancelled.
	OnRecorded func(ctx context.Context, state *comic.MangaState)
}

// Operations holds every assembled operation (built and returned by workflow.New).
//
// It holds no resources to release: reference images are resolved per call (gs:// is
// passed as a URI, http(s) is fetched), with no cache and no background goroutine, so
// creating and dropping it is enough and the consumer has no cleanup duty.
type Operations struct {
	Outline       OutlineGenerator
	ChapterScript ChapterScriptGenerator
	DesignSheet   DesignSheetGenerator
	Panel         PanelImageGenerator
	Page          PageImageComposer
	ShotList      ShotListImporter
	Script        ScriptImporter
}

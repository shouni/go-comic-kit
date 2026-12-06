# ⚙️ Configuration and DI (Config / DI)

[← README](../README.md)

## ports.Config

The configuration passed to `workflow.New(Args)`. **There are no required fields**; everything may be left at its zero value (`ApplyDefaults` fills it in).

What remains here is only the run control that keeps the kit working without breaking. **Model names, art style, aspect ratio and resolution are not in Config** — they all vary per work, so `GenerateOptions` / `BatchOptions` / `DesignSheetRequest` / `OutlineRequest` / `ChapterScriptOptions` take them per call. Putting a deployment-level default here would make an app that always specifies them manage a value it never uses, and that value would silently hide any omission.

Per-call values are validated by each operation before it runs, returning `ErrInvalidRequest` (no AI API call is made). An empty model name and an unsupported ratio or resolution are such cases. As before, **a typo is never dropped to the default**, because doing so lets "not generated at the ratio I asked for" go on unnoticed.

| Setting | Role |
| --- | --- |
| `MaxConcurrency` | Maximum parallelism of batch generation (does not affect single-panel or single-page operations) |
| `RateInterval` | Minimum spacing between AI calls. Text and image **share one limiter** (quota is per project). **Throughput is capped by 1/RateInterval, not by `MaxConcurrency`** |
| `RequestTimeout` | Limit per AI call (also applied to fetching an http(s) reference image). Not a limit on the whole sequence of steps |
| `CacheControl` | `Cache-Control` used when saving generated images. Empty means `ports.DefaultCacheControl` (`public, max-age=1800`). A deployment writing to a private bucket should set `private` or similar |
| `MaxChapters` / `MaxPanelsPerChapter` / `MaxPanelsPerPage` | Limits on the number of chapters, panels per chapter and panels per page |

### Values passed per call

| Field | Passed to | Default |
| --- | --- | --- |
| `Model` | `OutlineRequest` / `ChapterScriptOptions` / `GenerateOptions` / `BatchOptions` / `DesignSheetRequest` | **Required** (empty is `ErrInvalidRequest`) |
| `StyleMode` | `GenerateOptions` / `BatchOptions` / `DesignSheetRequest` | Empty means the prompt implementation's default |
| `AspectRatio` | Same as above | Empty means `3:4`. **Keep it the same** for panels, pages and sheets; otherwise the drift suppression from reference images is silently disabled. Accepted: `1:1 3:4 9:16 16:9 2:3 3:2 4:3 4:5 5:4 21:9` (every ratio the Gemini image models draw). A panel on a page with a recorded layout is drawn at the ratio nearest its slot; its character reference falls back to the ratio-agnostic one when none matches |
| `ImageSize` | Same as above | Empty means 1K for panels and 2K for pages and sheets |
| `CharacterIDs` | `OutlineRequest` | Empty means every defined character. Recorded as `MangaState.Cast` and applied to every chapter script. An undefined ID is `ErrInvalidRequest` |
| `Lang` | `OutlineRequest` | Recorded as `MangaState.Lang` and handed to the outline, chapter and page prompt implementations. The kit does not interpret it |
| `AspectRatio` | `OutlineRequest` | Recorded as `MangaState.AspectRatio` (validated like the image calls). The kit does not apply it: read it back and pass it on each image call |
| `MaxPanels` | `ChapterScriptOptions` | 0 or less means `Config.MaxPanelsPerChapter`. A short format is a property of the work, so it rides on the call |
| `MaxPanelsPerPage` | `ChapterScriptOptions` | 0 or less means `Config.MaxPanelsPerPage`; capped at `comic.MaxLayoutPanels` (8). A format drawn as one page sets it to its `MaxPanels`. Pagination covers the whole work, so pass the same value for every chapter |

## Prompt injection

The prompts of all five operations are injected through `workflow.Args`. **All five are required**; if any is nil, `workflow.New` fails to build. The kit has no built-in prompts.

| Args field | Interface | Data the implementation receives |
| --- | --- | --- |
| `OutlinePrompt` | `ports.OutlinePrompt` | `OutlinePromptData` |
| `ChapterScriptPrompt` | `ports.ChapterScriptPrompt` | `ChapterPromptData` |
| `DesignSheetPrompt` | `ports.DesignSheetPrompt` | `DesignSheetPromptData` |
| `PanelPrompt` | `ports.PanelPrompt` | `PanelPromptData` |
| `PagePrompt` | `ports.PagePrompt` | `PagePromptData` |

**The kit holding no prompts at all is deliberate.** Even structural instructions — the order matching the reference images, the panel count, the reading order — are refined differently per work. Keeping them in the kit would require a kit release for every one-character change to a prompt, so, like model names and art direction, the policy is unified on **the app owning them**. On the consuming side, set up a layer such as `internal/adapters/prompts` and gather prompt assembly there.

A `PanelPrompt` may also implement `ports.PanelEditPrompter`: a panel edit is then built with `BuildPanelEditFor(*PanelEditPromptData)`, which carries the panel, the work's `Purpose`, the ratio and the style besides the instruction, so an edit of a keyframe still is not worded as a manga panel. Without it the kit calls `BuildPanelEdit(editPrompt)` as before (v2 folds the two, see [Deprecations](deprecations.md)).

`GenerateOptions.PromptOverride` replaces **only the body** per call (the implementation's system instruction and negative prompt remain).

### ⚠️ Reference image numbers

For images, `PanelPromptData.SubjectIDs` and `PagePromptData.CharacterFile` / `PanelFile` are **the order in which images are actually attached**. Supplementary sheets come after the subjects, and each `PanelPromptData.Sheets[i].File` is its number counted across all attachments; say what each sheet is for, or the model may reproduce the sheet's layout. Always use them when writing reference numbers in a prompt. If you recount on your own, the model ends up drawing while looking at someone else's reference image. For design sheets, `DesignSheetPromptData.Referenced` plays this role: `Referenced[i]` says whether `Descriptions[i]`'s character has an image attached, and the attached images follow the subjects marked true, in order. A subject marked false (a new character with no reference yet) is drawn from her description alone — do not tell the model to follow an image for her.

## Dependencies in workflow.Args

| Field | Role |
| --- | --- |
| `Downloader` | `ports.Downloader` (the single method `GetStream`, fetching reference images over http(s); `*httpkit.Client` satisfies it as is) |
| `Reader` / `Writer` | `ports.ContentReader` / `remoteio.Writer` (reading the manuscript, saving artifacts) |
| `AIClient` | The `gemini.Generator` used for both script and image generation (shared by design sheets, panels and pages) |
| `Characters` | `*comic.Characters` (go-character-kit's `characters.json`) |
| `LetteringFont` | Optional font bytes (TrueType / OpenType) for the default Letterer of pages laid out in code (`PageComposition: "layout"`). The kit embeds no font; a font that does not parse fails `NewKit`. Pass a static weight (a Bold or Medium `.otf` / `.ttf`): a variable font is drawn at its default instance, which for some families is the hairline Thin Without it (and without `Letterer`) only model-composed pages work |
| `Letterer` | Optional `ports.Letterer` replacing the default one |
| `PanelWeigher` | Optional `ports.PanelWeigher`: how much area a panel wants when a page's tier layout is planned (wide shots, shouts and scene changes more, silent close-ups less). The kit holds the geometry, the app the vocabulary of shots; nil weighs every panel 1.0 |

`Characters` is required by `workflow.New` and not read by `workflow.NewKit`, which takes the roster per `Kit.Operations` call instead (one Kit, one call guard, any number of rosters).

The `*ports.Operations` returned by `workflow.New` / `Kit.Operations` **needs no cleanup**. Reference images are resolved per call (`gs://` passed as a URI, http(s) fetched) with no cache and no background goroutine (a `Close() error` call used to be required).

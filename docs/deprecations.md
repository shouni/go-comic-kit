# Deprecations and v2 removals

[← README](../README.md)

Names that should go are marked `// Deprecated:` with a replacement that already exists, so a consumer can move first.

## Removed in v1.16.0

These were deprecated in v1 and removed in v1.16.0 rather than waiting for v2: each had a drop-in replacement, none of them did anything (an always-nil error, a sentinel nothing returned), and the kit's one consumer had already moved. This is a break within v1; if you still use one, change to the replacement below or stay on v1.15.x.

| Removed | Replacement | Why |
| --- | --- | --- |
| `ports.Config.Validate` | Nothing: `ApplyDefaults` is the whole configuration step | It always returned nil. `Config` holds only run control and `ApplyDefaults` fills all of it; per-call values are checked by each operation |
| `ports.ErrConfigInvalid` | Check the error of `workflow.New` / `NewKit` | Nothing returned it |
| `asset.StatePath` | `asset.StateLocation` | The error was always nil |
| `asset.PanelImagePath` | `asset.PanelImageLocation` | The error was always nil |
| `asset.DesignSheetPath` | `asset.DesignSheetLocation` | The error was always nil |
| `asset.CharacterDesignPrefix` | `asset.CharacterDesignLocation` | The error was always nil |

`asset.PageImagePath` keeps its error: a page number below 1 is refused.

## Other v2 changes

* **`ports.PanelEditPrompter` folds into `ports.PanelPrompt`.** In v1 it is an optional interface, so that adding the panel and the work's purpose to edit prompts (`PanelEditPromptData`) did not break existing `PanelPrompt` implementations; the kit calls `BuildPanelEditFor` when the implementation has it and `BuildPanelEdit(editPrompt)` otherwise. v2 replaces `BuildPanelEdit(string)` with `BuildPanelEdit(*PanelEditPromptData)`.

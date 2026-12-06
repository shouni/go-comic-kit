# Deprecations and v2 removals

[← README](../README.md)

v1 keeps every exported name working. The names below are marked `// Deprecated:` and are removed in v2; each has a replacement that already exists in v1, so a consumer can move before v2 ships.

| Deprecated | Replacement | Why |
| --- | --- | --- |
| `ports.Config.Validate` | Nothing: `ApplyDefaults` is the whole configuration step | It always returns nil. `Config` holds only run control and `ApplyDefaults` fills all of it; per-call values are checked by each operation |
| `ports.ErrConfigInvalid` | Check the error of `workflow.New` / `NewKit` | Nothing returns it, and nothing will in v1 |
| `asset.StatePath` | `asset.StateLocation` | The error is always nil |
| `asset.PanelImagePath` | `asset.PanelImageLocation` | The error is always nil |
| `asset.DesignSheetPath` | `asset.DesignSheetLocation` | The error is always nil |
| `asset.CharacterDesignPrefix` | `asset.CharacterDesignLocation` | The error is always nil |

`asset.PageImagePath` keeps its error: a page number below 1 is refused.

## Other v2 changes

* **`ports.PanelEditPrompter` folds into `ports.PanelPrompt`.** In v1 it is an optional interface, so that adding the panel and the work's purpose to edit prompts (`PanelEditPromptData`) did not break existing `PanelPrompt` implementations; the kit calls `BuildPanelEditFor` when the implementation has it and `BuildPanelEdit(editPrompt)` otherwise. v2 replaces `BuildPanelEdit(string)` with `BuildPanelEdit(*PanelEditPromptData)`.

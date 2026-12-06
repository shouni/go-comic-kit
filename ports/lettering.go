package ports

import (
	"image"
	"image/draw"
)

// Sides a speaker can stand on in a panel (LetteringLine.Side).
const (
	LetteringSideLeft   = "left"
	LetteringSideRight  = "right"
	LetteringSideCenter = "center"
)

// LetteringLine is one line of text to letter into a panel.
type LetteringLine struct {
	// Kind is the comic.DialogueKind* of the line (empty reads as speech, or as narration
	// when there is no speaker).
	Kind string
	// Text is the line as written in the script.
	Text string
	// Side is where the speaker stands in the panel (LetteringSide*), so a balloon's tail can
	// point at her. Empty for a line without a speaker.
	Side string
	// HasSpeaker reports whether the line has a speaker (an empty Kind then reads as speech).
	HasSpeaker bool
}

// PanelLettering is the text of one panel, placed on a page drawn in code
// (comic.PageCompositionLayout).
type PanelLettering struct {
	// Rect is the panel's rectangle on the page. Lettering must stay inside it: a balloon
	// across a panel border reads as belonging to the next panel.
	Rect image.Rectangle
	// PageWidth is the width of the whole page in pixels, the scale lettering is sized from,
	// so text is the same size in a narrow panel and a wide one.
	PageWidth int
	// RightToLeft says the page reads right to left (Japanese): reading starts at a panel's
	// top-right corner. Otherwise it starts at the top-left.
	RightToLeft bool
	// Lines are the panel's lines in reading order.
	Lines []LetteringLine
}

// Letterer draws a panel's balloons, caption boxes and sung lines onto a page drawn in code.
// The kit ships a default implementation built from font bytes the app supplies
// (workflow.Args.LetteringFont), since the kit embeds no font; an app can inject its own
// instead (workflow.Args.Letterer).
//
// Implementations must be safe for concurrent use: pages are composed in parallel.
type Letterer interface {
	LetterPanel(dst draw.Image, req PanelLettering) error
}

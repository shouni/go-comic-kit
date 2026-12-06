// Package lettering is the kit's default ports.Letterer: it sets a panel's lines in
// balloons, caption boxes and sung-line captions with a font the app supplies,
// horizontally, inside the panel's rectangle on a page drawn in code.
//
// Placement follows the page's reading direction: the first balloon sits at the corner
// reading starts from (top-right on a page read right to left, top-left otherwise) and the
// rest follow in reading order, row by row. Sung lines (comic.DialogueKindLyric) are one
// compact translucent caption centered at the bottom of the panel, as wide as its text, never
// across the panel's frame. Text is wrapped to the box
// (Japanese may break between any two characters except before the closing marks of
// kinsoku), and the whole panel is set again smaller until everything fits; text that does
// not fit even at the smallest size is an error rather than text over the art.
package lettering

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"
	"unicode"

	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// ErrTextOverflow means a panel's lines do not fit inside it even at the smallest size.
var ErrTextOverflow = errors.New("lettering: text does not fit the panel")

// Sizes, as fractions of the page width (ports.PanelLettering.PageWidth), so a page lettered
// at 1K and at 2K looks the same.
const (
	// baseSizeRatio is the font size lettering starts at.
	baseSizeRatio = 0.024
	// minSizeRatio is the smallest it shrinks to before giving up.
	minSizeRatio = 0.013
	// shrinkStep is how much each retry shrinks the font.
	shrinkStep = 0.9
	// balloonColumns is how many full-width characters a balloon line holds at most: a
	// balloon as wide as the panel hides the art the line is about.
	balloonColumns = 9
	// captionColumns is the same for a caption box, which sits at the edge and may run wider.
	captionColumns = 14
	// lyricSizeRatio is the size sung lines start at, below baseSizeRatio: a sung line is a
	// subtitle over the art, not a character's speech, and at the balloon size a lyric caption
	// covered the figures standing at the bottom of the panel. The caption shrinks with the
	// rest of the panel (in proportion to baseSizeRatio) when the panel is crowded.
	lyricSizeRatio = 0.02
	// lyricColumns is how many full-width characters one line of the lyric caption holds at
	// most, so a long line wraps into a compact block instead of a strip across a wide panel.
	lyricColumns = 20
)

// Letterer is the default ports.Letterer. It is safe for concurrent use: the parsed font is
// read-only and each call makes its own faces.
type Letterer struct {
	font *opentype.Font
	// newFace makes a face at a pixel size; tests replace it with a fixed-width face.
	newFace func(size float64) (xfont.Face, error)
}

var _ ports.Letterer = (*Letterer)(nil)

// New parses the font lettering is set in (TrueType or OpenType bytes, for example Noto
// Sans JP).
func New(fontBytes []byte) (*Letterer, error) {
	if len(fontBytes) == 0 {
		return nil, fmt.Errorf("lettering: no font given")
	}
	f, err := opentype.Parse(fontBytes)
	if err != nil {
		return nil, fmt.Errorf("lettering: parse font: %w", err)
	}
	l := &Letterer{font: f}
	l.newFace = func(size float64) (xfont.Face, error) {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: xfont.HintingNone})
		if err != nil {
			return nil, fmt.Errorf("lettering: make face: %w", err)
		}
		return face, nil
	}
	return l, nil
}

// shape is how a line is framed.
type shape int

const (
	shapeBalloon shape = iota // speech: a rounded balloon with a tail
	shapeThought              // a rounded balloon trailing small bubbles
	shapeShout                // a balloon with a heavy outline
	shapeCaption              // narration: a rectangular box
	shapeSFX                  // a sound effect: outlined letters, no frame
	shapeLyric                // sung lines: a translucent caption at the bottom center, no tail
)

func shapeOf(line ports.LetteringLine) shape {
	switch line.Kind {
	case comic.DialogueKindNarration:
		return shapeCaption
	case comic.DialogueKindThought:
		return shapeThought
	case comic.DialogueKindShout:
		return shapeShout
	case comic.DialogueKindSFX:
		return shapeSFX
	case comic.DialogueKindLyric:
		return shapeLyric
	case comic.DialogueKindSpeech:
		return shapeBalloon
	default:
		if line.HasSpeaker {
			return shapeBalloon
		}
		return shapeCaption
	}
}

// textLine is one set line: its text and the rectangle its advance and line height take.
type textLine struct {
	text string
	rect image.Rectangle
}

// box is one placed frame with its text.
type box struct {
	shape shape
	rect  image.Rectangle // the frame (for a band, the band)
	text  image.Rectangle // the area the text is set in, inside rect
	lines []textLine
	// tail is the balloon tail's base (two points on the balloon) and tip, for a balloon
	// or a thought; nil when there is no room or no speaker.
	tail *[3]fixed.Point26_6
	side string
}

// layoutResult is a panel set at one size.
type layoutResult struct {
	size  float64
	boxes []box
}

// LetterPanel sets the panel's lines and draws them onto dst.
func (l *Letterer) LetterPanel(dst draw.Image, req ports.PanelLettering) error {
	lines := l.sanitize(req.Lines)
	if len(lines) == 0 {
		return nil
	}
	result, err := l.layout(req, lines)
	if err != nil {
		return err
	}
	f, err := l.faces(result.size)
	if err != nil {
		return err
	}
	defer f.close()
	for _, b := range result.boxes {
		drawBox(dst, b, result.size, f)
	}
	return nil
}

// faceSet is the two faces one panel is set in: dialogue at the panel's size and sung
// lines at the smaller lyric size.
type faceSet struct {
	text, lyric xfont.Face
	lyricSize   float64
}

func (f faceSet) close() {
	_ = f.text.Close()
	_ = f.lyric.Close()
}

// lyricSizeFor returns the size sung lines are set at when dialogue is set at size.
func lyricSizeFor(size float64) float64 {
	return math.Max(size*lyricSizeRatio/baseSizeRatio, 8)
}

// faces makes both faces for a panel set at size.
func (l *Letterer) faces(size float64) (faceSet, error) {
	text, err := l.face(size)
	if err != nil {
		return faceSet{}, err
	}
	lyricSize := lyricSizeFor(size)
	lyric, err := l.face(lyricSize)
	if err != nil {
		_ = text.Close()
		return faceSet{}, err
	}
	return faceSet{text: text, lyric: lyric, lyricSize: lyricSize}, nil
}

// sanitize drops blank lines and characters the font has no glyph for (a missing glyph
// would be drawn as a box).
func (l *Letterer) sanitize(lines []ports.LetteringLine) []ports.LetteringLine {
	var buf sfnt.Buffer
	out := make([]ports.LetteringLine, 0, len(lines))
	for _, line := range lines {
		var sb strings.Builder
		for _, r := range strings.TrimSpace(line.Text) {
			if unicode.IsSpace(r) {
				sb.WriteRune(' ')
				continue
			}
			if l.font == nil {
				sb.WriteRune(r)
				continue
			}
			if gi, err := l.font.GlyphIndex(&buf, r); err == nil && gi != 0 {
				sb.WriteRune(r)
			}
		}
		if text := strings.Join(strings.Fields(sb.String()), " "); text != "" {
			line.Text = text
			out = append(out, line)
		}
	}
	return out
}

// face makes a face at the given pixel size. Faces are not safe for concurrent use, so each
// call makes its own.
func (l *Letterer) face(size float64) (xfont.Face, error) {
	return l.newFace(size)
}

// layout sets the panel at the largest size, from baseSizeRatio down to minSizeRatio of the
// page width, at which every line fits inside the panel without overlapping another.
func (l *Letterer) layout(req ports.PanelLettering, lines []ports.LetteringLine) (layoutResult, error) {
	pageWidth := float64(req.PageWidth)
	if pageWidth <= 0 {
		pageWidth = float64(req.Rect.Dx())
	}
	minSize := math.Max(pageWidth*minSizeRatio, 8)
	for size := math.Max(pageWidth*baseSizeRatio, minSize); ; size *= shrinkStep {
		if size < minSize {
			size = minSize
		}
		f, err := l.faces(size)
		if err != nil {
			return layoutResult{}, err
		}
		boxes, ok := place(req, lines, size, f)
		f.close()
		if ok {
			return layoutResult{size: size, boxes: boxes}, nil
		}
		if size <= minSize {
			return layoutResult{}, fmt.Errorf("%w (%d lines in a %dx%d panel)", ErrTextOverflow, len(lines), req.Rect.Dx(), req.Rect.Dy())
		}
	}
}

// metrics are the sizes derived from one font size.
type metrics struct {
	lineHeight int
	pad        int // between the panel edge and any frame
	gap        int // between two frames
	tail       int // a balloon tail's length
}

func metricsFor(size float64, face xfont.Face) metrics {
	m := face.Metrics()
	height := m.Ascent.Ceil() + m.Descent.Ceil()
	return metrics{
		lineHeight: int(math.Ceil(float64(height) * 1.12)),
		pad:        int(math.Ceil(size * 0.45)),
		gap:        int(math.Ceil(size * 0.35)),
		tail:       int(math.Ceil(size * 1.1)),
	}
}

// framePadding returns the space between a frame and its text, across and down.
func framePadding(s shape, size float64) (int, int) {
	switch s {
	case shapeBalloon, shapeThought, shapeShout:
		return int(math.Ceil(size * 0.85)), int(math.Ceil(size * 0.6))
	case shapeCaption:
		return int(math.Ceil(size * 0.45)), int(math.Ceil(size * 0.3))
	case shapeLyric:
		return int(math.Ceil(size * 0.7)), int(math.Ceil(size * 0.35))
	default:
		return int(math.Ceil(size * 0.2)), int(math.Ceil(size * 0.15))
	}
}

// place lays out every line at one size, or reports that they do not fit.
func place(req ports.PanelLettering, lines []ports.LetteringLine, size float64, f faceSet) ([]box, bool) {
	face := f.text
	m := metricsFor(size, face)
	inner := req.Rect.Inset(m.pad)
	if inner.Empty() {
		return nil, false
	}

	var framed, sung []ports.LetteringLine
	for _, line := range lines {
		if shapeOf(line) == shapeLyric {
			sung = append(sung, line)
		} else {
			framed = append(framed, line)
		}
	}

	// Sung lines: one caption at the bottom center, fitted to its text. The art runs under
	// it on both sides, so the figures a sung panel is usually about stay in view.
	bottom := inner.Max.Y
	var lyricBoxes []box
	if len(sung) > 0 {
		caption, ok := placeLyricCaption(sung, f, inner)
		if !ok {
			return nil, false
		}
		lyricBoxes = append(lyricBoxes, caption)
		bottom = caption.rect.Min.Y - m.gap
	}

	area := image.Rect(inner.Min.X, inner.Min.Y, inner.Max.X, bottom)
	rowBoxes, ok := placeRows(req, framed, size, face, m, area)
	if !ok {
		return nil, false
	}
	return append(rowBoxes, lyricBoxes...), true
}

// placeLyricCaption sets every sung line of a panel in one caption, each line wrapped on its
// own, centered and sitting on the bottom of inner.
func placeLyricCaption(lines []ports.LetteringLine, f faceSet, inner image.Rectangle) (box, bool) {
	m := metricsFor(f.lyricSize, f.lyric)
	padX, padY := framePadding(shapeLyric, f.lyricSize)
	maxText := min(int(f.lyricSize*lyricColumns), inner.Dx()-2*padX)
	if maxText <= 0 {
		return box{}, false
	}
	var wrapped []string
	for _, line := range lines {
		part, ok := wrapBalanced(f.lyric, line.Text, maxText)
		if !ok {
			return box{}, false
		}
		wrapped = append(wrapped, part...)
	}
	textW := 0
	for _, w := range wrapped {
		textW = max(textW, measure(f.lyric, w))
	}
	w := textW + 2*padX
	h := len(wrapped)*m.lineHeight + 2*padY
	x0 := inner.Min.X + (inner.Dx()-w)/2
	rect := image.Rect(x0, inner.Max.Y-h, x0+w, inner.Max.Y)
	if rect.Min.Y < inner.Min.Y || !rect.In(inner) {
		return box{}, false
	}
	text := image.Rect(rect.Min.X+padX, rect.Min.Y+padY, rect.Max.X-padX, rect.Max.Y-padY)
	return box{shape: shapeLyric, rect: rect, text: text, lines: setLines(f.lyric, wrapped, text, m, true)}, true
}

// placeRows places the balloons and boxes in reading order: from the corner reading starts
// at, along the top row toward where reading goes, then on a new row below.
func placeRows(req ports.PanelLettering, lines []ports.LetteringLine, size float64, face xfont.Face, m metrics, area image.Rectangle) ([]box, bool) {
	if len(lines) == 0 {
		return nil, true
	}
	if area.Empty() {
		return nil, false
	}
	columns := float64(balloonColumns)
	var boxes []box
	rowTop, rowBottom := area.Min.Y, area.Min.Y
	cursor := area.Max.X // where the next frame's starting edge goes
	if !req.RightToLeft {
		cursor = area.Min.X
	}
	inRow := 0
	for _, line := range lines {
		s := shapeOf(line)
		padX, padY := framePadding(s, size)
		cols := columns
		if s == shapeCaption {
			cols = captionColumns
		}
		maxText := min(int(size*cols), area.Dx()-2*padX)
		wrapped, ok := wrapBalanced(face, line.Text, maxText)
		if !ok {
			return nil, false
		}
		textW := 0
		for _, w := range wrapped {
			textW = max(textW, measure(face, w))
		}
		w := textW + 2*padX
		h := len(wrapped)*m.lineHeight + 2*padY
		below := 0
		if s == shapeBalloon || s == shapeShout || s == shapeThought {
			below = m.tail
		}

		fits := func() bool {
			if req.RightToLeft {
				return cursor-w >= area.Min.X
			}
			return cursor+w <= area.Max.X
		}
		if inRow > 0 && !fits() {
			rowTop, inRow = rowBottom+m.gap, 0
			cursor = area.Max.X
			if !req.RightToLeft {
				cursor = area.Min.X
			}
		}
		if !fits() {
			return nil, false
		}
		// Later frames in a row sit a little lower, so the eye steps down as it reads on.
		top := rowTop + inRow*int(size*0.5)
		x0 := cursor
		if req.RightToLeft {
			x0 = cursor - w
		}
		rect := image.Rect(x0, top, x0+w, top+h)
		if rect.Max.Y+below > area.Max.Y {
			if below > 0 && rect.Max.Y <= area.Max.Y {
				below = 0 // no room for a tail: the balloon still fits without one
			} else {
				return nil, false
			}
		}
		text := image.Rect(rect.Min.X+padX, rect.Min.Y+padY, rect.Max.X-padX, rect.Max.Y-padY)
		b := box{shape: s, rect: rect, text: text, lines: setLines(face, wrapped, text, m, s != shapeCaption), side: line.Side}
		if below > 0 && line.HasSpeaker {
			b.tail = tailFor(rect, line.Side, below, size, area)
		}
		boxes = append(boxes, b)
		rowBottom = max(rowBottom, rect.Max.Y+below)
		if req.RightToLeft {
			cursor = x0 - m.gap
		} else {
			cursor = x0 + w + m.gap
		}
		inRow++
	}
	return boxes, true
}

// tailFor returns a balloon tail from the balloon's bottom toward the speaker's side,
// kept inside area.
func tailFor(rect image.Rectangle, side string, length int, size float64, area image.Rectangle) *[3]fixed.Point26_6 {
	cx := float64(rect.Min.X+rect.Max.X) / 2
	dir := 0.0
	switch side {
	case ports.LetteringSideLeft:
		dir = -1
	case ports.LetteringSideRight:
		dir = 1
	}
	baseX := cx + dir*float64(rect.Dx())*0.18
	half := size * 0.42
	baseY := float64(rect.Max.Y) - size*0.35
	tipX := baseX + dir*float64(length)*0.7
	tipY := float64(rect.Max.Y + length)
	tipX = math.Min(math.Max(tipX, float64(area.Min.X)), float64(area.Max.X))
	tipY = math.Min(tipY, float64(area.Max.Y))
	return &[3]fixed.Point26_6{
		{X: f26(baseX - half), Y: f26(baseY)},
		{X: f26(baseX + half), Y: f26(baseY)},
		{X: f26(tipX), Y: f26(tipY)},
	}
}

func f26(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * 64)) }

// setLines places wrapped lines inside the text area, centered or start-aligned.
func setLines(face xfont.Face, wrapped []string, area image.Rectangle, m metrics, centered bool) []textLine {
	out := make([]textLine, len(wrapped))
	for i, text := range wrapped {
		w := measure(face, text)
		x := area.Min.X
		if centered {
			x = area.Min.X + (area.Dx()-w)/2
		}
		y := area.Min.Y + i*m.lineHeight
		out[i] = textLine{text: text, rect: image.Rect(x, y, x+w, y+m.lineHeight)}
	}
	return out
}

// measure returns the advance of text in whole pixels, rounded up.
func measure(face xfont.Face, text string) int {
	return xfont.MeasureString(face, text).Ceil()
}

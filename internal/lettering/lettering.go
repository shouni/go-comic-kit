// Package lettering is the kit's default ports.Letterer: it sets a panel's lines in
// balloons, caption boxes and sung-line bands with a font the app supplies, horizontally,
// inside the panel's rectangle on a page drawn in code.
//
// Placement follows the page's reading direction: the first balloon sits at the corner
// reading starts from (top-right on a page read right to left, top-left otherwise) and the
// rest follow in reading order, row by row. Sung lines (comic.DialogueKindLyric) are bands
// across the bottom of the panel, never across a tier border. Text is wrapped to the box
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
	shapeLyric                // a sung line: a band across the bottom, no frame or tail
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
	face, err := l.face(result.size)
	if err != nil {
		return err
	}
	defer func() { _ = face.Close() }()
	for _, b := range result.boxes {
		drawBox(dst, b, result.size, face)
	}
	return nil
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
		face, err := l.face(size)
		if err != nil {
			return layoutResult{}, err
		}
		boxes, ok := place(req, lines, size, face)
		_ = face.Close()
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
	case shapeCaption, shapeLyric:
		return int(math.Ceil(size * 0.45)), int(math.Ceil(size * 0.3))
	default:
		return int(math.Ceil(size * 0.2)), int(math.Ceil(size * 0.15))
	}
}

// place lays out every line at one size, or reports that they do not fit.
func place(req ports.PanelLettering, lines []ports.LetteringLine, size float64, face xfont.Face) ([]box, bool) {
	m := metricsFor(size, face)
	inner := req.Rect.Inset(m.pad)
	if inner.Empty() {
		return nil, false
	}

	var framed, bands []ports.LetteringLine
	for _, line := range lines {
		if shapeOf(line) == shapeLyric {
			bands = append(bands, line)
		} else {
			framed = append(framed, line)
		}
	}

	// Sung lines: bands stacked at the bottom of the panel, as wide as it is.
	bottom := inner.Max.Y
	var bandBoxes []box
	for i := len(bands) - 1; i >= 0; i-- {
		padX, padY := framePadding(shapeLyric, size)
		width := inner.Dx() - 2*padX
		wrapped, ok := wrap(face, bands[i].Text, width)
		if !ok {
			return nil, false
		}
		height := len(wrapped)*m.lineHeight + 2*padY
		rect := image.Rect(inner.Min.X, bottom-height, inner.Max.X, bottom)
		if rect.Min.Y < inner.Min.Y {
			return nil, false
		}
		text := image.Rect(rect.Min.X+padX, rect.Min.Y+padY, rect.Max.X-padX, rect.Max.Y-padY)
		bandBoxes = append([]box{{shape: shapeLyric, rect: rect, text: text, lines: setLines(face, wrapped, text, m, true)}}, bandBoxes...)
		bottom = rect.Min.Y - m.gap
	}

	area := image.Rect(inner.Min.X, inner.Min.Y, inner.Max.X, bottom)
	rowBoxes, ok := placeRows(req, framed, size, face, m, area)
	if !ok {
		return nil, false
	}
	return append(rowBoxes, bandBoxes...), true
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

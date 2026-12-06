package lettering

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"strings"
	"testing"

	xfont "golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/ports"
)

// monoFace is a fixed-width face: every full-width (CJK) character is size wide and
// everything else half that. The kit embeds no font, so the Japanese layout is checked
// against it; drawing is checked with the Go font below.
type monoFace struct{ size int }

func (f monoFace) advance(r rune) fixed.Int26_6 {
	if isCJK(r) {
		return fixed.I(f.size)
	}
	return fixed.I(f.size / 2)
}

func (monoFace) Close() error { return nil }
func (f monoFace) Glyph(_ fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	return image.Rectangle{}, nil, image.Point{}, f.advance(r), true
}
func (f monoFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	return fixed.R(0, -f.size, f.size, 0), f.advance(r), true
}
func (f monoFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) { return f.advance(r), true }
func (monoFace) Kern(_, _ rune) fixed.Int26_6                { return 0 }
func (f monoFace) Metrics() xfont.Metrics {
	return xfont.Metrics{Height: fixed.I(f.size), Ascent: fixed.I(f.size * 4 / 5), Descent: fixed.I(f.size / 5)}
}

func monoLetterer() *Letterer {
	return &Letterer{newFace: func(size float64) (xfont.Face, error) { return monoFace{size: int(size)}, nil }}
}

func TestWrapHonoursKinsoku(t *testing.T) {
	t.Parallel()
	face := monoFace{size: 10}
	// Five characters per line: the 。 would start line 2, so お moves down with it.
	got, ok := wrap(face, "あいうえお。かきく", 50)
	if !ok {
		t.Fatal("wrap failed")
	}
	if want := []string{"あいうえ", "お。かきく"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrap = %q, want %q", got, want)
	}
	// An opening bracket does not end a line.
	got, _ = wrap(face, "あいうえ「おか」", 50)
	if strings.HasSuffix(got[0], "「") {
		t.Errorf("wrap = %q, a line ends with an opening mark", got)
	}
	// A Latin word stays whole, and a space at a break is dropped.
	got, _ = wrap(face, "Run with me now", 50)
	for _, line := range got {
		if strings.HasPrefix(line, " ") || strings.HasSuffix(line, " ") {
			t.Errorf("wrap = %q, a line keeps its edge space", got)
		}
	}
	if strings.Join(got, " ") != "Run with me now" {
		t.Errorf("wrap = %q, words were split", got)
	}
	// A word wider than the line is broken between its letters rather than overflowing.
	got, ok = wrap(face, "Supercalifragilistic", 50)
	if !ok || len(got) < 2 {
		t.Errorf("wrap = %q, %v; want a long word split over lines", got, ok)
	}
	if _, ok := wrap(face, "あ", 5); ok {
		t.Error("wrap succeeded with a line narrower than one character")
	}
}

// A line breaks after a clause end near its end rather than inside the next word, and a
// balanced wrap evens the lines out instead of leaving one character on the last.
func TestWrapPrefersClauseEndsAndBalancedLines(t *testing.T) {
	t.Parallel()
	face := monoFace{size: 10}
	got, _ := wrap(face, "ねえ、聞いて。ずっと言えなかった", 90)
	if got[0] != "ねえ、聞いて。" {
		t.Errorf("wrap = %q, want the first line to end at 。", got)
	}
	got, _ = wrapBalanced(face, "放課後、誰もいないはずの屋上で。", 150)
	if len(got) != 2 || len([]rune(got[1])) < 5 {
		t.Errorf("wrapBalanced = %q, want two lines of similar length", got)
	}
}

var sampleTexts = []string{
	"こんにちは！",
	"今日はいい天気だね。屋上でお昼にしよう？",
	"Run!",
	"Nothing between us, only the city lights",
	"「待って」と言いかけて、やめた。",
	"ねえ、聞いて。ずっと言えなかったことがあるの。",
	"放課後の音楽室、誰もいないはずの時間。",
	"Let's go 3, 2, 1!",
	"ー・・・。",
}

var kinds = []string{"", comic.DialogueKindSpeech, comic.DialogueKindNarration, comic.DialogueKindLyric,
	comic.DialogueKindShout, comic.DialogueKindThought, comic.DialogueKindSFX}

// Every set line stays inside its frame's text area, every frame inside the panel, and no
// two frames overlap — at any panel shape, with any mix of lines. When the lines cannot fit,
// the answer is ErrTextOverflow, never text over the border.
func TestLayoutNeverLeavesItsBox(t *testing.T) {
	t.Parallel()
	l := monoLetterer()
	rng := rand.New(rand.NewPCG(1, 2))
	fitted := 0
	for i := range 600 {
		w, h := 150+rng.IntN(1300), 150+rng.IntN(1300)
		rect := image.Rect(40, 60, 40+w, 60+h)
		var lines []ports.LetteringLine
		for range 1 + rng.IntN(4) {
			lines = append(lines, ports.LetteringLine{
				Kind:       kinds[rng.IntN(len(kinds))],
				Text:       sampleTexts[rng.IntN(len(sampleTexts))],
				Side:       []string{"", ports.LetteringSideLeft, ports.LetteringSideRight, ports.LetteringSideCenter}[rng.IntN(4)],
				HasSpeaker: rng.IntN(2) == 0,
			})
		}
		req := ports.PanelLettering{Rect: rect, PageWidth: 1536, RightToLeft: rng.IntN(2) == 0, Lines: lines}
		result, err := l.layout(req, l.sanitize(lines))
		if err != nil {
			if !errors.Is(err, ErrTextOverflow) {
				t.Fatalf("case %d: err = %v, want ErrTextOverflow", i, err)
			}
			continue
		}
		fitted++
		for j, b := range result.boxes {
			if !b.rect.In(rect) {
				t.Fatalf("case %d: frame %v leaves the panel %v", i, b.rect, rect)
			}
			if !b.text.In(b.rect) {
				t.Fatalf("case %d: text area %v leaves its frame %v", i, b.text, b.rect)
			}
			for _, line := range b.lines {
				if !line.rect.In(b.text) {
					t.Fatalf("case %d: line %q at %v leaves its text area %v", i, line.text, line.rect, b.text)
				}
			}
			if b.tail != nil {
				tip := image.Pt(b.tail[2].X.Round(), b.tail[2].Y.Round())
				if !tip.In(rect.Inset(-1)) {
					t.Fatalf("case %d: tail tip %v leaves the panel %v", i, tip, rect)
				}
			}
			for _, other := range result.boxes[j+1:] {
				if b.rect.Overlaps(other.rect) {
					t.Fatalf("case %d: frames %v and %v overlap", i, b.rect, other.rect)
				}
			}
		}
	}
	if fitted < 400 {
		t.Errorf("only %d of 600 panels fitted; the layout gives up too easily", fitted)
	}
}

// The first frame sits at the corner reading starts from, and a sung line is a caption at
// the bottom of the panel.
func TestLayoutStartsWhereReadingStarts(t *testing.T) {
	t.Parallel()
	l := monoLetterer()
	rect := image.Rect(0, 0, 900, 700)
	lines := []ports.LetteringLine{
		{Kind: comic.DialogueKindSpeech, Text: "おはよう", HasSpeaker: true, Side: ports.LetteringSideLeft},
		{Kind: comic.DialogueKindSpeech, Text: "おはよう！", HasSpeaker: true, Side: ports.LetteringSideRight},
		{Kind: comic.DialogueKindLyric, Text: "ここから始まる"},
	}
	rtl, err := l.layout(ports.PanelLettering{Rect: rect, PageWidth: 1536, RightToLeft: true, Lines: lines}, lines)
	if err != nil {
		t.Fatal(err)
	}
	first, second, band := rtl.boxes[0], rtl.boxes[1], rtl.boxes[2]
	if first.rect.Max.X < rect.Max.X-60 || second.rect.Max.X > first.rect.Min.X {
		t.Errorf("right to left: first %v, second %v; want the first at the right and the second to its left", first.rect, second.rect)
	}
	if band.shape != shapeLyric || band.rect.Max.Y < rect.Max.Y-60 || band.tail != nil {
		t.Errorf("lyric = %+v, want a tail-less caption at the bottom", band)
	}

	ltr, err := l.layout(ports.PanelLettering{Rect: rect, PageWidth: 1536, Lines: lines}, lines)
	if err != nil {
		t.Fatal(err)
	}
	if ltr.boxes[0].rect.Min.X > rect.Min.X+60 || ltr.boxes[1].rect.Min.X < ltr.boxes[0].rect.Max.X {
		t.Errorf("left to right: %v then %v; want the first at the left", ltr.boxes[0].rect, ltr.boxes[1].rect)
	}
	// The tail leans toward the speaker's side.
	if tail := first.tail; tail == nil || tail[2].X >= (tail[0].X+tail[1].X)/2 {
		t.Errorf("left speaker's tail = %v, want it to lean left", first.tail)
	}
}

// Sung lines are one compact caption: as wide as its text rather than the panel, centered,
// sitting on the bottom of the panel, set smaller than dialogue, and wrapped into a block on a
// wide panel instead of running across it.
func TestLyricsAreACompactCaptionAtTheBottomCenter(t *testing.T) {
	t.Parallel()
	l := monoLetterer()
	rect := image.Rect(100, 50, 1500, 650)
	lines := []ports.LetteringLine{
		{Kind: comic.DialogueKindSpeech, Text: "おはよう", HasSpeaker: true},
		{Kind: comic.DialogueKindLyric, Text: "赤い光が点滅する"},
		{Kind: comic.DialogueKindLyric, Text: strings.Repeat("ずっと続く道の先へ", 4)},
	}
	result, err := l.layout(ports.PanelLettering{Rect: rect, PageWidth: 1536, RightToLeft: true, Lines: lines}, lines)
	if err != nil {
		t.Fatal(err)
	}
	var captions []box
	for _, b := range result.boxes {
		if b.shape == shapeLyric {
			captions = append(captions, b)
		}
	}
	if len(captions) != 1 {
		t.Fatalf("got %d lyric captions, want one holding every sung line", len(captions))
	}
	c := captions[0]
	if c.rect.Dx() > rect.Dx()/2 {
		t.Errorf("caption is %d wide in a %d-wide panel; want it fitted to its text", c.rect.Dx(), rect.Dx())
	}
	if center, panelCenter := (c.rect.Min.X+c.rect.Max.X)/2, (rect.Min.X+rect.Max.X)/2; center < panelCenter-1 || center > panelCenter+1 {
		t.Errorf("caption center x = %d, want the panel's %d", center, panelCenter)
	}
	if gap := rect.Max.Y - c.rect.Max.Y; gap < 0 || gap > 40 {
		t.Errorf("caption ends %d above the panel bottom, want it at the bottom", gap)
	}
	if len(c.lines) < 3 {
		t.Errorf("caption has %d lines, want the long line wrapped into a block", len(c.lines))
	}
	if lyric, text := c.lines[0].rect.Dy(), result.boxes[0].lines[0].rect.Dy(); lyric >= text {
		t.Errorf("lyric line height %d, dialogue %d; want sung lines set smaller", lyric, text)
	}
	if c.tail != nil {
		t.Error("caption has a tail")
	}
}

// The caption is a translucent veil: the art under it is darkened, not covered, and its
// letters are white.
func TestLyricCaptionLetsTheArtShowThrough(t *testing.T) {
	t.Parallel()
	l, err := New(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	page := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for i := range page.Pix {
		page.Pix[i] = 0xff
	}
	rect := image.Rect(0, 0, 800, 600)
	if err := l.LetterPanel(page, ports.PanelLettering{Rect: rect, PageWidth: 800, Lines: []ports.LetteringLine{
		{Kind: comic.DialogueKindLyric, Text: "la la la"},
	}}); err != nil {
		t.Fatal(err)
	}
	result, err := l.layout(ports.PanelLettering{Rect: rect, PageWidth: 800, Lines: []ports.LetteringLine{{Kind: comic.DialogueKindLyric, Text: "la la la"}}},
		[]ports.LetteringLine{{Kind: comic.DialogueKindLyric, Text: "la la la"}})
	if err != nil {
		t.Fatal(err)
	}
	c := result.boxes[0]
	// Just inside the caption's left padding: veil, no letters.
	veil := page.RGBAAt(c.rect.Min.X+c.rect.Dx()/2, c.rect.Min.Y+2)
	if veil.R < 60 || veil.R > 140 {
		t.Errorf("caption background over white = %v, want a translucent dark veil", veil)
	}
	white := 0
	for y := c.text.Min.Y; y < c.text.Max.Y; y++ {
		for x := c.text.Min.X; x < c.text.Max.X; x++ {
			if page.RGBAAt(x, y).R > 230 {
				white++
			}
		}
	}
	if white == 0 {
		t.Error("no white letters inside the caption")
	}
}

func TestLayoutShrinksBeforeGivingUp(t *testing.T) {
	t.Parallel()
	l := monoLetterer()
	long := strings.Repeat("ながいせりふ", 12)
	lines := []ports.LetteringLine{{Kind: comic.DialogueKindNarration, Text: long}}
	small, err := l.layout(ports.PanelLettering{Rect: image.Rect(0, 0, 360, 300), PageWidth: 1536, Lines: lines}, lines)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}
	if small.size >= 1536*baseSizeRatio {
		t.Errorf("size = %v, want it shrunk below the base %v", small.size, 1536*baseSizeRatio)
	}
	_, err = l.layout(ports.PanelLettering{Rect: image.Rect(0, 0, 80, 60), PageWidth: 1536, Lines: lines}, lines)
	if !errors.Is(err, ErrTextOverflow) {
		t.Errorf("err = %v, want ErrTextOverflow for a panel too small for the text", err)
	}
}

// Drawing with a real font puts ink inside the panel and nothing outside it.
func TestLetterPanelDrawsOnlyInsideThePanel(t *testing.T) {
	t.Parallel()
	l, err := New(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	page := image.NewRGBA(image.Rect(0, 0, 800, 600))
	for i := range page.Pix {
		page.Pix[i] = 0x80 // grey, so white and black both show
	}
	rect := image.Rect(100, 100, 600, 450)
	err = l.LetterPanel(page, ports.PanelLettering{Rect: rect, PageWidth: 800, Lines: []ports.LetteringLine{
		{Kind: comic.DialogueKindSpeech, Text: "Hello there!", HasSpeaker: true, Side: ports.LetteringSideRight},
		{Kind: comic.DialogueKindNarration, Text: "Meanwhile"},
		{Kind: comic.DialogueKindLyric, Text: "la la la"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	grey := color.RGBA{0x80, 0x80, 0x80, 0x80}
	inside, outside := 0, 0
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			if page.RGBAAt(x, y) == grey {
				continue
			}
			if image.Pt(x, y).In(rect) {
				inside++
			} else {
				outside++
			}
		}
	}
	if inside == 0 || outside != 0 {
		t.Errorf("changed pixels: %d inside, %d outside the panel; want some inside and none outside", inside, outside)
	}
}

func TestNewRefusesNoFont(t *testing.T) {
	t.Parallel()
	if _, err := New(nil); err == nil {
		t.Error("New(nil) succeeded")
	}
	if _, err := New([]byte("not a font")); err == nil {
		t.Error("New(garbage) succeeded")
	}
}

func ExampleLetterer_LetterPanel() {
	l, _ := New(goregular.TTF)
	page := image.NewRGBA(image.Rect(0, 0, 600, 800))
	err := l.LetterPanel(page, ports.PanelLettering{Rect: image.Rect(20, 20, 580, 400), PageWidth: 600, Lines: []ports.LetteringLine{
		{Kind: comic.DialogueKindSpeech, Text: "Ready?", HasSpeaker: true},
	}})
	fmt.Println(err)
	// Output: <nil>
}

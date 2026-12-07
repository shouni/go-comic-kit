package operations

import (
	"image"
	"image/color"
	"math/rand/v2"
	"testing"
)

// art fills r with a noisy picture: no row or column of it is one flat colour.
func art(img *image.RGBA, r image.Rectangle, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 1))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, color.RGBA{uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), 255})
		}
	}
}

func fill(img *image.RGBA, r image.Rectangle, c color.Color) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.Set(x, y, c)
		}
	}
}

// A white margin with a black frame line inside it, as the image model draws it, is trimmed
// down to the art.
func TestTrimPanelMarginRemovesADrawnFrame(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 400, 500))
	fill(img, img.Bounds(), color.White)
	fill(img, image.Rect(26, 26, 374, 474), color.Black)
	art(img, image.Rect(29, 29, 371, 471), 1)
	if got, want := trimPanelMargin(img), image.Rect(29, 29, 371, 471); got != want {
		t.Errorf("trimmed to %v, want %v", got, want)
	}
}

// Art that is flat along one or two edges (a white sky, a floor) keeps them: a frame runs
// around the panel.
func TestTrimPanelMarginKeepsFlatArtAtAnEdge(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 400, 500))
	art(img, img.Bounds(), 2)
	fill(img, image.Rect(0, 0, 400, 60), color.White)       // sky along the top
	fill(img, image.Rect(0, 470, 400, 500), color.Gray{60}) // floor along the bottom
	if got := trimPanelMargin(img); got != img.Bounds() {
		t.Errorf("trimmed to %v, want the whole panel", got)
	}
}

// A panel that is flat all over (a blank test image) is never cut past the cap.
func TestTrimPanelMarginIsCapped(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 400, 500))
	fill(img, img.Bounds(), color.White)
	got := trimPanelMargin(img)
	if got.Min.X > 48 || got.Min.Y > 60 || 400-got.Max.X > 48 || 500-got.Max.Y > 60 {
		t.Errorf("trimmed to %v, deeper than 12%% on a side", got)
	}
}

func TestTrimPanelMarginLeavesAFullBleedPanel(t *testing.T) {
	t.Parallel()
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	art(img, img.Bounds(), 3)
	if got := trimPanelMargin(img); got != img.Bounds() {
		t.Errorf("trimmed to %v, want the whole panel", got)
	}
}

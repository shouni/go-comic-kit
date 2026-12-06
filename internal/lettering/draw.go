package lettering

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	xfont "golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

var (
	ink   = image.NewUniform(color.Black)
	paper = image.NewUniform(color.White)
	// lyricFill is the sung-line caption's background: black at about 63% over the art, with
	// white letters. Dark rather than light because the art under it ranges from night skies
	// to white walls, and a light box over a bright scene read as a grey patch with dark
	// letters competing with the drawing's own black line art; white letters on a dark veil
	// are the subtitle convention and stand apart from line art. At this opacity even over
	// pure white the veil comes out about RGB 95, which leaves white letters a contrast of
	// about 6:1 (WCAG AA asks 4.5:1 for text), while the scene's colours still show through.
	lyricFill = image.NewUniform(color.NRGBA{A: 160})
)

// drawBox draws one frame and its text.
func drawBox(dst draw.Image, b box, size float64, f faceSet) {
	face := f.text
	stroke := math.Max(2, size*0.09)
	switch b.shape {
	case shapeBalloon, shapeShout:
		if b.shape == shapeShout {
			stroke *= 2.2
		}
		drawBalloon(dst, b, stroke)
		drawText(dst, b, face, ink)
	case shapeThought:
		drawBalloon(dst, box{rect: b.rect}, stroke)
		drawThoughtBubbles(dst, b, size, stroke)
		drawText(dst, b, face, ink)
	case shapeCaption:
		fillPath(dst, b.rect, ink, func(z *vector.Rasterizer, o image.Point) { rectPath(z, o, b.rect, 0) })
		fillPath(dst, b.rect, paper, func(z *vector.Rasterizer, o image.Point) { rectPath(z, o, b.rect, stroke) })
		drawText(dst, b, face, ink)
	case shapeLyric:
		radius := math.Min(f.lyricSize*0.5, float64(b.rect.Dy())/2)
		fillPath(dst, b.rect, lyricFill, func(z *vector.Rasterizer, o image.Point) { roundedRectPath(z, o, b.rect, 0, radius) })
		drawText(dst, b, f.lyric, paper)
	default: // shapeSFX: outlined letters, no frame
		halo := int(math.Max(1, stroke))
		for dx := -halo; dx <= halo; dx += halo {
			for dy := -halo; dy <= halo; dy += halo {
				if dx != 0 || dy != 0 {
					drawTextAt(dst, b, face, paper, image.Pt(dx, dy))
				}
			}
		}
		drawText(dst, b, face, ink)
	}
}

// drawBalloon draws a rounded balloon with its tail: the outline in black, then the inside
// in white, inset by the stroke.
func drawBalloon(dst draw.Image, b box, stroke float64) {
	bounds := b.rect
	if b.tail != nil {
		bounds = bounds.Union(image.Rect(b.tail[2].X.Floor()-1, b.tail[2].Y.Floor()-1, b.tail[2].X.Ceil()+1, b.tail[2].Y.Ceil()+1))
	}
	fillPath(dst, bounds, ink, func(z *vector.Rasterizer, o image.Point) {
		roundedPath(z, o, b.rect, 0)
		if b.tail != nil {
			tailPath(z, o, b.tail, 0)
		}
	})
	fillPath(dst, bounds, paper, func(z *vector.Rasterizer, o image.Point) {
		roundedPath(z, o, b.rect, stroke)
		if b.tail != nil {
			tailPath(z, o, b.tail, stroke)
		}
	})
}

// drawThoughtBubbles trails two small bubbles from a thought balloon toward the speaker.
func drawThoughtBubbles(dst draw.Image, b box, size, stroke float64) {
	cx := float64(b.rect.Min.X+b.rect.Max.X) / 2
	dir := 0.0
	switch b.side {
	case "left":
		dir = -1
	case "right":
		dir = 1
	}
	for i, r := range []float64{size * 0.32, size * 0.2} {
		x := cx + dir*float64(b.rect.Dx())*0.2 + dir*size*0.4*float64(i+1)
		y := float64(b.rect.Max.Y) + size*0.45*float64(i+1) + r
		circle := image.Rect(int(x-r)-1, int(y-r)-1, int(x+r)+2, int(y+r)+2)
		fillPath(dst, circle, ink, func(z *vector.Rasterizer, o image.Point) { ellipsePath(z, o, x, y, r) })
		fillPath(dst, circle, paper, func(z *vector.Rasterizer, o image.Point) { ellipsePath(z, o, x, y, r-stroke) })
	}
}

// fillPath rasterizes a path drawn in page coordinates into the given bounds only, so a
// shape costs its own area rather than the whole page.
func fillPath(dst draw.Image, bounds image.Rectangle, src image.Image, path func(z *vector.Rasterizer, origin image.Point)) {
	bounds = bounds.Intersect(dst.Bounds())
	if bounds.Empty() {
		return
	}
	z := vector.NewRasterizer(bounds.Dx(), bounds.Dy())
	path(z, bounds.Min)
	z.Draw(dst, bounds, src, image.Point{})
}

// roundedPath adds a rounded rectangle (a pill when short), inset by inset pixels.
func roundedPath(z *vector.Rasterizer, o image.Point, r image.Rectangle, inset float64) {
	short := math.Min(float64(r.Dx()), float64(r.Dy())) - 2*inset
	roundedRectPath(z, o, r, inset, short*0.45)
}

// roundedRectPath adds a rectangle with corners of radius rad, inset by inset pixels.
func roundedRectPath(z *vector.Rasterizer, o image.Point, r image.Rectangle, inset, rad float64) {
	x0, y0 := float64(r.Min.X-o.X)+inset, float64(r.Min.Y-o.Y)+inset
	x1, y1 := float64(r.Max.X-o.X)-inset, float64(r.Max.Y-o.Y)-inset
	// Cubic corners: 0.5523 places the control points on a quarter circle.
	k := rad * 0.5523
	z.MoveTo(f32(x0+rad), f32(y0))
	z.LineTo(f32(x1-rad), f32(y0))
	z.CubeTo(f32(x1-rad+k), f32(y0), f32(x1), f32(y0+rad-k), f32(x1), f32(y0+rad))
	z.LineTo(f32(x1), f32(y1-rad))
	z.CubeTo(f32(x1), f32(y1-rad+k), f32(x1-rad+k), f32(y1), f32(x1-rad), f32(y1))
	z.LineTo(f32(x0+rad), f32(y1))
	z.CubeTo(f32(x0+rad-k), f32(y1), f32(x0), f32(y1-rad+k), f32(x0), f32(y1-rad))
	z.LineTo(f32(x0), f32(y0+rad))
	z.CubeTo(f32(x0), f32(y0+rad-k), f32(x0+rad-k), f32(y0), f32(x0+rad), f32(y0))
	z.ClosePath()
}

// rectPath adds a rectangle, inset by inset pixels.
func rectPath(z *vector.Rasterizer, o image.Point, r image.Rectangle, inset float64) {
	x0, y0 := float64(r.Min.X-o.X)+inset, float64(r.Min.Y-o.Y)+inset
	x1, y1 := float64(r.Max.X-o.X)-inset, float64(r.Max.Y-o.Y)-inset
	z.MoveTo(f32(x0), f32(y0))
	z.LineTo(f32(x1), f32(y0))
	z.LineTo(f32(x1), f32(y1))
	z.LineTo(f32(x0), f32(y1))
	z.ClosePath()
}

// tailPath adds a balloon tail; inset narrows the base and pulls the tip in, so the white
// fill leaves an outline of about the stroke's width.
func tailPath(z *vector.Rasterizer, o image.Point, t *[3]fixed.Point26_6, inset float64) {
	ax, ay := fx(t[0].X)-float64(o.X)+inset, fx(t[0].Y)-float64(o.Y)
	bx, by := fx(t[1].X)-float64(o.X)-inset, fx(t[1].Y)-float64(o.Y)
	cx, cy := fx(t[2].X)-float64(o.X), fx(t[2].Y)-float64(o.Y)
	if inset > 0 {
		// Move the tip toward the base's middle by about two strokes.
		mx, my := (ax+bx)/2, (ay+by)/2
		d := math.Hypot(cx-mx, cy-my)
		if d > 0 {
			cx -= (cx - mx) / d * inset * 2
			cy -= (cy - my) / d * inset * 2
		}
		ay -= inset
		by -= inset
	}
	z.MoveTo(f32(ax), f32(ay))
	z.LineTo(f32(bx), f32(by))
	z.LineTo(f32(cx), f32(cy))
	z.ClosePath()
}

// ellipsePath adds a circle of radius r centered on (x, y) in page coordinates.
func ellipsePath(z *vector.Rasterizer, o image.Point, x, y, r float64) {
	x -= float64(o.X)
	y -= float64(o.Y)
	k := r * 0.5523
	z.MoveTo(f32(x+r), f32(y))
	z.CubeTo(f32(x+r), f32(y+k), f32(x+k), f32(y+r), f32(x), f32(y+r))
	z.CubeTo(f32(x-k), f32(y+r), f32(x-r), f32(y+k), f32(x-r), f32(y))
	z.CubeTo(f32(x-r), f32(y-k), f32(x-k), f32(y-r), f32(x), f32(y-r))
	z.CubeTo(f32(x+k), f32(y-r), f32(x+r), f32(y-k), f32(x+r), f32(y))
	z.ClosePath()
}

// drawText draws a box's lines in their places.
func drawText(dst draw.Image, b box, face xfont.Face, src image.Image) {
	drawTextAt(dst, b, face, src, image.Point{})
}

func drawTextAt(dst draw.Image, b box, face xfont.Face, src image.Image, offset image.Point) {
	ascent := face.Metrics().Ascent.Ceil()
	lead := (lineHeightOf(b) - (ascent + face.Metrics().Descent.Ceil())) / 2
	d := xfont.Drawer{Dst: dst, Src: src, Face: face}
	for _, line := range b.lines {
		d.Dot = fixed.P(line.rect.Min.X+offset.X, line.rect.Min.Y+lead+ascent+offset.Y)
		d.DrawString(line.text)
	}
}

// lineHeightOf returns the height of one set line of the box.
func lineHeightOf(b box) int {
	if len(b.lines) == 0 {
		return 0
	}
	return b.lines[0].rect.Dy()
}

func f32(v float64) float32 { return float32(v) }

func fx(v fixed.Int26_6) float64 { return float64(v) / 64 }

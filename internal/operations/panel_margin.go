package operations

import "image"

// The image model sometimes draws a panel with its own frame: a plain margin (usually white)
// around the art, often with a thin frame line inside it, and an edit of such a panel keeps
// it. On a page laid out in code that frame shows up inside the slot's border as a second,
// inner frame, so it is trimmed before the panel is placed.
const (
	// marginColorTolerance is how far (0-255, per channel) a pixel may be from the line's
	// average and still count as the same flat colour; it absorbs compression noise.
	marginColorTolerance = 24
	// marginUniformShare is the share of a line's pixels that must be that colour.
	marginUniformShare = 0.97
	// maxMarginShare caps what is trimmed from one side, as a share of that dimension, so
	// flat art reaching an edge (a white sky, snow, a dark wall) is never cut deep.
	maxMarginShare = 0.12
	// minMarginPixels is the depth from which a side counts as having a margin.
	minMarginPixels = 2
	// minMarginSides is how many sides must have one: a drawn frame runs around the panel,
	// while flat art usually touches one or two edges.
	minMarginSides = 3
)

// trimPanelMargin returns the part of img inside a frame the image model drew around it, or
// img's bounds when it has none. Lines of one flat colour are peeled from every side in turn
// until none is left, so a white margin and the frame line inside it both go.
func trimPanelMargin(img image.Image) image.Rectangle {
	b := img.Bounds()
	if b.Dx() < 16 || b.Dy() < 16 {
		return b
	}
	maxX := int(float64(b.Dx()) * maxMarginShare)
	maxY := int(float64(b.Dy()) * maxMarginShare)
	r := b
	for changed := true; changed; {
		changed = false
		if r.Min.Y-b.Min.Y < maxY && flatLine(img, r.Min.X, r.Max.X, r.Min.Y, true) {
			r.Min.Y++
			changed = true
		}
		if b.Max.Y-r.Max.Y < maxY && flatLine(img, r.Min.X, r.Max.X, r.Max.Y-1, true) {
			r.Max.Y--
			changed = true
		}
		if r.Min.X-b.Min.X < maxX && flatLine(img, r.Min.Y, r.Max.Y, r.Min.X, false) {
			r.Min.X++
			changed = true
		}
		if b.Max.X-r.Max.X < maxX && flatLine(img, r.Min.Y, r.Max.Y, r.Max.X-1, false) {
			r.Max.X--
			changed = true
		}
	}
	sides := 0
	for _, depth := range []int{r.Min.Y - b.Min.Y, b.Max.Y - r.Max.Y, r.Min.X - b.Min.X, b.Max.X - r.Max.X} {
		if depth >= minMarginPixels {
			sides++
		}
	}
	if sides < minMarginSides {
		return b
	}
	return r
}

// flatLine reports whether one row (horizontal) or column of img, from a to b along it at
// position at, is a single flat colour.
func flatLine(img image.Image, a, b, at int, horizontal bool) bool {
	n := b - a
	if n <= 0 {
		return false
	}
	pixel := func(i int) (int, int, int) {
		x, y := i, at
		if !horizontal {
			x, y = at, i
		}
		r, g, bl, _ := img.At(x, y).RGBA()
		return int(r >> 8), int(g >> 8), int(bl >> 8)
	}
	var sr, sg, sb int
	for i := a; i < b; i++ {
		r, g, bl := pixel(i)
		sr, sg, sb = sr+r, sg+g, sb+bl
	}
	mr, mg, mb := sr/n, sg/n, sb/n
	off := 0
	limit := int(float64(n) * (1 - marginUniformShare))
	for i := a; i < b; i++ {
		r, g, bl := pixel(i)
		if absInt(r-mr) > marginColorTolerance || absInt(g-mg) > marginColorTolerance || absInt(bl-mb) > marginColorTolerance {
			off++
			if off > limit {
				return false
			}
		}
	}
	return true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Package layout defines the vocabulary of aspect ratios and resolutions used for
// panel, page and design-sheet images.
package layout

import (
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	// DefaultAspectRatio is the default aspect ratio of panels, pages and design sheets.
	// It is portrait because panels are stacked onto portrait pages. Generating landscape
	// means the top and bottom get cut during composition, or the gap gets filled with
	// padding.
	//
	// Panels, pages and sheets used to have separate constants; that was dropped. Unless
	// all three match, the drift suppression from reference images is silently disabled,
	// so a mismatch is the abnormal case. When a sheet at a different ratio is needed for
	// a single run, specify it individually with DesignSheetRequest.AspectRatio.
	DefaultAspectRatio = "3:4"

	// ImageSize1K is the standard resolution setting (about 1024x1024).
	ImageSize1K = "1K"
	// ImageSize2K is the high resolution setting (about 2048x2048).
	ImageSize2K = "2K"
)

// aspectRatios are the accepted aspect ratios: every ratio the Gemini image models draw at.
// The first four were the whole list until v1.14; they are the options a character's
// reference images (go-character-kit's ReferenceURLs) are usually prepared at. The rest
// arrived with panels drawn at the shape of their page slot (NearestAspectRatio), which
// needs the in-between shapes: a 60% tier slot is closer to 4:3 or 5:4 than to 1:1.
var aspectRatios = []string{"1:1", "3:4", "9:16", "16:9", "2:3", "3:2", "4:3", "4:5", "5:4", "21:9"}

// AspectRatios returns the list of accepted aspect ratios.
func AspectRatios() []string { return slices.Clone(aspectRatios) }

// IsAspectRatio reports whether value is a supported aspect ratio.
func IsAspectRatio(value string) bool {
	return slices.Contains(aspectRatios, value)
}

// Ratio parses an "W:H" aspect ratio into width divided by height. It returns false for
// anything that is not two positive integers.
func Ratio(value string) (float64, bool) {
	w, h, ok := strings.Cut(value, ":")
	if !ok {
		return 0, false
	}
	wn, err1 := strconv.Atoi(w)
	hn, err2 := strconv.Atoi(h)
	if err1 != nil || err2 != nil || wn <= 0 || hn <= 0 {
		return 0, false
	}
	return float64(wn) / float64(hn), true
}

// NearestAspectRatio returns the accepted ratio closest to the given width-to-height
// ratio. Closeness is measured on the logarithm, so 2:1 and 1:2 are equally far from 1:1,
// and the panel cropped into its slot loses as little as possible.
func NearestAspectRatio(aspect float64) string {
	best, bestDist := DefaultAspectRatio, math.Inf(1)
	for _, candidate := range aspectRatios {
		r, _ := Ratio(candidate)
		if d := math.Abs(math.Log(r / aspect)); d < bestDist {
			best, bestDist = candidate, d
		}
	}
	return best
}

// CanvasSize returns the pixel size of a page drawn in code at the given ratio and
// resolution: the long side is 1024 for ImageSize1K and 2048 otherwise.
func CanvasSize(aspectRatio, imageSize string) image.Point {
	long := 2048
	if imageSize == ImageSize1K {
		long = 1024
	}
	r, ok := Ratio(aspectRatio)
	if !ok {
		r, _ = Ratio(DefaultAspectRatio)
	}
	if r >= 1 {
		return image.Pt(long, int(math.Round(float64(long)/r)))
	}
	return image.Pt(int(math.Round(float64(long)*r)), long)
}

package layout

import (
	"image"
	"slices"
	"testing"
)

func TestIsAspectRatio(t *testing.T) {
	for _, ratio := range []string{"1:1", "3:4", "9:16", "16:9"} {
		if !IsAspectRatio(ratio) {
			t.Errorf("IsAspectRatio(%q) = false, want true", ratio)
		}
	}
	if IsAspectRatio("7:5") {
		t.Error(`IsAspectRatio("7:5") = true, want false`)
	}
}

// If AspectRatios shared its internal slice, a caller's modification would leak everywhere.
func TestAspectRatiosReturnsACopy(t *testing.T) {
	got := AspectRatios()
	if !slices.Contains(got, DefaultAspectRatio) {
		t.Fatalf("AspectRatios() = %v, want it to contain the default %q", got, DefaultAspectRatio)
	}
	got[0] = "mutated"
	if slices.Contains(AspectRatios(), "mutated") {
		t.Error("AspectRatios() shares its backing array with the caller")
	}
}

func TestNearestAspectRatio(t *testing.T) {
	for _, tc := range []struct {
		aspect float64
		want   string
	}{
		{1, "1:1"},
		{0.74, "3:4"},
		{1.3, "4:3"},
		{1.22, "5:4"},
		{2.6, "21:9"},
		{0.5, "9:16"},
	} {
		if got := NearestAspectRatio(tc.aspect); got != tc.want {
			t.Errorf("NearestAspectRatio(%v) = %q, want %q", tc.aspect, got, tc.want)
		}
	}
}

func TestCanvasSize(t *testing.T) {
	for _, tc := range []struct {
		ratio, size string
		want        image.Point
	}{
		{"3:4", ImageSize2K, image.Pt(1536, 2048)},
		{"16:9", ImageSize1K, image.Pt(1024, 576)},
		{"bogus", "", image.Pt(1536, 2048)},
	} {
		if got := CanvasSize(tc.ratio, tc.size); got != tc.want {
			t.Errorf("CanvasSize(%q, %q) = %v, want %v", tc.ratio, tc.size, got, tc.want)
		}
	}
}

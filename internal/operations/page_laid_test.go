package operations

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"slices"
	"sync"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/internal/lettering"
	"github.com/shouni/go-comic-kit/ports"
)

// solidPanels is a reader that serves a solid-colour PNG for every panel image.
type solidPanels struct{}

func (solidPanels) Open(_ context.Context, uri string) (io.ReadCloser, error) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	c := color.RGBA{R: uint8(len(uri) * 37), G: 120, B: 200, A: 255}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return io.NopCloser(&buf), nil
}

// keepingWriter keeps every written object.
type keepingWriter struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
}

func (w *keepingWriter) Write(_ context.Context, path string, r io.Reader, opts ...remoteio.WriteOption) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	var o remoteio.WriteOptions
	for _, opt := range opts {
		opt(&o)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.objects == nil {
		w.objects, w.types = map[string][]byte{}, map[string]string{}
	}
	w.objects[path] = data
	w.types[path] = o.ContentType
	return nil
}

func newLaidPageRunner(t *testing.T, withLetterer bool) (*PageImageRunner, *mockImageGenerator, *keepingWriter) {
	t.Helper()
	base, gen, _ := newPageRunner(t, &fakePagePrompt{})
	writer := &keepingWriter{}
	var letterer ports.Letterer
	if withLetterer {
		l, err := lettering.New(goregular.TTF)
		if err != nil {
			t.Fatal(err)
		}
		letterer = l
	}
	r := NewPageImageRunner(PageImageRunnerArgs{
		Characters: base.characters,
		Prompt:     base.prompt,
		Generator:  gen,
		Writer:     writer,
		Reader:     solidPanels{},
		Letterer:   letterer,
	})
	return r, gen, writer
}

// drawnScript imports a provided script and marks every panel drawn.
func drawnScript(t *testing.T) *comic.MangaState {
	t.Helper()
	state, err := newScriptRunner(t).ImportScript(context.Background(), twoChapterScript())
	if err != nil {
		t.Fatal(err)
	}
	for i := range state.Panels {
		state.Panels[i].Generation = &comic.GenerationRecord{ImageURL: "gs://b/out/images/panel_" + state.Panels[i].ID + ".png"}
	}
	return state
}

func TestComposeAllPagesLaysOutInCodeWithoutCallingTheModel(t *testing.T) {
	t.Parallel()
	r, gen, writer := newLaidPageRunner(t, true)
	state, err := r.ComposeAllPages(context.Background(), drawnScript(t), ports.BatchOptions{Model: "m", AspectRatio: "3:4", OutputDir: "gs://b/out"})
	if err != nil {
		t.Fatalf("ComposeAllPages: %v", err)
	}
	if gen.lastReq.Model != "" {
		t.Error("the image model was called for a page laid out in code")
	}
	if len(state.Pages) != 3 {
		t.Fatalf("pages = %d, want 3", len(state.Pages))
	}
	first := state.PageArtifactByNumber(1)
	if !slices.Equal(first.PanelIDs, []string{"ch01-p01", "ch01-p02", "ch01-p03"}) {
		t.Errorf("page 1 panels = %v", first.PanelIDs)
	}
	data := writer.objects[first.Generation.ImageURL]
	if data == nil || writer.types[first.Generation.ImageURL] != "image/png" {
		t.Fatalf("page 1 image not written as PNG at %q", first.Generation.ImageURL)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got != image.Pt(1536, 2048) {
		t.Errorf("page size = %v, want 1536x2048 (3:4 at 2K)", got)
	}
	// The margin is white paper and a panel's edge is its black frame.
	if c := color.RGBAModel.Convert(img.At(5, 5)).(color.RGBA); c != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("margin = %v, want white", c)
	}
	rects := state.PageLayoutFor(1).Rects(image.Pt(1536, 2048), true)
	edge := rects[0].Rect.Min.Add(image.Pt(1, rects[0].Rect.Dy()/2))
	if c := color.RGBAModel.Convert(img.At(edge.X, edge.Y)).(color.RGBA); c != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("frame at %v = %v, want black", edge, c)
	}
	if first.Generation.AspectRatio != "3:4" || first.Generation.ImageSize != "2K" || first.Generation.Model != "" {
		t.Errorf("record = %+v, want the page ratio and size and no model", first.Generation)
	}
}

func TestLaidPageRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	opts := ports.GenerateOptions{Model: "m", OutputDir: "gs://b/out"}

	t.Run("an edit", func(t *testing.T) {
		t.Parallel()
		r, _, _ := newLaidPageRunner(t, true)
		edit := opts
		edit.EditPrompt = "make it brighter"
		if _, err := r.ComposePage(ctx, drawnScript(t), 1, edit); !errors.Is(err, ports.ErrInvalidRequest) {
			t.Errorf("err = %v, want ErrInvalidRequest", err)
		}
	})
	t.Run("an undrawn panel", func(t *testing.T) {
		t.Parallel()
		r, _, _ := newLaidPageRunner(t, true)
		state := drawnScript(t)
		state.Panels[1].Generation = nil
		if _, err := r.ComposePage(ctx, state, 1, opts); !errors.Is(err, ports.ErrInvalidRequest) {
			t.Errorf("err = %v, want ErrInvalidRequest", err)
		}
	})
	t.Run("no letterer", func(t *testing.T) {
		t.Parallel()
		r, _, _ := newLaidPageRunner(t, false)
		if _, err := r.ComposePage(ctx, drawnScript(t), 1, opts); !errors.Is(err, ports.ErrInvalidRequest) {
			t.Errorf("err = %v, want ErrInvalidRequest", err)
		}
	})
	t.Run("text that cannot fit", func(t *testing.T) {
		t.Parallel()
		r, _, _ := newLaidPageRunner(t, true)
		state := drawnScript(t)
		long := ""
		for range 40 {
			long += "words words words "
		}
		state.Panels[2].Dialogues = []comic.DialogueLine{{Text: long, Kind: comic.DialogueKindNarration}}
		if _, err := r.ComposePage(ctx, state, 1, opts); !errors.Is(err, ports.ErrInvalidRequest) {
			t.Errorf("err = %v, want ErrInvalidRequest naming the panel", err)
		}
	})
}

// A generated work switched to code-laid pages gets its missing layouts planned and
// recorded, so the page image and the state agree on where each panel went.
func TestComposePageRecordsTheLayoutOfALaidPage(t *testing.T) {
	t.Parallel()
	r, _, _ := newLaidPageRunner(t, true)
	state := pageTestState()
	state.PageComposition = comic.PageCompositionLayout
	for i := range state.Panels {
		state.Panels[i].Generation = &comic.GenerationRecord{ImageURL: "gs://b/p" + state.Panels[i].ID + ".png"}
	}
	state, err := r.ComposePage(context.Background(), state, 1, ports.GenerateOptions{Model: "m", OutputDir: "gs://b/out"})
	if err != nil {
		t.Fatalf("ComposePage: %v", err)
	}
	if layout := state.PageLayoutFor(1); layout == nil || !slices.Equal(layout.PanelIDs(), []string{"ch01-p01", "ch01-p02"}) {
		t.Errorf("layout = %+v, want page 1's panels recorded", layout)
	}
}

func TestLetteringLinesPlaceSpeakersBySide(t *testing.T) {
	t.Parallel()
	panel := &comic.Panel{
		Characters: []comic.PanelCharacter{{CharacterID: "a", Position: "left foreground"}, {CharacterID: "b"}, {CharacterID: "c"}},
		Dialogues: []comic.DialogueLine{
			{SpeakerID: "b", Text: "1"}, {SpeakerID: "a", Text: "2"}, {SpeakerID: "c", Text: "3"},
			{SpeakerID: "b", Text: "4"}, {Text: "5", Kind: comic.DialogueKindNarration}, {Text: " "},
		},
	}
	got := letteringLines(panel, true)
	want := []string{"right", "left", "left", "right", ""}
	if len(got) != len(want) {
		t.Fatalf("lines = %+v", got)
	}
	for i := range want {
		if got[i].Side != want[i] {
			t.Errorf("line %d side = %q, want %q", i+1, got[i].Side, want[i])
		}
	}
	if got[4].HasSpeaker || !got[0].HasSpeaker {
		t.Errorf("HasSpeaker = %v / %v", got[0].HasSpeaker, got[4].HasSpeaker)
	}
}

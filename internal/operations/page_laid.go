package operations

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"strings"
	"time"

	// Panel images come back from the model as PNG, JPEG or WebP; image.Decode needs each registered.
	_ "image/jpeg"

	xdraw "golang.org/x/image/draw"
	// Registers the WebP decoder for image.Decode.
	_ "golang.org/x/image/webp"

	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/go-comic-kit/asset"
	"github.com/shouni/go-comic-kit/comic"
	"github.com/shouni/go-comic-kit/internal/layout"
	"github.com/shouni/go-comic-kit/ports"
)

// maxPanelImageBytes bounds one panel image read for a code-laid page. A 2K PNG is a few
// megabytes; anything far larger is not a panel this kit drew.
const maxPanelImageBytes = 64 << 20

// borderRatio is a panel frame's width as a fraction of the page width.
const borderRatio = 0.003

// layPage composes one page in code (comic.PageCompositionLayout): every panel is cropped
// from the center into the exact rectangle of its slot, framed, and lettered by the
// Letterer. No image model is called, so composing a page again after a script edit costs
// nothing. It only reads state, like renderPage.
func (pg *PageImageRunner) layPage(ctx context.Context, state *comic.MangaState, page int, panels []comic.Panel, opts ports.GenerateOptions, aspectRatio, imageSize string) (*comic.PageArtifact, error) {
	if opts.EditPrompt != "" {
		return nil, fmt.Errorf("%w: page %d is laid out in code and has no image to edit; edit its script or panels and compose it again", ports.ErrInvalidRequest, page)
	}
	if pg.letterer == nil || pg.reader == nil {
		return nil, fmt.Errorf("%w: laying out pages in code needs a letterer and a reader (workflow.Args.LetteringFont or Letterer, and Reader)", ports.ErrInvalidRequest)
	}

	pageLayout := layoutForPage(state, pg.weigher, page)
	size := layout.CanvasSize(aspectRatio, imageSize)
	rightToLeft := comic.ReadsRightToLeft(state.Lang)
	canvas := image.NewRGBA(image.Rectangle{Max: size})
	xdraw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, xdraw.Src)

	byID := make(map[string]*comic.Panel, len(panels))
	for i := range panels {
		byID[panels[i].ID] = &panels[i]
	}
	border := max(2, int(float64(size.X)*borderRatio+0.5))
	for _, slot := range pageLayout.Rects(size, rightToLeft) {
		panel := byID[slot.PanelID]
		if panel == nil {
			return nil, fmt.Errorf("%w: page %d layout names panel %q, which is not on the page", ports.ErrInvalidRequest, page, slot.PanelID)
		}
		if panel.Generation == nil || panel.Generation.ImageURL == "" {
			return nil, fmt.Errorf("%w: panel %q is not drawn yet", ports.ErrInvalidRequest, panel.ID)
		}
		art, err := pg.readPanelImage(ctx, panel.Generation.ImageURL)
		if err != nil {
			return nil, fmt.Errorf("panel %q: %w", panel.ID, err)
		}
		drawCover(canvas, slot.Rect, art)
		drawFrame(canvas, slot.Rect, border)
		lettering := ports.PanelLettering{
			Rect:        slot.Rect.Inset(border),
			PageWidth:   size.X,
			RightToLeft: rightToLeft,
			Lines:       letteringLines(panel, rightToLeft),
		}
		if err := pg.letterer.LetterPanel(canvas, lettering); err != nil {
			return nil, fmt.Errorf("%w: letter panel %q: %w", ports.ErrInvalidRequest, panel.ID, err)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("%w: encode page %d: %w", ports.ErrGeneration, page, err)
	}
	path, err := asset.PageImagePath(opts.OutputDir, page, ".png")
	if err != nil {
		return nil, fmt.Errorf("%w: build image path: %w", ports.ErrInvalidRequest, err)
	}
	cacheControl := pg.cacheControl
	if cacheControl == "" {
		cacheControl = ports.DefaultCacheControl
	}
	if err := pg.writer.Write(ctx, path, &buf, remoteio.WithContentType("image/png"), remoteio.WithCacheControl(cacheControl)); err != nil {
		return nil, fmt.Errorf("%w: save image (path: %s): %w", ports.ErrGeneration, path, err)
	}
	slog.InfoContext(ctx, "Page laid out in code", "page", page, "panels", len(panels), "path", path)

	return &comic.PageArtifact{
		PageNumber: page,
		PanelIDs:   pageLayout.PanelIDs(),
		Generation: &comic.GenerationRecord{
			ImageURL:    path,
			AspectRatio: aspectRatio,
			ImageSize:   imageSize,
			GeneratedAt: time.Now().UTC(),
		},
	}, nil
}

// readPanelImage reads and decodes a drawn panel. A read failure is usually transient
// (ErrGeneration); bytes that do not decode are not an image (ErrInvalidRequest).
func (pg *PageImageRunner) readPanelImage(ctx context.Context, uri string) (image.Image, error) {
	rc, err := pg.reader.Open(ctx, uri)
	if err != nil {
		return nil, fmt.Errorf("%w: read panel image %s: %w", ports.ErrGeneration, uri, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxPanelImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read panel image %s: %w", ports.ErrGeneration, uri, err)
	}
	if len(data) > maxPanelImageBytes {
		return nil, fmt.Errorf("%w: panel image %s is over %d bytes", ports.ErrInvalidRequest, uri, maxPanelImageBytes)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: decode panel image %s: %w", ports.ErrInvalidRequest, uri, err)
	}
	return img, nil
}

// drawCover scales src to cover dst's rectangle and crops the overflow evenly from both
// sides, so the middle of the panel stays in the slot. A frame the image model drew around
// the art is trimmed first (trimPanelMargin), or it would show as a second, inner frame.
func drawCover(dst *image.RGBA, rect image.Rectangle, src image.Image) {
	sb := trimPanelMargin(src)
	if sb.Empty() || rect.Empty() {
		return
	}
	slot := float64(rect.Dx()) / float64(rect.Dy())
	var crop image.Rectangle
	if float64(sb.Dx())/float64(sb.Dy()) > slot {
		w := int(float64(sb.Dy())*slot + 0.5)
		x := sb.Min.X + (sb.Dx()-w)/2
		crop = image.Rect(x, sb.Min.Y, x+w, sb.Max.Y)
	} else {
		h := int(float64(sb.Dx())/slot + 0.5)
		y := sb.Min.Y + (sb.Dy()-h)/2
		crop = image.Rect(sb.Min.X, y, sb.Max.X, y+h)
	}
	xdraw.CatmullRom.Scale(dst, rect, src, crop, xdraw.Src, nil)
}

// drawFrame draws a black frame of the given width just inside the rectangle.
func drawFrame(dst *image.RGBA, r image.Rectangle, width int) {
	black := image.NewUniform(color.Black)
	for _, edge := range []image.Rectangle{
		image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width),
		image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y),
		image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y),
		image.Rect(r.Max.X-width, r.Min.Y, r.Max.X, r.Max.Y),
	} {
		xdraw.Draw(dst, edge, black, image.Point{}, xdraw.Src)
	}
}

// letteringLines turns a panel's dialogue into lines to letter, each with the side its
// speaker stands on: her stated position when it names one, otherwise alternating sides by
// speaker, starting where reading starts (the right on a page read right to left), which is
// how a two-person exchange is usually staged.
func letteringLines(panel *comic.Panel, rightToLeft bool) []ports.LetteringLine {
	sides := make(map[string]string)
	next := ports.LetteringSideRight
	if !rightToLeft {
		next = ports.LetteringSideLeft
	}
	var lines []ports.LetteringLine
	for _, d := range panel.Dialogues {
		if strings.TrimSpace(d.Text) == "" {
			continue
		}
		line := ports.LetteringLine{Kind: d.Kind, Text: d.Text, HasSpeaker: d.SpeakerID != ""}
		if line.HasSpeaker {
			side, ok := sides[d.SpeakerID]
			if !ok {
				side = positionSide(panel, d.SpeakerID)
				if side == "" {
					side = next
					if next == ports.LetteringSideRight {
						next = ports.LetteringSideLeft
					} else {
						next = ports.LetteringSideRight
					}
				}
				sides[d.SpeakerID] = side
			}
			line.Side = side
		}
		lines = append(lines, line)
	}
	return lines
}

// positionSide reads the side a character stands on from her free-text position in the panel.
func positionSide(panel *comic.Panel, characterID string) string {
	for _, pc := range panel.Characters {
		if pc.CharacterID != characterID {
			continue
		}
		pos := strings.ToLower(pc.Position)
		switch {
		case strings.Contains(pos, "left") || strings.Contains(pos, "左"):
			return ports.LetteringSideLeft
		case strings.Contains(pos, "right") || strings.Contains(pos, "右"):
			return ports.LetteringSideRight
		case strings.Contains(pos, "center") || strings.Contains(pos, "centre") || strings.Contains(pos, "middle") || strings.Contains(pos, "中央"):
			return ports.LetteringSideCenter
		}
	}
	return ""
}

// Package workflow provides the DI layer that assembles every go-comic-kit operation
// (outline, chapter script, shot list import, script import, design sheet, panel, page) from the
// configuration and clients.
//
// New builds everything at once. A consumer whose character roster changes while it runs
// builds a Kit once with NewKit and calls Kit.Operations for each roster, so every set of
// operations shares one call guard.
package workflow

import (
	"fmt"
	"time"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/genai-kit/callguard"
	"github.com/shouni/genai-kit/gemini"
	"github.com/shouni/genai-kit/imagegen"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/go-comic-kit/internal/lettering"
	"github.com/shouni/go-comic-kit/internal/operations"
	"github.com/shouni/go-comic-kit/internal/reference"
	"github.com/shouni/go-comic-kit/ports"
)

// Args is the set of dependencies needed to assemble every operation.
type Args struct {
	Config ports.Config
	// Downloader is used only to fetch reference images over http(s).
	// Its surface is the single method GetStream because this kit only ever fetches
	// streams. A *httpkit.Client can be passed as is.
	Downloader ports.Downloader
	Reader     ports.ContentReader
	Writer     remoteio.Writer
	// AIClient is used for text generation (scripts) and image generation (design sheets, panels, pages).
	AIClient gemini.Generator
	// Characters is the roster the operations are built for. New requires it; NewKit does
	// not read it, since a Kit takes the roster per Kit.Operations call.
	Characters *comic.Characters

	// All five prompts are required. The kit has no built-in templates.
	// They are wording tuned per work, so they live on the side that can change them
	// without a kit release in between.
	OutlinePrompt       ports.OutlinePrompt
	ChapterScriptPrompt ports.ChapterScriptPrompt
	DesignSheetPrompt   ports.DesignSheetPrompt
	PanelPrompt         ports.PanelPrompt
	PagePrompt          ports.PagePrompt

	// PanelWeigher weighs panels when a page's tier layout is planned (optional). Without
	// one every panel weighs 1.0, which still gives a layout but not one shaped by the shots.
	PanelWeigher ports.PanelWeigher

	// LetteringFont is the font (TrueType or OpenType bytes) the kit's default Letterer sets
	// the text of pages laid out in code with (comic.PageCompositionLayout). The kit embeds
	// no font. Optional: without it (and without Letterer) only model-composed pages work,
	// and a code-laid page is ErrInvalidRequest. A font that does not parse fails NewKit.
	LetteringFont []byte
	// Letterer replaces the default Letterer (optional; LetteringFont is then not read).
	Letterer ports.Letterer
}

// Kit holds what every set of operations shares: one call guard (the spacing between AI
// calls and the per-call time limit) and the generators wrapped in it, which also
// collapse concurrent identical calls (singleflight).
//
// It exists for a consumer whose character roster changes while it runs. The roster is
// bound into each operation, so following a reload means building the operations again;
// built with New each time, every rebuild would start its own guard, and a job still
// running on the old operations and a new job on the new ones would neither be spaced
// against each other nor share an identical call. Operations built from one Kit share
// them, whatever roster each was built for.
//
// A Kit holds no resources to release, and it is safe for concurrent use.
type Kit struct {
	args   Args
	cfg    ports.Config
	images operations.ImageGenerator
	text   operations.StructuredGenerator
}

// NewKit validates the dependencies and builds the call guard and the guarded generators
// once. Args.Characters is not read: pass the roster to Kit.Operations.
func NewKit(args Args) (*Kit, error) {
	if err := validateArgs(&args); err != nil {
		return nil, err
	}

	cfg := args.Config
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	// Spacing between AI calls is gathered into one guard for the whole kit
	// (quota is per project, not per kind of operation or per roster).
	guard := callguard.New(
		callguard.WithRateInterval(cfg.RateInterval),
		callguard.WithExecTimeout(cfg.RequestTimeout),
	)

	imageGenerator, err := buildImageGenerator(&args, guard, cfg.RequestTimeout)
	if err != nil {
		return nil, err
	}

	// Collapse concurrent identical text generations into one call (against duplicate tasks and retries)
	textGenerator := &singleflightStructuredGenerator{inner: args.AIClient, guard: guard}

	if args.Letterer == nil && len(args.LetteringFont) > 0 {
		letterer, err := lettering.New(args.LetteringFont)
		if err != nil {
			return nil, fmt.Errorf("build letterer from Args.LetteringFont: %w", err)
		}
		args.Letterer = letterer
	}
	args.LetteringFont = nil // parsed once above; the bytes are not kept

	args.Characters = nil // the roster belongs to each Operations call, never to the Kit
	return &Kit{args: args, cfg: cfg, images: imageGenerator, text: textGenerator}, nil
}

// Operations builds every operation for one character roster over the Kit's shared
// guard and generators. It is cheap (no I/O, no client construction), so a consumer can
// call it again whenever its roster changes. The returned Operations need no cleanup
// (see ports.Operations).
func (k *Kit) Operations(characters *comic.Characters) (*ports.Operations, error) {
	if characters == nil {
		return nil, fmt.Errorf("characters are required")
	}
	args, cfg := &k.args, k.cfg

	return &ports.Operations{
		Outline: operations.NewOutlineRunner(
			args.OutlinePrompt, k.text, args.Reader, characters,
			cfg.MaxChapters,
		),
		ChapterScript: operations.NewChapterScriptRunner(
			args.ChapterScriptPrompt, k.text, characters,
			cfg.MaxPanelsPerChapter, cfg.MaxPanelsPerPage, args.PanelWeigher,
		),
		DesignSheet: operations.NewDesignSheetRunner(operations.DesignSheetRunnerArgs{
			Prompt:       args.DesignSheetPrompt,
			Characters:   characters,
			Generator:    k.images,
			Writer:       args.Writer,
			CacheControl: cfg.CacheControl,
		}),
		Panel: operations.NewPanelImageRunner(operations.PanelImageRunnerArgs{
			Characters:     characters,
			Prompt:         args.PanelPrompt,
			Generator:      k.images,
			Writer:         args.Writer,
			MaxConcurrency: cfg.MaxConcurrency,
			CacheControl:   cfg.CacheControl,
		}),
		Page: operations.NewPageImageRunner(operations.PageImageRunnerArgs{
			Characters:     characters,
			Prompt:         args.PagePrompt,
			Generator:      k.images,
			Writer:         args.Writer,
			MaxConcurrency: cfg.MaxConcurrency,
			CacheControl:   cfg.CacheControl,
			Weigher:        args.PanelWeigher,
			Reader:         args.Reader,
			Letterer:       args.Letterer,
		}),
		ShotList: operations.NewShotListRunner(characters),
		Script:   operations.NewScriptRunner(characters),
	}, nil
}

// New assembles and returns every operation from the configuration and character
// definitions: NewKit followed by Kit.Operations(args.Characters). The returned
// Operations need no cleanup (see ports.Operations).
//
// Each call builds its own call guard. A consumer that rebuilds the operations while it
// runs (a reloaded roster) should keep one Kit and call Kit.Operations instead.
func New(args Args) (*ports.Operations, error) {
	if args.Characters == nil {
		return nil, fmt.Errorf("Args.Characters is required")
	}
	kit, err := NewKit(args)
	if err != nil {
		return nil, err
	}
	return kit.Operations(args.Characters)
}

// buildImageGenerator assembles the image generator.
//
// The stacking order matters. Reference image resolution (the http(s) fetch) sits inside
// the deduplication. Put it outside, and concurrent identical calls would each still do
// their own fetch, downloading the same image once per caller for a single generation.
func buildImageGenerator(args *Args, guard *callguard.Guard, fetchTimeout time.Duration) (operations.ImageGenerator, error) {
	resolver, err := reference.New(args.Downloader, fetchTimeout, 0)
	if err != nil {
		return nil, fmt.Errorf("build reference resolver: %w", err)
	}

	images, err := imagegen.New(args.AIClient)
	if err != nil {
		return nil, fmt.Errorf("initialize image generator: %w", err)
	}

	resolving := &resolvingImageGenerator{inner: images, resolver: resolver}

	// Collapse concurrent identical image generations into one call (against duplicate tasks and retries)
	return &singleflightImageGenerator{inner: resolving, guard: guard}, nil
}

// validateArgs validates the arguments.
//
// The messages use Args's actual field names. Callers find what to fix from the message,
// so a name that drifts no longer turns up in a grep.
func validateArgs(args *Args) error {
	if args.Downloader == nil {
		return fmt.Errorf("Args.Downloader is required")
	}
	if args.Reader == nil {
		return fmt.Errorf("Args.Reader is required")
	}
	if args.Writer == nil {
		return fmt.Errorf("Args.Writer is required")
	}
	if args.AIClient == nil {
		return fmt.Errorf("Args.AIClient is required")
	}
	// The kit holds no prompts. They are wording tuned per work, so the side that can
	// change them without a kit release (the app) implements them (the same reason as
	// art direction and model names).
	for _, p := range []struct {
		name  string
		value any
	}{
		{"Args.OutlinePrompt", args.OutlinePrompt},
		{"Args.ChapterScriptPrompt", args.ChapterScriptPrompt},
		{"Args.DesignSheetPrompt", args.DesignSheetPrompt},
		{"Args.PanelPrompt", args.PanelPrompt},
		{"Args.PagePrompt", args.PagePrompt},
	} {
		if p.value == nil {
			return fmt.Errorf("%s is required", p.name)
		}
	}
	return nil
}

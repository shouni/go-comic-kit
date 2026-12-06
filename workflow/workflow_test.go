package workflow

import (
	"context"
	"io"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/genai-kit/gemini"
	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-remote-io/remoteio"

	"github.com/shouni/go-comic-kit/ports"
)

// --- Mocks ---

type fakeAIClient struct{}

func (f *fakeAIClient) GenerateContent(_ context.Context, _, _ string) (*gemini.Response, error) {
	return &gemini.Response{Text: "{}"}, nil
}

func (f *fakeAIClient) Generate(_ context.Context, _ string, _ string, _ []gemini.Attachment, _ gemini.GenerateOptions) (*gemini.Response, error) {
	return &gemini.Response{Text: "{}"}, nil
}

type fakeWorkflowReader struct{}

func (f *fakeWorkflowReader) Open(_ context.Context, _ string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("content")), nil
}

type fakeDownloader struct{}

func (f *fakeDownloader) GetStream(_ context.Context, _ string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("image")), nil
}

type fakeWorkflowWriter struct{}

func (f *fakeWorkflowWriter) Write(_ context.Context, _ string, _ io.Reader, _ ...remoteio.WriteOption) error {
	return nil
}

// --- Helpers ---

func validArgs(t *testing.T) Args {
	t.Helper()
	cm, err := characterkit.NewCharacters([]comic.Character{
		{ID: "zundamon", Name: "ずんだもん", ReferenceURL: "gs://b/z.png", VisualCues: []string{"green hair"}, IsDefault: true},
	})
	if err != nil {
		t.Fatalf("NewCharacters failed: %v", err)
	}
	return Args{
		// The kit has no defaults for model names and art direction, so the caller always specifies them.
		Config:     ports.Config{},
		Downloader: &fakeDownloader{},
		Reader:     &fakeWorkflowReader{},
		Writer:     &fakeWorkflowWriter{},
		AIClient:   &fakeAIClient{},
		Characters: cm,

		OutlinePrompt:       stubPrompts{},
		ChapterScriptPrompt: stubPrompts{},
		DesignSheetPrompt:   stubPrompts{},
		PanelPrompt:         stubPrompts{},
		PagePrompt:          stubPrompts{},
	}
}

// --- Tests ---

func TestNewBuildsAllOperations(t *testing.T) {
	t.Parallel()

	ops, err := New(validArgs(t))
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	if ops.Outline == nil || ops.ChapterScript == nil || ops.DesignSheet == nil || ops.Panel == nil || ops.Page == nil || ops.ShotList == nil || ops.Script == nil {
		t.Errorf("Operations = %+v, want all operations wired", ops)
	}
}

func TestNewValidatesRequiredArgs(t *testing.T) {
	t.Parallel()

	cases := map[string]func(*Args){
		"Downloader": func(a *Args) { a.Downloader = nil },
		"Reader":     func(a *Args) { a.Reader = nil },
		"Writer":     func(a *Args) { a.Writer = nil },
		"AIClient":   func(a *Args) { a.AIClient = nil },
		"Characters": func(a *Args) { a.Characters = nil },
		// All five prompts are required. Construction must fail if any one is nil.
		"OutlinePrompt":       func(a *Args) { a.OutlinePrompt = nil },
		"ChapterScriptPrompt": func(a *Args) { a.ChapterScriptPrompt = nil },
		"DesignSheetPrompt":   func(a *Args) { a.DesignSheetPrompt = nil },
		"PanelPrompt":         func(a *Args) { a.PanelPrompt = nil },
		"PagePrompt":          func(a *Args) { a.PagePrompt = nil },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			args := validArgs(t)
			mutate(&args)
			if _, err := New(args); err == nil {
				t.Errorf("New without %s succeeded, want error", name)
			}
		})
	}
}

func TestNewKitParsesTheLetteringFont(t *testing.T) {
	t.Parallel()

	args := validArgs(t)
	args.LetteringFont = goregular.TTF
	if _, err := New(args); err != nil {
		t.Errorf("New with a lettering font: %v", err)
	}
	args.LetteringFont = []byte("not a font")
	if _, err := New(args); err == nil {
		t.Error("New with a broken lettering font succeeded; a code-laid page would only fail mid-job")
	}
}
